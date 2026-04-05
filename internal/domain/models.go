package domain

import (
	"context"
	"time"
)

type Role string

const (
	RoleAdmin Role = "admin"
	RoleUser  Role = "user"
)

type BookingStatus string

const (
	BookingStatusActive    BookingStatus = "active"
	BookingStatusCancelled BookingStatus = "cancelled"
)

type User struct {
	ID           string
	Email        string
	Role         Role
	RegisteredAt time.Time
}

type Room struct {
	ID          string
	Name        string
	Description *string
	Capacity    *int
	CreatedAt   time.Time
}

type Schedule struct {
	RoomID      string
	Weekdays    []time.Weekday
	StartMinute int
	EndMinute   int
	CreatedAt   time.Time
}

type Slot struct {
	ID        string
	RoomID    string
	StartsAt  time.Time
	EndsAt    time.Time
	CreatedAt time.Time
}

type Booking struct {
	ID             string
	SlotID         string
	UserID         string
	Status         BookingStatus
	ConferenceLink *string
	CreatedAt      time.Time
	CancelledAt    *time.Time
}

type BookingView struct {
	Booking Booking
	Slot    Slot
	Room    Room
}

type Pagination struct {
	Page     int
	PageSize int
}

type BookingPage struct {
	Items    []BookingView
	Page     int
	PageSize int
	Total    int
}

type AuthClaims struct {
	UserID string
	Role   Role
}

type UserStore interface {
	UpsertUser(ctx context.Context, user User) error
	GetUserByID(ctx context.Context, id string) (User, error)
}

type RoomStore interface {
	CreateRoom(ctx context.Context, room Room) error
	ListRooms(ctx context.Context) ([]Room, error)
	GetRoomByID(ctx context.Context, id string) (Room, error)
}

type ScheduleStore interface {
	CreateSchedule(ctx context.Context, schedule Schedule) error
	GetScheduleByRoomID(ctx context.Context, roomID string) (Schedule, error)
}

type SlotStore interface {
	EnsureSlots(ctx context.Context, slots []Slot) error
	ListSlotsByRoomAndDate(ctx context.Context, roomID string, date time.Time) ([]Slot, error)
	GetSlotByID(ctx context.Context, id string) (Slot, error)
}

type BookingStore interface {
	CreateBooking(ctx context.Context, booking Booking) error
	UpdateBookingConferenceLink(ctx context.Context, bookingID string, conferenceLink *string) error
	GetBookingByID(ctx context.Context, id string) (Booking, error)
	CancelBooking(ctx context.Context, bookingID string, userID string, cancelledAt time.Time) (bool, error)
	ListActiveBookingsBySlotIDs(ctx context.Context, slotIDs []string) (map[string]Booking, error)
	ListUserFutureBookings(ctx context.Context, userID string, now time.Time) ([]BookingView, error)
	ListAllBookings(ctx context.Context, pagination Pagination) (BookingPage, error)
}

type Repository interface {
	UserStore
	RoomStore
	ScheduleStore
	SlotStore
	BookingStore
}

type ConferenceService interface {
	CreateLink(ctx context.Context, roomID string, slotID string, userID string) (string, error)
}
