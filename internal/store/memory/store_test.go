package memory

import (
	"context"
	"testing"
	"time"

	"github.com/hozyain/avito-room-booking/internal/domain"
)

func TestStoreUsersRoomsAndSchedules(t *testing.T) {
	t.Parallel()

	ctx := context.Background()
	store := NewStore()
	now := time.Date(2026, 4, 6, 8, 0, 0, 0, time.UTC)

	user := domain.User{
		ID:           "user-1",
		Email:        "user@example.com",
		Role:         domain.RoleUser,
		RegisteredAt: now,
	}
	if err := store.UpsertUser(ctx, user); err != nil {
		t.Fatalf("upsert user: %v", err)
	}

	gotUser, err := store.GetUserByID(ctx, user.ID)
	if err != nil {
		t.Fatalf("get user: %v", err)
	}
	if gotUser.Email != user.Email {
		t.Fatalf("unexpected user email: %s", gotUser.Email)
	}

	roomA := domain.Room{ID: "room-a", Name: "Beta", CreatedAt: now}
	roomB := domain.Room{ID: "room-b", Name: "Alpha", CreatedAt: now}
	if err := store.CreateRoom(ctx, roomA); err != nil {
		t.Fatalf("create room A: %v", err)
	}
	if err := store.CreateRoom(ctx, roomB); err != nil {
		t.Fatalf("create room B: %v", err)
	}

	rooms, err := store.ListRooms(ctx)
	if err != nil {
		t.Fatalf("list rooms: %v", err)
	}
	if len(rooms) != 2 || rooms[0].Name != "Alpha" || rooms[1].Name != "Beta" {
		t.Fatalf("rooms are not sorted as expected: %#v", rooms)
	}

	gotRoom, err := store.GetRoomByID(ctx, roomA.ID)
	if err != nil {
		t.Fatalf("get room: %v", err)
	}
	if gotRoom.Name != roomA.Name {
		t.Fatalf("unexpected room name: %s", gotRoom.Name)
	}

	schedule := domain.Schedule{
		RoomID:      roomA.ID,
		Weekdays:    []time.Weekday{time.Monday, time.Tuesday},
		StartMinute: 540,
		EndMinute:   660,
		CreatedAt:   now,
	}
	if err := store.CreateSchedule(ctx, schedule); err != nil {
		t.Fatalf("create schedule: %v", err)
	}

	gotSchedule, err := store.GetScheduleByRoomID(ctx, roomA.ID)
	if err != nil {
		t.Fatalf("get schedule: %v", err)
	}
	if gotSchedule.EndMinute != 660 {
		t.Fatalf("unexpected schedule end minute: %d", gotSchedule.EndMinute)
	}
}

func TestStoreSlotsAndBookingsLifecycle(t *testing.T) {
	t.Parallel()

	ctx := context.Background()
	store := NewStore()
	now := time.Date(2026, 4, 6, 8, 0, 0, 0, time.UTC)

	room := domain.Room{ID: "room-1", Name: "Atlas", CreatedAt: now}
	if err := store.CreateRoom(ctx, room); err != nil {
		t.Fatalf("create room: %v", err)
	}

	slots := []domain.Slot{
		{
			ID:        "slot-1",
			RoomID:    room.ID,
			StartsAt:  time.Date(2026, 4, 6, 9, 0, 0, 0, time.UTC),
			EndsAt:    time.Date(2026, 4, 6, 9, 30, 0, 0, time.UTC),
			CreatedAt: now,
		},
		{
			ID:        "slot-2",
			RoomID:    room.ID,
			StartsAt:  time.Date(2026, 4, 6, 9, 30, 0, 0, time.UTC),
			EndsAt:    time.Date(2026, 4, 6, 10, 0, 0, 0, time.UTC),
			CreatedAt: now,
		},
		{
			ID:        "slot-duplicate-start",
			RoomID:    room.ID,
			StartsAt:  time.Date(2026, 4, 6, 9, 0, 0, 0, time.UTC),
			EndsAt:    time.Date(2026, 4, 6, 9, 30, 0, 0, time.UTC),
			CreatedAt: now,
		},
	}

	if err := store.EnsureSlots(ctx, slots); err != nil {
		t.Fatalf("ensure slots: %v", err)
	}

	dailySlots, err := store.ListSlotsByRoomAndDate(ctx, room.ID, time.Date(2026, 4, 6, 0, 0, 0, 0, time.UTC))
	if err != nil {
		t.Fatalf("list slots by date: %v", err)
	}
	if len(dailySlots) != 2 {
		t.Fatalf("expected duplicate slot start to be ignored, got %d slots", len(dailySlots))
	}

	slot, err := store.GetSlotByID(ctx, "slot-1")
	if err != nil {
		t.Fatalf("get slot: %v", err)
	}
	if slot.RoomID != room.ID {
		t.Fatalf("unexpected slot room id: %s", slot.RoomID)
	}

	activeBooking := domain.Booking{
		ID:        "booking-1",
		SlotID:    "slot-1",
		UserID:    "user-1",
		Status:    domain.BookingStatusActive,
		CreatedAt: now,
	}
	if err := store.CreateBooking(ctx, activeBooking); err != nil {
		t.Fatalf("create booking: %v", err)
	}

	if err := store.CreateBooking(ctx, domain.Booking{
		ID:        "booking-conflict",
		SlotID:    "slot-1",
		UserID:    "user-2",
		Status:    domain.BookingStatusActive,
		CreatedAt: now,
	}); err == nil {
		t.Fatalf("expected conflict for double booking")
	}

	bookingsBySlot, err := store.ListActiveBookingsBySlotIDs(ctx, []string{"slot-1", "slot-2"})
	if err != nil {
		t.Fatalf("list active bookings by slot ids: %v", err)
	}
	if len(bookingsBySlot) != 1 {
		t.Fatalf("expected 1 active booking, got %d", len(bookingsBySlot))
	}

	updated, err := store.CancelBooking(ctx, "booking-1", "user-1", now.Add(5*time.Minute))
	if err != nil {
		t.Fatalf("cancel booking: %v", err)
	}
	if !updated {
		t.Fatalf("expected booking to be updated")
	}

	updated, err = store.CancelBooking(ctx, "booking-1", "user-1", now.Add(10*time.Minute))
	if err != nil {
		t.Fatalf("cancel already cancelled booking: %v", err)
	}
	if updated {
		t.Fatalf("expected no update on already cancelled booking")
	}

	if err := store.CreateBooking(ctx, domain.Booking{
		ID:        "booking-future",
		SlotID:    "slot-2",
		UserID:    "user-1",
		Status:    domain.BookingStatusActive,
		CreatedAt: now,
	}); err != nil {
		t.Fatalf("create future booking: %v", err)
	}

	futureBookings, err := store.ListUserFutureBookings(ctx, "user-1", now)
	if err != nil {
		t.Fatalf("list future bookings: %v", err)
	}
	if len(futureBookings) != 1 {
		t.Fatalf("expected 1 active future booking for user, got %d", len(futureBookings))
	}

	page, err := store.ListAllBookings(ctx, domain.Pagination{Page: 1, PageSize: 10})
	if err != nil {
		t.Fatalf("list all bookings: %v", err)
	}
	if page.Total != 2 {
		t.Fatalf("expected total 2 bookings, got %d", page.Total)
	}
}
