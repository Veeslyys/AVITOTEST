package service

import (
	"context"
	"errors"

	"github.com/hozyain/avito-room-booking/internal/clock"
	"github.com/hozyain/avito-room-booking/internal/domain"
	"github.com/hozyain/avito-room-booking/internal/uuidutil"
)

type BookingService struct {
	repo              domain.Repository
	clock             clock.Clock
	conferenceService domain.ConferenceService
}

func NewBookingService(repo domain.Repository, clk clock.Clock, conferenceService domain.ConferenceService) *BookingService {
	return &BookingService{
		repo:              repo,
		clock:             clk,
		conferenceService: conferenceService,
	}
}

func (s *BookingService) CreateBooking(
	ctx context.Context,
	actor domain.AuthClaims,
	slotID string,
	createConferenceLink bool,
) (domain.BookingView, error) {
	if actor.Role != domain.RoleUser {
		return domain.BookingView{}, domain.NewForbidden("only users can create bookings")
	}

	slot, err := s.repo.GetSlotByID(ctx, slotID)
	if err != nil {
		if domain.IsNotFound(err) {
			return domain.BookingView{}, domain.NewSlotNotFound("slot not found")
		}
		return domain.BookingView{}, domain.WrapInternal("get slot", err)
	}

	now := s.clock.Now().UTC()
	if slot.StartsAt.Before(now) {
		return domain.BookingView{}, domain.NewBadRequest("cannot create booking for a slot in the past")
	}

	bookingID, err := uuidutil.NewString()
	if err != nil {
		return domain.BookingView{}, domain.WrapInternal("generate booking id", err)
	}

	booking := domain.Booking{
		ID:        bookingID,
		SlotID:    slot.ID,
		UserID:    actor.UserID,
		Status:    domain.BookingStatusActive,
		CreatedAt: now,
	}

	if err := s.repo.CreateBooking(ctx, booking); err != nil {
		var appErr *domain.AppError
		if errors.As(err, &appErr) {
			return domain.BookingView{}, err
		}
		return domain.BookingView{}, domain.WrapInternal("create booking", err)
	}

	if createConferenceLink {
		booking = s.attachConferenceLink(ctx, booking, slot.RoomID)
	}

	return s.getBookingView(ctx, booking)
}

func (s *BookingService) CancelBooking(ctx context.Context, actor domain.AuthClaims, bookingID string) (domain.BookingView, error) {
	if actor.Role != domain.RoleUser {
		return domain.BookingView{}, domain.NewForbidden("only users can cancel bookings")
	}

	booking, err := s.repo.GetBookingByID(ctx, bookingID)
	if err != nil {
		if domain.IsNotFound(err) {
			return domain.BookingView{}, domain.NewBookingNotFound("booking not found")
		}
		return domain.BookingView{}, domain.WrapInternal("get booking", err)
	}

	if booking.UserID != actor.UserID {
		return domain.BookingView{}, domain.NewForbidden("cannot cancel another user's booking")
	}

	if booking.Status == domain.BookingStatusCancelled {
		return s.getBookingView(ctx, booking)
	}

	cancelledAt := s.clock.Now().UTC()
	updated, err := s.repo.CancelBooking(ctx, bookingID, actor.UserID, cancelledAt)
	if err != nil {
		return domain.BookingView{}, domain.WrapInternal("cancel booking", err)
	}

	if updated {
		booking.Status = domain.BookingStatusCancelled
		booking.CancelledAt = &cancelledAt
	}

	refreshedBooking, err := s.repo.GetBookingByID(ctx, bookingID)
	if err != nil {
		return domain.BookingView{}, domain.WrapInternal("reload booking", err)
	}

	return s.getBookingView(ctx, refreshedBooking)
}

func (s *BookingService) ListMyBookings(ctx context.Context, actor domain.AuthClaims) ([]domain.BookingView, error) {
	if actor.Role != domain.RoleUser {
		return nil, domain.NewForbidden("only users can view their bookings")
	}

	bookings, err := s.repo.ListUserFutureBookings(ctx, actor.UserID, s.clock.Now().UTC())
	if err != nil {
		return nil, domain.WrapInternal("list user bookings", err)
	}

	return bookings, nil
}

func (s *BookingService) ListAllBookings(ctx context.Context, actor domain.AuthClaims, pagination domain.Pagination) (domain.BookingPage, error) {
	if actor.Role != domain.RoleAdmin {
		return domain.BookingPage{}, domain.NewForbidden("only admins can list all bookings")
	}

	if pagination.Page <= 0 {
		pagination.Page = 1
	}

	if pagination.PageSize <= 0 {
		pagination.PageSize = 20
	}

	if pagination.PageSize > 100 {
		return domain.BookingPage{}, domain.NewBadRequest("page size must be less than or equal to 100")
	}

	page, err := s.repo.ListAllBookings(ctx, pagination)
	if err != nil {
		return domain.BookingPage{}, domain.WrapInternal("list bookings", err)
	}

	return page, nil
}

func (s *BookingService) getBookingView(ctx context.Context, booking domain.Booking) (domain.BookingView, error) {
	slot, err := s.repo.GetSlotByID(ctx, booking.SlotID)
	if err != nil {
		return domain.BookingView{}, domain.WrapInternal("load slot", err)
	}

	room, err := s.repo.GetRoomByID(ctx, slot.RoomID)
	if err != nil {
		return domain.BookingView{}, domain.WrapInternal("load room", err)
	}

	return domain.BookingView{
		Booking: booking,
		Slot:    slot,
		Room:    room,
	}, nil
}

func (s *BookingService) attachConferenceLink(ctx context.Context, booking domain.Booking, roomID string) domain.Booking {
	if s.conferenceService == nil {
		return booking
	}

	link, err := s.conferenceService.CreateLink(ctx, roomID, booking.SlotID, booking.UserID)
	if err != nil {
		return booking
	}

	linkCopy := link
	if err := s.repo.UpdateBookingConferenceLink(ctx, booking.ID, &linkCopy); err != nil {
		return booking
	}

	booking.ConferenceLink = &linkCopy
	return booking
}
