package postgres

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"regexp"
	"testing"
	"time"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/hozyain/avito-room-booking/internal/domain"
	"github.com/jackc/pgx/v5/pgconn"
)

func TestCreateScheduleMapsUniqueViolationToConflict(t *testing.T) {
	t.Parallel()

	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatalf("new sqlmock: %v", err)
	}
	defer func() { _ = db.Close() }()

	store := NewStore(db)
	schedule := domain.Schedule{
		RoomID:      "00000000-0000-0000-0000-000000000010",
		Weekdays:    []time.Weekday{time.Monday, time.Wednesday},
		StartMinute: 540,
		EndMinute:   660,
		CreatedAt:   time.Date(2026, 4, 6, 8, 0, 0, 0, time.UTC),
	}

	mock.ExpectExec(regexp.QuoteMeta(`
		INSERT INTO schedules (room_id, weekdays, start_minute, end_minute, created_at)
		VALUES ($1, $2, $3, $4, $5)
	`)).
		WithArgs(schedule.RoomID, "1,3", schedule.StartMinute, schedule.EndMinute, schedule.CreatedAt).
		WillReturnError(&pgconn.PgError{Code: "23505"})

	err = store.CreateSchedule(context.Background(), schedule)
	if err == nil {
		t.Fatalf("expected conflict error, got nil")
	}

	var appErr *domain.AppError
	if !errors.As(err, &appErr) || appErr.Status != 409 {
		t.Fatalf("expected conflict app error, got %v", err)
	}

	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatalf("expectations: %v", err)
	}
}

func TestEnsureSlotsUsesTransaction(t *testing.T) {
	t.Parallel()

	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatalf("new sqlmock: %v", err)
	}
	defer func() { _ = db.Close() }()

	store := NewStore(db)
	slots := []domain.Slot{
		{
			ID:        "slot-1",
			RoomID:    "room-1",
			StartsAt:  time.Date(2026, 4, 6, 9, 0, 0, 0, time.UTC),
			EndsAt:    time.Date(2026, 4, 6, 9, 30, 0, 0, time.UTC),
			CreatedAt: time.Date(2026, 4, 6, 8, 0, 0, 0, time.UTC),
		},
		{
			ID:        "slot-2",
			RoomID:    "room-1",
			StartsAt:  time.Date(2026, 4, 6, 9, 30, 0, 0, time.UTC),
			EndsAt:    time.Date(2026, 4, 6, 10, 0, 0, 0, time.UTC),
			CreatedAt: time.Date(2026, 4, 6, 8, 0, 0, 0, time.UTC),
		},
	}

	mock.ExpectBegin()
	prepared := mock.ExpectPrepare(regexp.QuoteMeta(`
		INSERT INTO slots (id, room_id, starts_at, ends_at, created_at)
		VALUES ($1, $2, $3, $4, $5)
		ON CONFLICT (room_id, starts_at) DO NOTHING
	`))
	prepared.ExpectExec().
		WithArgs(slots[0].ID, slots[0].RoomID, slots[0].StartsAt, slots[0].EndsAt, slots[0].CreatedAt).
		WillReturnResult(sqlmock.NewResult(1, 1))
	prepared.ExpectExec().
		WithArgs(slots[1].ID, slots[1].RoomID, slots[1].StartsAt, slots[1].EndsAt, slots[1].CreatedAt).
		WillReturnResult(sqlmock.NewResult(1, 1))
	mock.ExpectCommit()

	if err := store.EnsureSlots(context.Background(), slots); err != nil {
		t.Fatalf("ensure slots: %v", err)
	}

	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatalf("expectations: %v", err)
	}
}

func TestListSlotsByRoomAndDate(t *testing.T) {
	t.Parallel()

	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatalf("new sqlmock: %v", err)
	}
	defer func() { _ = db.Close() }()

	store := NewStore(db)
	date := time.Date(2026, 4, 6, 0, 0, 0, 0, time.UTC)

	rows := sqlmock.NewRows([]string{"id", "room_id", "starts_at", "ends_at", "created_at"}).
		AddRow("slot-1", "room-1", time.Date(2026, 4, 6, 9, 0, 0, 0, time.UTC), time.Date(2026, 4, 6, 9, 30, 0, 0, time.UTC), time.Date(2026, 4, 6, 8, 0, 0, 0, time.UTC)).
		AddRow("slot-2", "room-1", time.Date(2026, 4, 6, 9, 30, 0, 0, time.UTC), time.Date(2026, 4, 6, 10, 0, 0, 0, time.UTC), time.Date(2026, 4, 6, 8, 0, 0, 0, time.UTC))

	mock.ExpectQuery(regexp.QuoteMeta(`
		SELECT id, room_id, starts_at, ends_at, created_at
		FROM slots
		WHERE room_id = $1
			AND starts_at >= $2
			AND starts_at < $3
		ORDER BY starts_at ASC
	`)).
		WithArgs("room-1", date, date.Add(24*time.Hour)).
		WillReturnRows(rows)

	slots, err := store.ListSlotsByRoomAndDate(context.Background(), "room-1", date)
	if err != nil {
		t.Fatalf("list slots: %v", err)
	}

	if len(slots) != 2 {
		t.Fatalf("expected 2 slots, got %d", len(slots))
	}

	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatalf("expectations: %v", err)
	}
}

