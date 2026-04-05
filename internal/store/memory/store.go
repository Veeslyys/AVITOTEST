package memory

import (
	"context"
	"sort"
	"sync"
	"time"

	"github.com/hozyain/avito-room-booking/internal/domain"
)

type Store struct {
	mu        sync.RWMutex
	users     map[string]domain.User
	rooms     map[string]domain.Room
	schedules map[string]domain.Schedule
	slots     map[string]domain.Slot
	bookings  map[string]domain.Booking
}

func NewStore() *Store {
	return &Store{
		users:     make(map[string]domain.User),
		rooms:     make(map[string]domain.Room),
		schedules: make(map[string]domain.Schedule),
		slots:     make(map[string]domain.Slot),
		bookings:  make(map[string]domain.Booking),
	}
}

func (s *Store) UpsertUser(_ context.Context, user domain.User) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	s.users[user.ID] = user
	return nil
}

func (s *Store) GetUserByID(_ context.Context, id string) (domain.User, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	user, ok := s.users[id]
	if !ok {
		return domain.User{}, domain.ErrNotFound
	}

	return user, nil
}

func (s *Store) CreateRoom(_ context.Context, room domain.Room) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	s.rooms[room.ID] = room
	return nil
}

func (s *Store) ListRooms(_ context.Context) ([]domain.Room, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	rooms := make([]domain.Room, 0, len(s.rooms))
	for _, room := range s.rooms {
		rooms = append(rooms, room)
	}

	sort.Slice(rooms, func(i int, j int) bool {
		return rooms[i].Name < rooms[j].Name
	})

	return rooms, nil
}

func (s *Store) GetRoomByID(_ context.Context, id string) (domain.Room, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	room, ok := s.rooms[id]
	if !ok {
		return domain.Room{}, domain.ErrNotFound
	}

	return room, nil
}

func (s *Store) CreateSchedule(_ context.Context, schedule domain.Schedule) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	if _, exists := s.schedules[schedule.RoomID]; exists {
		return domain.NewScheduleExists("schedule for this room already exists and cannot be changed")
	}

	s.schedules[schedule.RoomID] = schedule
	return nil
}

func (s *Store) GetScheduleByRoomID(_ context.Context, roomID string) (domain.Schedule, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	schedule, ok := s.schedules[roomID]
	if !ok {
		return domain.Schedule{}, domain.ErrNotFound
	}

	return schedule, nil
}

func (s *Store) EnsureSlots(_ context.Context, slots []domain.Slot) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	for _, slot := range slots {
		if _, exists := s.findSlotByRoomAndStart(slot.RoomID, slot.StartsAt); exists {
			continue
		}

		s.slots[slot.ID] = slot
	}

	return nil
}

func (s *Store) ListSlotsByRoomAndDate(_ context.Context, roomID string, date time.Time) ([]domain.Slot, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	start := startOfDay(date)
	end := start.Add(24 * time.Hour)

	slots := make([]domain.Slot, 0)
	for _, slot := range s.slots {
		if slot.RoomID != roomID {
			continue
		}

		if slot.StartsAt.Before(start) || !slot.StartsAt.Before(end) {
			continue
		}

		slots = append(slots, slot)
	}

	sort.Slice(slots, func(i int, j int) bool {
		return slots[i].StartsAt.Before(slots[j].StartsAt)
	})

	return slots, nil
}

func (s *Store) GetSlotByID(_ context.Context, id string) (domain.Slot, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	slot, ok := s.slots[id]
	if !ok {
		return domain.Slot{}, domain.ErrNotFound
	}

	return slot, nil
}

func (s *Store) CreateBooking(_ context.Context, booking domain.Booking) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	for _, existing := range s.bookings {
		if existing.SlotID == booking.SlotID && existing.Status == domain.BookingStatusActive {
			return domain.NewSlotAlreadyBooked("slot is already booked")
		}
	}

	s.bookings[booking.ID] = booking
	return nil
}

func (s *Store) UpdateBookingConferenceLink(_ context.Context, bookingID string, conferenceLink *string) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	booking, ok := s.bookings[bookingID]
	if !ok {
		return domain.ErrNotFound
	}

	booking.ConferenceLink = cloneStringPointer(conferenceLink)
	s.bookings[bookingID] = booking
	return nil
}

