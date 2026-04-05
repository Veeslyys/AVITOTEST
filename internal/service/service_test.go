package service

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/hozyain/avito-room-booking/internal/auth"
	"github.com/hozyain/avito-room-booking/internal/clock"
	"github.com/hozyain/avito-room-booking/internal/domain"
	"github.com/hozyain/avito-room-booking/internal/store/memory"
)

func TestAuthServiceDummyLoginRejectsUnknownRole(t *testing.T) {
	t.Parallel()

	store := memory.NewStore()
	clk := clock.FixedClock{Value: time.Date(2026, 4, 6, 8, 0, 0, 0, time.UTC)}
	service := NewAuthService(store, clk, auth.NewJWTManager("secret", time.Hour))

	_, err := service.DummyLogin(context.Background(), "manager")
	if err == nil {
		t.Fatalf("expected error, got nil")
	}

	var appErr *domain.AppError
	if !strings.Contains(err.Error(), "role") {
		t.Fatalf("expected role validation error, got %v", err)
	}
	if !errors.As(err, &appErr) || appErr.Status != 400 {
		t.Fatalf("expected bad request error, got %v", err)
	}
}

func TestRoomServiceCreateScheduleRejectsDuplicate(t *testing.T) {
	t.Parallel()

	ctx := context.Background()
	store := memory.NewStore()
	clk := clock.FixedClock{Value: time.Date(2026, 4, 6, 8, 0, 0, 0, time.UTC)}
	roomService := NewRoomService(store, clk)

	admin := domain.AuthClaims{UserID: DummyAdminID, Role: domain.RoleAdmin}
	room, err := roomService.CreateRoom(ctx, admin, "Delta", nil, intPointer(6))
	if err != nil {
		t.Fatalf("create room: %v", err)
	}

	if _, err := roomService.CreateSchedule(ctx, admin, room.ID, []time.Weekday{time.Monday}, 9*60, 11*60); err != nil {
		t.Fatalf("create first schedule: %v", err)
	}

	_, err = roomService.CreateSchedule(ctx, admin, room.ID, []time.Weekday{time.Tuesday}, 9*60, 11*60)
	if err == nil {
		t.Fatalf("expected duplicate schedule error, got nil")
	}

	var appErr *domain.AppError
	if !errors.As(err, &appErr) || appErr.Status != 409 {
		t.Fatalf("expected conflict error, got %v", err)
	}
}

func TestRoomServiceListAvailableSlotsFiltersPastAndBooked(t *testing.T) {
	t.Parallel()

	ctx := context.Background()
	store := memory.NewStore()
	clk := clock.FixedClock{Value: time.Date(2026, 4, 6, 9, 15, 0, 0, time.UTC)}
	roomService := NewRoomService(store, clk)
	bookingService := NewBookingService(store, clk, MockConferenceService{BaseURL: "https://conference.local"})

	admin := domain.AuthClaims{UserID: DummyAdminID, Role: domain.RoleAdmin}
	user := domain.AuthClaims{UserID: DummyUserID, Role: domain.RoleUser}

	room, err := roomService.CreateRoom(ctx, admin, "Gamma", nil, intPointer(8))
	if err != nil {
		t.Fatalf("create room: %v", err)
	}

	if _, err := roomService.CreateSchedule(ctx, admin, room.ID, []time.Weekday{time.Monday}, 9*60, 11*60); err != nil {
		t.Fatalf("create schedule: %v", err)
	}

	slots, err := store.ListSlotsByRoomAndDate(ctx, room.ID, time.Date(2026, 4, 6, 0, 0, 0, 0, time.UTC))
	if err != nil {
		t.Fatalf("list slots: %v", err)
	}

	if len(slots) != 4 {
		t.Fatalf("expected 4 prewarmed slots, got %d", len(slots))
	}

	if _, err := bookingService.CreateBooking(ctx, user, slots[2].ID, false); err != nil {
		t.Fatalf("create booking: %v", err)
	}

	available, err := roomService.ListAvailableSlots(ctx, room.ID, time.Date(2026, 4, 6, 0, 0, 0, 0, time.UTC))
	if err != nil {
		t.Fatalf("list available slots: %v", err)
	}

	if len(available) != 2 {
		t.Fatalf("expected 2 available slots, got %d", len(available))
	}

	if !available[0].StartsAt.Equal(time.Date(2026, 4, 6, 9, 30, 0, 0, time.UTC)) {
		t.Fatalf("unexpected first available slot: %s", available[0].StartsAt)
	}

	if !available[1].StartsAt.Equal(time.Date(2026, 4, 6, 10, 30, 0, 0, time.UTC)) {
		t.Fatalf("unexpected second available slot: %s", available[1].StartsAt)
	}
}

