package postgres

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/hozyain/avito-room-booking/internal/domain"
	"github.com/jackc/pgx/v5/pgconn"
	_ "github.com/jackc/pgx/v5/stdlib"
)

type Store struct {
	db *sql.DB
}

func Open(ctx context.Context, databaseURL string) (*sql.DB, error) {
	db, err := sql.Open("pgx", databaseURL)
	if err != nil {
		return nil, fmt.Errorf("open database: %w", err)
	}

	db.SetMaxOpenConns(20)
	db.SetMaxIdleConns(10)
	db.SetConnMaxLifetime(30 * time.Minute)

	if err := db.PingContext(ctx); err != nil {
		return nil, fmt.Errorf("ping database: %w", err)
	}

	return db, nil
}

func NewStore(db *sql.DB) *Store {
	return &Store{db: db}
}

func (s *Store) UpsertUser(ctx context.Context, user domain.User) error {
	_, err := s.db.ExecContext(
		ctx,
		`
		INSERT INTO users (id, email, role, registered_at)
		VALUES ($1, $2, $3, $4)
		ON CONFLICT (id) DO UPDATE SET
			email = EXCLUDED.email,
			role = EXCLUDED.role
		`,
		user.ID,
		user.Email,
		string(user.Role),
		user.RegisteredAt,
	)
	return err
}

func (s *Store) GetUserByID(ctx context.Context, id string) (domain.User, error) {
	row := s.db.QueryRowContext(ctx, `SELECT id, email, role, registered_at FROM users WHERE id = $1`, id)

	var user domain.User
	var role string
	if err := row.Scan(&user.ID, &user.Email, &role, &user.RegisteredAt); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return domain.User{}, domain.ErrNotFound
		}
		return domain.User{}, err
	}

	user.Role = domain.Role(role)
	return user, nil
}

func (s *Store) CreateRoom(ctx context.Context, room domain.Room) error {
	_, err := s.db.ExecContext(
		ctx,
		`
		INSERT INTO rooms (id, name, description, capacity, created_at)
		VALUES ($1, $2, $3, $4, $5)
		`,
		room.ID,
		room.Name,
		nullString(room.Description),
		nullInt(room.Capacity),
		room.CreatedAt,
	)
	return err
}

func (s *Store) ListRooms(ctx context.Context) ([]domain.Room, error) {
	rows, err := s.db.QueryContext(
		ctx,
		`SELECT id, name, description, capacity, created_at FROM rooms ORDER BY name ASC, created_at ASC`,
	)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	rooms := make([]domain.Room, 0)
	for rows.Next() {
		var room domain.Room
		var description sql.NullString
		var capacity sql.NullInt32
		if err := rows.Scan(&room.ID, &room.Name, &description, &capacity, &room.CreatedAt); err != nil {
			return nil, err
		}
		room.Description = toStringPointer(description)
		room.Capacity = toIntPointer(capacity)
		rooms = append(rooms, room)
	}

	return rooms, rows.Err()
}

func (s *Store) GetRoomByID(ctx context.Context, id string) (domain.Room, error) {
	row := s.db.QueryRowContext(
		ctx,
		`SELECT id, name, description, capacity, created_at FROM rooms WHERE id = $1`,
		id,
	)

	var room domain.Room
	var description sql.NullString
	var capacity sql.NullInt32
	if err := row.Scan(&room.ID, &room.Name, &description, &capacity, &room.CreatedAt); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return domain.Room{}, domain.ErrNotFound
		}
		return domain.Room{}, err
	}

	room.Description = toStringPointer(description)
	room.Capacity = toIntPointer(capacity)

	return room, nil
}

func (s *Store) CreateSchedule(ctx context.Context, schedule domain.Schedule) error {
	_, err := s.db.ExecContext(
		ctx,
		`
		INSERT INTO schedules (room_id, weekdays, start_minute, end_minute, created_at)
		VALUES ($1, $2, $3, $4, $5)
		`,
		schedule.RoomID,
		serializeWeekdays(schedule.Weekdays),
		schedule.StartMinute,
		schedule.EndMinute,
		schedule.CreatedAt,
	)
	if err != nil {
		if isUniqueViolation(err) {
			return domain.NewScheduleExists("schedule for this room already exists and cannot be changed")
		}
		return err
	}

	return nil
}