func (s *Store) GetBookingByID(_ context.Context, id string) (domain.Booking, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	booking, ok := s.bookings[id]
	if !ok {
		return domain.Booking{}, domain.ErrNotFound
	}

	return booking, nil
}

func (s *Store) CancelBooking(_ context.Context, bookingID string, userID string, cancelledAt time.Time) (bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	booking, ok := s.bookings[bookingID]
	if !ok {
		return false, domain.ErrNotFound
	}

	if booking.UserID != userID {
		return false, domain.NewForbidden("cannot cancel another user's booking")
	}

	if booking.Status == domain.BookingStatusCancelled {
		return false, nil
	}

	booking.Status = domain.BookingStatusCancelled
	booking.CancelledAt = &cancelledAt
	s.bookings[bookingID] = booking
	return true, nil
}

func (s *Store) ListActiveBookingsBySlotIDs(_ context.Context, slotIDs []string) (map[string]domain.Booking, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	slotSet := make(map[string]struct{}, len(slotIDs))
	for _, slotID := range slotIDs {
		slotSet[slotID] = struct{}{}
	}

	bookings := make(map[string]domain.Booking)
	for _, booking := range s.bookings {
		if booking.Status != domain.BookingStatusActive {
			continue
		}

		if _, ok := slotSet[booking.SlotID]; ok {
			bookings[booking.SlotID] = booking
		}
	}

	return bookings, nil
}

func (s *Store) ListUserFutureBookings(_ context.Context, userID string, now time.Time) ([]domain.BookingView, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	views := make([]domain.BookingView, 0)
	for _, booking := range s.bookings {
		if booking.UserID != userID {
			continue
		}

		if booking.Status != domain.BookingStatusActive {
			continue
		}

		slot, ok := s.slots[booking.SlotID]
		if !ok || slot.StartsAt.Before(now) {
			continue
		}

		room, ok := s.rooms[slot.RoomID]
		if !ok {
			continue
		}

		views = append(views, domain.BookingView{
			Booking: booking,
			Slot:    slot,
			Room:    room,
		})
	}

	sort.Slice(views, func(i int, j int) bool {
		return views[i].Slot.StartsAt.Before(views[j].Slot.StartsAt)
	})

	return views, nil
}

func (s *Store) ListAllBookings(_ context.Context, pagination domain.Pagination) (domain.BookingPage, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	views := make([]domain.BookingView, 0, len(s.bookings))
	for _, booking := range s.bookings {
		slot, ok := s.slots[booking.SlotID]
		if !ok {
			continue
		}

		room, ok := s.rooms[slot.RoomID]
		if !ok {
			continue
		}

		views = append(views, domain.BookingView{
			Booking: booking,
			Slot:    slot,
			Room:    room,
		})
	}

	sort.Slice(views, func(i int, j int) bool {
		if views[i].Slot.StartsAt.Equal(views[j].Slot.StartsAt) {
			return views[i].Booking.CreatedAt.After(views[j].Booking.CreatedAt)
		}
		return views[i].Slot.StartsAt.Before(views[j].Slot.StartsAt)
	})

	total := len(views)
	start := (pagination.Page - 1) * pagination.PageSize
	if start >= total {
		return domain.BookingPage{
			Items:    []domain.BookingView{},
			Page:     pagination.Page,
			PageSize: pagination.PageSize,
			Total:    total,
		}, nil
	}

	end := start + pagination.PageSize
	if end > total {
		end = total
	}

	return domain.BookingPage{
		Items:    views[start:end],
		Page:     pagination.Page,
		PageSize: pagination.PageSize,
		Total:    total,
	}, nil
}

func (s *Store) findSlotByRoomAndStart(roomID string, startsAt time.Time) (domain.Slot, bool) {
	for _, slot := range s.slots {
		if slot.RoomID == roomID && slot.StartsAt.Equal(startsAt) {
			return slot, true
		}
	}

	return domain.Slot{}, false
}

func startOfDay(value time.Time) time.Time {
	value = value.UTC()
	return time.Date(value.Year(), value.Month(), value.Day(), 0, 0, 0, 0, time.UTC)
}

func cloneStringPointer(value *string) *string {
	if value == nil {
		return nil
	}

	copied := *value
	return &copied
}