func TestCreateBookingMapsUniqueViolationToConflict(t *testing.T) {
	t.Parallel()

	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatalf("new sqlmock: %v", err)
	}
	defer func() { _ = db.Close() }()

	store := NewStore(db)
	booking := domain.Booking{
		ID:        "booking-1",
		SlotID:    "slot-1",
		UserID:    "user-1",
		Status:    domain.BookingStatusActive,
		CreatedAt: time.Date(2026, 4, 6, 8, 0, 0, 0, time.UTC),
	}

	mock.ExpectExec(regexp.QuoteMeta(`
		INSERT INTO bookings (id, slot_id, user_id, status, conference_link, created_at, cancelled_at)
		VALUES ($1, $2, $3, $4, $5, $6, $7)
	`)).
		WithArgs(booking.ID, booking.SlotID, booking.UserID, string(booking.Status), nil, booking.CreatedAt, booking.CancelledAt).
		WillReturnError(&pgconn.PgError{Code: "23505"})

	err = store.CreateBooking(context.Background(), booking)
	if err == nil {
		t.Fatalf("expected conflict error, got nil")
	}

	var appErr *domain.AppError
	if !errors.As(err, &appErr) || appErr.Status != 409 {
		t.Fatalf("expected conflict app error, got %v", err)
	}
}

func TestListUserFutureBookings(t *testing.T) {
	t.Parallel()

	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatalf("new sqlmock: %v", err)
	}
	defer func() { _ = db.Close() }()

	store := NewStore(db)
	now := time.Date(2026, 4, 6, 8, 0, 0, 0, time.UTC)

	rows := sqlmock.NewRows([]string{
		"id", "slot_id", "user_id", "status", "conference_link", "created_at", "cancelled_at",
		"id", "room_id", "starts_at", "ends_at", "created_at",
		"id", "name", "description", "capacity", "created_at",
	}).AddRow(
		"booking-1", "slot-1", "user-1", "active", "https://conference.local/1", now, nil,
		"slot-1", "room-1", time.Date(2026, 4, 6, 9, 0, 0, 0, time.UTC), time.Date(2026, 4, 6, 9, 30, 0, 0, time.UTC), now,
		"room-1", "Mercury", "Quiet room", 6, now,
	)

	mock.ExpectQuery(regexp.QuoteMeta(`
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
	`)).
		WithArgs("user-1", string(domain.BookingStatusActive), now).
		WillReturnRows(rows)

	bookings, err := store.ListUserFutureBookings(context.Background(), "user-1", now)
	if err != nil {
		t.Fatalf("list user future bookings: %v", err)
	}

	if len(bookings) != 1 {
		t.Fatalf("expected 1 booking, got %d", len(bookings))
	}

	if bookings[0].Room.Name != "Mercury" {
		t.Fatalf("expected room Mercury, got %s", bookings[0].Room.Name)
	}
}

func TestListAllBookings(t *testing.T) {
	t.Parallel()

	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatalf("new sqlmock: %v", err)
	}
	defer func() { _ = db.Close() }()

	store := NewStore(db)
	now := time.Date(2026, 4, 6, 8, 0, 0, 0, time.UTC)

	mock.ExpectQuery(regexp.QuoteMeta(`SELECT COUNT(*) FROM bookings`)).
		WillReturnRows(sqlmock.NewRows([]string{"count"}).AddRow(3))

	rows := sqlmock.NewRows([]string{
		"id", "slot_id", "user_id", "status", "conference_link", "created_at", "cancelled_at",
		"id", "room_id", "starts_at", "ends_at", "created_at",
		"id", "name", "description", "capacity", "created_at",
	}).AddRow(
		"booking-1", "slot-1", "user-1", "active", "", now, nil,
		"slot-1", "room-1", time.Date(2026, 4, 6, 9, 0, 0, 0, time.UTC), time.Date(2026, 4, 6, 9, 30, 0, 0, time.UTC), now,
		"room-1", "Mercury", "Quiet room", 6, now,
	)

	mock.ExpectQuery(regexp.QuoteMeta(`
		SELECT
			b.id, b.slot_id, b.user_id, b.status, b.conference_link, b.created_at, b.cancelled_at,
			s.id, s.room_id, s.starts_at, s.ends_at, s.created_at,
			r.id, r.name, r.description, r.capacity, r.created_at
		FROM bookings b
		JOIN slots s ON s.id = b.slot_id
		JOIN rooms r ON r.id = s.room_id
		ORDER BY s.starts_at ASC, b.created_at DESC
		LIMIT $1 OFFSET $2
	`)).
		WithArgs(20, 0).
		WillReturnRows(rows)

	page, err := store.ListAllBookings(context.Background(), domain.Pagination{Page: 1, PageSize: 20})
	if err != nil {
		t.Fatalf("list all bookings: %v", err)
	}

	if page.Total != 3 {
		t.Fatalf("expected total 3, got %d", page.Total)
	}

	if len(page.Items) != 1 {
		t.Fatalf("expected 1 booking item, got %d", len(page.Items))
	}
}