func (s *Store) GetScheduleByRoomID(ctx context.Context, roomID string) (domain.Schedule, error) {
	row := s.db.QueryRowContext(
		ctx,
		`SELECT room_id, weekdays, start_minute, end_minute, created_at FROM schedules WHERE room_id = $1`,
		roomID,
	)

	var schedule domain.Schedule
	var weekdaysRaw string
	if err := row.Scan(&schedule.RoomID, &weekdaysRaw, &schedule.StartMinute, &schedule.EndMinute, &schedule.CreatedAt); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return domain.Schedule{}, domain.ErrNotFound
		}
		return domain.Schedule{}, err
	}

	schedule.Weekdays = parseWeekdays(weekdaysRaw)
	return schedule, nil
}

func (s *Store) EnsureSlots(ctx context.Context, slots []domain.Slot) error {
	if len(slots) == 0 {
		return nil
	}

	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()

	stmt, err := tx.PrepareContext(
		ctx,
		`
		INSERT INTO slots (id, room_id, starts_at, ends_at, created_at)
		VALUES ($1, $2, $3, $4, $5)
		ON CONFLICT (room_id, starts_at) DO NOTHING
		`,
	)
	if err != nil {
		return err
	}
	defer stmt.Close()

	for _, slot := range slots {
		if _, err := stmt.ExecContext(ctx, slot.ID, slot.RoomID, slot.StartsAt, slot.EndsAt, slot.CreatedAt); err != nil {
			return err
		}
	}

	return tx.Commit()
}

func (s *Store) ListSlotsByRoomAndDate(ctx context.Context, roomID string, date time.Time) ([]domain.Slot, error) {
	start := startOfDay(date)
	end := start.Add(24 * time.Hour)

	rows, err := s.db.QueryContext(
		ctx,
		`
		SELECT id, room_id, starts_at, ends_at, created_at
		FROM slots
		WHERE room_id = $1
			AND starts_at >= $2
			AND starts_at < $3
		ORDER BY starts_at ASC
		`,
		roomID,
		start,
		end,
	)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	slots := make([]domain.Slot, 0)
	for rows.Next() {
		var slot domain.Slot
		if err := rows.Scan(&slot.ID, &slot.RoomID, &slot.StartsAt, &slot.EndsAt, &slot.CreatedAt); err != nil {
			return nil, err
		}
		slots = append(slots, slot)
	}

	return slots, rows.Err()
}

func (s *Store) GetSlotByID(ctx context.Context, id string) (domain.Slot, error) {
	row := s.db.QueryRowContext(
		ctx,
		`SELECT id, room_id, starts_at, ends_at, created_at FROM slots WHERE id = $1`,
		id,
	)

	var slot domain.Slot
	if err := row.Scan(&slot.ID, &slot.RoomID, &slot.StartsAt, &slot.EndsAt, &slot.CreatedAt); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return domain.Slot{}, domain.ErrNotFound
		}
		return domain.Slot{}, err
	}

	return slot, nil
}

func (s *Store) CreateBooking(ctx context.Context, booking domain.Booking) error {
	_, err := s.db.ExecContext(
		ctx,
		`
		INSERT INTO bookings (id, slot_id, user_id, status, conference_link, created_at, cancelled_at)
		VALUES ($1, $2, $3, $4, $5, $6, $7)
		`,
		booking.ID,
		booking.SlotID,
		booking.UserID,
		string(booking.Status),
		nullString(booking.ConferenceLink),
		booking.CreatedAt,
		booking.CancelledAt,
	)
	if err != nil {
		if isUniqueViolation(err) {
			return domain.NewSlotAlreadyBooked("slot is already booked")
		}
		return err
	}

	return nil
}

func (s *Store) UpdateBookingConferenceLink(ctx context.Context, bookingID string, conferenceLink *string) error {
	result, err := s.db.ExecContext(
		ctx,
		`
		UPDATE bookings
		SET conference_link = $1
		WHERE id = $2
		`,
		nullString(conferenceLink),
		bookingID,
	)
	if err != nil {
		return err
	}

	rowsAffected, err := result.RowsAffected()
	if err != nil {
		return err
	}

	if rowsAffected == 0 {
		return domain.ErrNotFound
	}

	return nil
}