func TestBookingServiceCreateBookingRejectsPastSlot(t *testing.T) {
	t.Parallel()

	ctx := context.Background()
	store := memory.NewStore()
	clk := clock.FixedClock{Value: time.Date(2026, 4, 6, 10, 0, 0, 0, time.UTC)}
	roomService := NewRoomService(store, clk)
	bookingService := NewBookingService(store, clk, MockConferenceService{BaseURL: "https://conference.local"})

	admin := domain.AuthClaims{UserID: DummyAdminID, Role: domain.RoleAdmin}
	user := domain.AuthClaims{UserID: DummyUserID, Role: domain.RoleUser}

	room, err := roomService.CreateRoom(ctx, admin, "Omega", nil, intPointer(4))
	if err != nil {
		t.Fatalf("create room: %v", err)
	}

	if _, err := roomService.CreateSchedule(ctx, admin, room.ID, []time.Weekday{time.Monday}, 9*60, 10*60); err != nil {
		t.Fatalf("create schedule: %v", err)
	}

	slots, err := store.ListSlotsByRoomAndDate(ctx, room.ID, time.Date(2026, 4, 6, 0, 0, 0, 0, time.UTC))
	if err != nil {
		t.Fatalf("list slots: %v", err)
	}

	_, err = bookingService.CreateBooking(ctx, user, slots[len(slots)-1].ID, false)
	if err == nil {
		t.Fatalf("expected past-slot error, got nil")
	}

	var appErr *domain.AppError
	if !errors.As(err, &appErr) || appErr.Status != 400 {
		t.Fatalf("expected bad request for past slot, got %v", err)
	}
}

func TestBookingServiceCancelBookingIsIdempotent(t *testing.T) {
	t.Parallel()

	ctx := context.Background()
	store := memory.NewStore()
	clk := clock.FixedClock{Value: time.Date(2026, 4, 6, 8, 0, 0, 0, time.UTC)}
	roomService := NewRoomService(store, clk)
	bookingService := NewBookingService(store, clk, MockConferenceService{BaseURL: "https://conference.local"})

	admin := domain.AuthClaims{UserID: DummyAdminID, Role: domain.RoleAdmin}
	user := domain.AuthClaims{UserID: DummyUserID, Role: domain.RoleUser}

	room, err := roomService.CreateRoom(ctx, admin, "Sigma", nil, intPointer(8))
	if err != nil {
		t.Fatalf("create room: %v", err)
	}

	if _, err := roomService.CreateSchedule(ctx, admin, room.ID, []time.Weekday{time.Monday}, 9*60, 10*60); err != nil {
		t.Fatalf("create schedule: %v", err)
	}

	slots, err := roomService.ListAvailableSlots(ctx, room.ID, time.Date(2026, 4, 6, 0, 0, 0, 0, time.UTC))
	if err != nil {
		t.Fatalf("list slots: %v", err)
	}

	created, err := bookingService.CreateBooking(ctx, user, slots[0].ID, false)
	if err != nil {
		t.Fatalf("create booking: %v", err)
	}

	cancelled, err := bookingService.CancelBooking(ctx, user, created.Booking.ID)
	if err != nil {
		t.Fatalf("cancel booking: %v", err)
	}

	if cancelled.Booking.Status != domain.BookingStatusCancelled {
		t.Fatalf("expected cancelled status, got %s", cancelled.Booking.Status)
	}

	cancelledAgain, err := bookingService.CancelBooking(ctx, user, created.Booking.ID)
	if err != nil {
		t.Fatalf("cancel booking again: %v", err)
	}

	if cancelledAgain.Booking.Status != domain.BookingStatusCancelled {
		t.Fatalf("expected cancelled status on second cancel, got %s", cancelledAgain.Booking.Status)
	}
}