func TestRunMigrationsAppliesPendingFiles(t *testing.T) {
	t.Parallel()

	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatalf("new sqlmock: %v", err)
	}
	defer func() { _ = db.Close() }()

	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "001_init.sql"), []byte("CREATE TABLE test_one (id INT);"), 0o644); err != nil {
		t.Fatalf("write migration 1: %v", err)
	}
	if err := os.WriteFile(filepath.Join(dir, "002_more.sql"), []byte("CREATE TABLE test_two (id INT);"), 0o644); err != nil {
		t.Fatalf("write migration 2: %v", err)
	}

	mock.ExpectExec(regexp.QuoteMeta(`
		CREATE TABLE IF NOT EXISTS schema_migrations (
			version TEXT PRIMARY KEY,
			applied_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
		)
	`)).
		WillReturnResult(sqlmock.NewResult(1, 1))

	mock.ExpectQuery(regexp.QuoteMeta(`SELECT EXISTS(SELECT 1 FROM schema_migrations WHERE version = $1)`)).
		WithArgs("001_init.sql").
		WillReturnRows(sqlmock.NewRows([]string{"exists"}).AddRow(false))
	mock.ExpectBegin()
	mock.ExpectExec(regexp.QuoteMeta("CREATE TABLE test_one (id INT);")).
		WillReturnResult(sqlmock.NewResult(1, 1))
	mock.ExpectExec(regexp.QuoteMeta(`INSERT INTO schema_migrations (version) VALUES ($1)`)).
		WithArgs("001_init.sql").
		WillReturnResult(sqlmock.NewResult(1, 1))
	mock.ExpectCommit()

	mock.ExpectQuery(regexp.QuoteMeta(`SELECT EXISTS(SELECT 1 FROM schema_migrations WHERE version = $1)`)).
		WithArgs("002_more.sql").
		WillReturnRows(sqlmock.NewRows([]string{"exists"}).AddRow(false))
	mock.ExpectBegin()
	mock.ExpectExec(regexp.QuoteMeta("CREATE TABLE test_two (id INT);")).
		WillReturnResult(sqlmock.NewResult(1, 1))
	mock.ExpectExec(regexp.QuoteMeta(`INSERT INTO schema_migrations (version) VALUES ($1)`)).
		WithArgs("002_more.sql").
		WillReturnResult(sqlmock.NewResult(1, 1))
	mock.ExpectCommit()

	if err := RunMigrations(context.Background(), db, dir); err != nil {
		t.Fatalf("run migrations: %v", err)
	}

	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatalf("expectations: %v", err)
	}
}

func TestHelpers(t *testing.T) {
	t.Parallel()

	if got := serializeWeekdays([]time.Weekday{time.Monday, time.Friday}); got != "1,5" {
		t.Fatalf("unexpected serialized weekdays: %s", got)
	}

	parsed := parseWeekdays("1,5")
	if len(parsed) != 2 || parsed[0] != time.Monday || parsed[1] != time.Friday {
		t.Fatalf("unexpected parsed weekdays: %#v", parsed)
	}

	query, args := buildInQuery("SELECT * FROM bookings WHERE status = $1 AND slot_id IN (%s)", "active", "slot-1", "slot-2")
	if query != "SELECT * FROM bookings WHERE status = $1 AND slot_id IN ($2, $3)" {
		t.Fatalf("unexpected query: %s", query)
	}
	if len(args) != 3 {
		t.Fatalf("unexpected args length: %d", len(args))
	}

	if nullString(nil) != nil {
		t.Fatalf("expected nil for nil string pointer")
	}

	if !isUniqueViolation(&pgconn.PgError{Code: "23505"}) {
		t.Fatalf("expected unique violation to be detected")
	}
}