func (s *Store) GetBookingByID(ctx context.Context, id string) (domain.Booking, error) {
	row := s.db.QueryRowContext(
		ctx,
		`
		SELECT id, slot_id, user_id, status, conference_link, created_at, cancelled_at
		FROM bookings
		WHERE id = $1
		`,
		id,
	)

	var booking domain.Booking
	var status string
	var conferenceLink sql.NullString
	if err := row.Scan(
		&booking.ID,
		&booking.SlotID,
		&booking.UserID,
		&status,
		&conferenceLink,
		&booking.CreatedAt,
		&booking.CancelledAt,
	); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return domain.Booking{}, domain.ErrNotFound
		}
		return domain.Booking{}, err
	}

	booking.Status = domain.BookingStatus(status)
	booking.ConferenceLink = toStringPointer(conferenceLink)
	return booking, nil
}

func (s *Store) CancelBooking(ctx context.Context, bookingID string, userID string, cancelledAt time.Time) (bool, error) {
	result, err := s.db.ExecContext(
		ctx,
		`
		UPDATE bookings
		SET status = $1, cancelled_at = $2
		WHERE id = $3 AND user_id = $4 AND status = $5
		`,
		string(domain.BookingStatusCancelled),
		cancelledAt,
		bookingID,
		userID,
		string(domain.BookingStatusActive),
	)
	if err != nil {
		return false, err
	}

	rowsAffected, err := result.RowsAffected()
	if err != nil {
		return false, err
	}

	return rowsAffected > 0, nil
}

func (s *Store) ListActiveBookingsBySlotIDs(ctx context.Context, slotIDs []string) (map[string]domain.Booking, error) {
	if len(slotIDs) == 0 {
		return map[string]domain.Booking{}, nil
	}

	query, args := buildInQuery(
		`
		SELECT id, slot_id, user_id, status, conference_link, created_at, cancelled_at
		FROM bookings
		WHERE status = $1 AND slot_id IN (%s)
		`,
		append([]any{string(domain.BookingStatusActive)}, stringSliceToAny(slotIDs)...)...,
	)

	rows, err := s.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	bookings := make(map[string]domain.Booking)
	for rows.Next() {
		var booking domain.Booking
		var status string
		var conferenceLink sql.NullString
		if err := rows.Scan(
			&booking.ID,
			&booking.SlotID,
			&booking.UserID,
			&status,
			&conferenceLink,
			&booking.CreatedAt,
			&booking.CancelledAt,
		); err != nil {
			return nil, err
		}

		booking.Status = domain.BookingStatus(status)
		booking.ConferenceLink = toStringPointer(conferenceLink)
		bookings[booking.SlotID] = booking
	}

	return bookings, rows.Err()
}

func (s *Store) ListUserFutureBookings(ctx context.Context, userID string, now time.Time) ([]domain.BookingView, error) {
	rows, err := s.db.QueryContext(
		ctx,
		`
		SELECT
			b.id, b.slot_id, b.user_id, b.status, b.conference_link, b.created_at, b.cancelled_at,
			s.id, s.room_id, s.starts_at, s.ends_at, s.created_at,
			r.id, r.name, r.description, r.capacity, r.created_at
		FROM bookings b
		JOIN slots s ON s.id = b.slot_id
		JOIN rooms r ON r.id = s.room_id
		WHERE b.user_id = $1
			AND b.status = $2
			AND s.starts_at >= $3
		ORDER BY s.starts_at ASC, b.created_at ASC
		`,
		userID,
		string(domain.BookingStatusActive),
		now,
	)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	views := make([]domain.BookingView, 0)
	for rows.Next() {
		view, err := scanBookingView(rows)
		if err != nil {
			return nil, err
		}
		views = append(views, view)
	}

	return views, rows.Err()
}