func TestBookingServiceListMyBookingsReturnsOnlyFutureSlots(t *testing.T) {
	t.Parallel()

	ctx := context.Background()
	store := memory.NewStore()
	clk := clock.FixedClock{Value: time.Date(2026, 4, 6, 12, 0, 0, 0, time.UTC)}
	bookingService := NewBookingService(store, clk, MockConferenceService{BaseURL: "https://conference.local"})

	room := domain.Room{
		ID:        "room-1",
		Name:      "Atlas",
		CreatedAt: clk.Now(),
	}
	if err := store.CreateRoom(ctx, room); err != nil {
		t.Fatalf("create room: %v", err)
	}

	pastSlot := domain.Slot{
		ID:        "slot-past",
		RoomID:    room.ID,
		StartsAt:  time.Date(2026, 4, 6, 9, 0, 0, 0, time.UTC),
		EndsAt:    time.Date(2026, 4, 6, 9, 30, 0, 0, time.UTC),
		CreatedAt: clk.Now(),
	}
	futureSlot := domain.Slot{
		ID:        "slot-future",
		RoomID:    room.ID,
		StartsAt:  time.Date(2026, 4, 6, 13, 0, 0, 0, time.UTC),
		EndsAt:    time.Date(2026, 4, 6, 13, 30, 0, 0, time.UTC),
		CreatedAt: clk.Now(),
	}

	if err := store.EnsureSlots(ctx, []domain.Slot{pastSlot, futureSlot}); err != nil {
		t.Fatalf("ensure slots: %v", err)
	}

	if err := store.CreateBooking(ctx, domain.Booking{
		ID:        "booking-past",
		SlotID:    pastSlot.ID,
		UserID:    DummyUserID,
		Status:    domain.BookingStatusActive,
		CreatedAt: clk.Now(),
	}); err != nil {
		t.Fatalf("create past booking: %v", err)
	}

	if err := store.CreateBooking(ctx, domain.Booking{
		ID:        "booking-future",
		SlotID:    futureSlot.ID,
		UserID:    DummyUserID,
		Status:    domain.BookingStatusActive,
		CreatedAt: clk.Now(),
	}); err != nil {
		t.Fatalf("create future booking: %v", err)
	}

	bookings, err := bookingService.ListMyBookings(ctx, domain.AuthClaims{
		UserID: DummyUserID,
		Role:   domain.RoleUser,
	})
	if err != nil {
		t.Fatalf("list my bookings: %v", err)
	}

	if len(bookings) != 1 {
		t.Fatalf("expected 1 future booking, got %d", len(bookings))
	}

	if bookings[0].Booking.ID != "booking-future" {
		t.Fatalf("unexpected booking returned: %s", bookings[0].Booking.ID)
	}
}

func TestBookingServiceCreateBookingKeepsBookingWhenConferenceLinkFails(t *testing.T) {
	t.Parallel()

	ctx := context.Background()
	store := memory.NewStore()
	clk := clock.FixedClock{Value: time.Date(2026, 4, 6, 8, 0, 0, 0, time.UTC)}
	roomService := NewRoomService(store, clk)
	bookingService := NewBookingService(store, clk, MockConferenceService{BaseURL: "https://conference.local", Fail: true})

	admin := domain.AuthClaims{UserID: DummyAdminID, Role: domain.RoleAdmin}
	user := domain.AuthClaims{UserID: DummyUserID, Role: domain.RoleUser}

	room, err := roomService.CreateRoom(ctx, admin, "Lambda", nil, intPointer(4))
	if err != nil {
		t.Fatalf("create room: %v", err)
	}

	if _, err := roomService.CreateSchedule(ctx, admin, room.ID, []time.Weekday{time.Monday}, 9*60, 10*60); err != nil {
		t.Fatalf("create schedule: %v", err)
	}

	slots, err := roomService.ListAvailableSlots(ctx, room.ID, time.Date(2026, 4, 6, 0, 0, 0, 0, time.UTC))
	if err != nil {
		t.Fatalf("list slots: %v", err)
	}

	created, err := bookingService.CreateBooking(ctx, user, slots[0].ID, true)
	if err != nil {
		t.Fatalf("create booking with failed conference service: %v", err)
	}

	if created.Booking.Status != domain.BookingStatusActive {
		t.Fatalf("expected active booking, got %s", created.Booking.Status)
	}

	if created.Booking.ConferenceLink != nil {
		t.Fatalf("expected conference link to stay nil on best-effort failure")
	}
}

func intPointer(value int) *int {
	return &value
}