func (s *Store) ListAllBookings(ctx context.Context, pagination domain.Pagination) (domain.BookingPage, error) {
	var total int
	if err := s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM bookings`).Scan(&total); err != nil {
		return domain.BookingPage{}, err
	}

	offset := (pagination.Page - 1) * pagination.PageSize
	rows, err := s.db.QueryContext(
		ctx,
		`
		SELECT
			b.id, b.slot_id, b.user_id, b.status, b.conference_link, b.created_at, b.cancelled_at,
			s.id, s.room_id, s.starts_at, s.ends_at, s.created_at,
			r.id, r.name, r.description, r.capacity, r.created_at
		FROM bookings b
		JOIN slots s ON s.id = b.slot_id
		JOIN rooms r ON r.id = s.room_id
		ORDER BY s.starts_at ASC, b.created_at DESC
		LIMIT $1 OFFSET $2
		`,
		pagination.PageSize,
		offset,
	)
	if err != nil {
		return domain.BookingPage{}, err
	}
	defer rows.Close()

	views := make([]domain.BookingView, 0)
	for rows.Next() {
		view, err := scanBookingView(rows)
		if err != nil {
			return domain.BookingPage{}, err
		}
		views = append(views, view)
	}

	return domain.BookingPage{
		Items:    views,
		Page:     pagination.Page,
		PageSize: pagination.PageSize,
		Total:    total,
	}, rows.Err()
}

func scanBookingView(scanner interface {
	Scan(dest ...any) error
}) (domain.BookingView, error) {
	var view domain.BookingView
	var status string
	var conferenceLink sql.NullString
	var description sql.NullString
	var capacity sql.NullInt32
	if err := scanner.Scan(
		&view.Booking.ID,
		&view.Booking.SlotID,
		&view.Booking.UserID,
		&status,
		&conferenceLink,
		&view.Booking.CreatedAt,
		&view.Booking.CancelledAt,
		&view.Slot.ID,
		&view.Slot.RoomID,
		&view.Slot.StartsAt,
		&view.Slot.EndsAt,
		&view.Slot.CreatedAt,
		&view.Room.ID,
		&view.Room.Name,
		&description,
		&capacity,
		&view.Room.CreatedAt,
	); err != nil {
		return domain.BookingView{}, err
	}

	view.Booking.Status = domain.BookingStatus(status)
	view.Booking.ConferenceLink = toStringPointer(conferenceLink)
	view.Room.Description = toStringPointer(description)
	view.Room.Capacity = toIntPointer(capacity)
	return view, nil
}

func serializeWeekdays(weekdays []time.Weekday) string {
	parts := make([]string, 0, len(weekdays))
	for _, weekday := range weekdays {
		parts = append(parts, strconv.Itoa(int(weekday)))
	}
	return strings.Join(parts, ",")
}

func parseWeekdays(value string) []time.Weekday {
	if value == "" {
		return []time.Weekday{}
	}

	parts := strings.Split(value, ",")
	weekdays := make([]time.Weekday, 0, len(parts))
	for _, part := range parts {
		number, err := strconv.Atoi(strings.TrimSpace(part))
		if err != nil {
			continue
		}
		weekdays = append(weekdays, time.Weekday(number))
	}
	return weekdays
}

func nullString(value *string) any {
	if value == nil {
		return nil
	}
	return *value
}

func nullInt(value *int) any {
	if value == nil {
		return nil
	}
	return *value
}

func toStringPointer(value sql.NullString) *string {
	if !value.Valid {
		return nil
	}

	copied := value.String
	return &copied
}

func toIntPointer(value sql.NullInt32) *int {
	if !value.Valid {
		return nil
	}

	copied := int(value.Int32)
	return &copied
}

func isUniqueViolation(err error) bool {
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) {
		return pgErr.Code == "23505"
	}
	return false
}

func buildInQuery(template string, args ...any) (string, []any) {
	if len(args) == 0 {
		return fmt.Sprintf(template, ""), args
	}

	placeholders := make([]string, 0, len(args)-1)
	for i := 1; i < len(args); i++ {
		placeholders = append(placeholders, fmt.Sprintf("$%d", i+1))
	}

	return fmt.Sprintf(template, strings.Join(placeholders, ", ")), args
}

func stringSliceToAny(values []string) []any {
	result := make([]any, 0, len(values))
	for _, value := range values {
		result = append(result, value)
	}
	return result
}

func startOfDay(value time.Time) time.Time {
	value = value.UTC()
	return time.Date(value.Year(), value.Month(), value.Day(), 0, 0, 0, 0, time.UTC)
}
