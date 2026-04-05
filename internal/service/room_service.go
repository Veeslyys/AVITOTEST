package service

import (
	"context"
	"slices"
	"sort"
	"strings"
	"time"

	"github.com/hozyain/avito-room-booking/internal/clock"
	"github.com/hozyain/avito-room-booking/internal/domain"
	"github.com/hozyain/avito-room-booking/internal/uuidutil"
)

const (
	slotDurationMinutes = 30
	prewarmDays         = 14
)

type RoomService struct {
	repo  domain.Repository
	clock clock.Clock
}

func NewRoomService(repo domain.Repository, clk clock.Clock) *RoomService {
	return &RoomService{
		repo:  repo,
		clock: clk,
	}
}

func (s *RoomService) CreateRoom(ctx context.Context, actor domain.AuthClaims, name string, description *string, capacity *int) (domain.Room, error) {
	if actor.Role != domain.RoleAdmin {
		return domain.Room{}, domain.NewForbidden("only admins can create rooms")
	}

	name = strings.TrimSpace(name)
	if name == "" {
		return domain.Room{}, domain.NewBadRequest("room name is required")
	}

	if capacity != nil && *capacity < 0 {
		return domain.Room{}, domain.NewBadRequest("capacity must be greater than or equal to zero")
	}

	roomID, err := uuidutil.NewString()
	if err != nil {
		return domain.Room{}, domain.WrapInternal("generate room id", err)
	}

	room := domain.Room{
		ID:          roomID,
		Name:        name,
		Description: cloneTrimmedStringPointer(description),
		Capacity:    cloneIntPointer(capacity),
		CreatedAt:   s.clock.Now().UTC(),
	}

	if err := s.repo.CreateRoom(ctx, room); err != nil {
		return domain.Room{}, domain.WrapInternal("create room", err)
	}

	return room, nil
}

func cloneTrimmedStringPointer(value *string) *string {
	if value == nil {
		return nil
	}

	trimmed := strings.TrimSpace(*value)
	return &trimmed
}

func cloneIntPointer(value *int) *int {
	if value == nil {
		return nil
	}

	copied := *value
	return &copied
}

func (s *RoomService) ListRooms(ctx context.Context) ([]domain.Room, error) {
	rooms, err := s.repo.ListRooms(ctx)
	if err != nil {
		return nil, domain.WrapInternal("list rooms", err)
	}

	return rooms, nil
}

func (s *RoomService) CreateSchedule(
	ctx context.Context,
	actor domain.AuthClaims,
	roomID string,
	weekdays []time.Weekday,
	startMinute int,
	endMinute int,
) (domain.Schedule, error) {
	if actor.Role != domain.RoleAdmin {
		return domain.Schedule{}, domain.NewForbidden("only admins can create schedules")
	}

	if _, err := s.repo.GetRoomByID(ctx, roomID); err != nil {
		if domain.IsNotFound(err) {
			return domain.Schedule{}, domain.NewRoomNotFound("room not found")
		}
		return domain.Schedule{}, domain.WrapInternal("get room", err)
	}

	if _, err := s.repo.GetScheduleByRoomID(ctx, roomID); err == nil {
		return domain.Schedule{}, domain.NewScheduleExists("schedule for this room already exists and cannot be changed")
	} else if !domain.IsNotFound(err) {
		return domain.Schedule{}, domain.WrapInternal("get schedule", err)
	}

	normalizedWeekdays, err := normalizeWeekdays(weekdays)
	if err != nil {
		return domain.Schedule{}, err
	}

	if startMinute < 0 || startMinute >= 24*60 || endMinute <= 0 || endMinute > 24*60 || startMinute >= endMinute {
		return domain.Schedule{}, domain.NewBadRequest("schedule time range is invalid")
	}

	if startMinute%slotDurationMinutes != 0 || endMinute%slotDurationMinutes != 0 {
		return domain.Schedule{}, domain.NewBadRequest("schedule start and end time must align with 30-minute slots")
	}

	if (endMinute-startMinute)%slotDurationMinutes != 0 {
		return domain.Schedule{}, domain.NewBadRequest("schedule duration must be divisible by 30 minutes")
	}

	schedule := domain.Schedule{
		RoomID:      roomID,
		Weekdays:    normalizedWeekdays,
		StartMinute: startMinute,
		EndMinute:   endMinute,
		CreatedAt:   s.clock.Now().UTC(),
	}

	if err := s.repo.CreateSchedule(ctx, schedule); err != nil {
		return domain.Schedule{}, domain.WrapInternal("create schedule", err)
	}

	prewarmStart := startOfDayUTC(s.clock.Now())
	slots, err := s.collectSlots(schedule, prewarmStart, prewarmDays)
	if err != nil {
		return domain.Schedule{}, err
	}

	if err := s.repo.EnsureSlots(ctx, slots); err != nil {
		return domain.Schedule{}, domain.WrapInternal("prewarm slots", err)
	}

	return schedule, nil
}

func (s *RoomService) ListAvailableSlots(ctx context.Context, roomID string, date time.Time) ([]domain.Slot, error) {
	date = startOfDayUTC(date)

	if _, err := s.repo.GetRoomByID(ctx, roomID); err != nil {
		if domain.IsNotFound(err) {
			return nil, domain.NewRoomNotFound("room not found")
		}
		return nil, domain.WrapInternal("get room", err)
	}

	schedule, err := s.repo.GetScheduleByRoomID(ctx, roomID)
	if err != nil {
		if domain.IsNotFound(err) {
			return []domain.Slot{}, nil
		}
		return nil, domain.WrapInternal("get schedule", err)
	}

	now := s.clock.Now().UTC()
	if !date.Before(startOfDayUTC(now)) {
		slotsToEnsure, err := s.buildSlotsForDate(schedule, date)
		if err != nil {
			return nil, err
		}

		if err := s.repo.EnsureSlots(ctx, slotsToEnsure); err != nil {
			return nil, domain.WrapInternal("ensure slots", err)
		}
	}

	slots, err := s.repo.ListSlotsByRoomAndDate(ctx, roomID, date)
	if err != nil {
		return nil, domain.WrapInternal("list slots", err)
	}

	if len(slots) == 0 {
		return []domain.Slot{}, nil
	}

	slotIDs := make([]string, 0, len(slots))
	for _, slot := range slots {
		slotIDs = append(slotIDs, slot.ID)
	}

	activeBookings, err := s.repo.ListActiveBookingsBySlotIDs(ctx, slotIDs)
	if err != nil {
		return nil, domain.WrapInternal("list active bookings", err)
	}

	availableSlots := make([]domain.Slot, 0, len(slots))
	for _, slot := range slots {
		if slot.StartsAt.Before(now) {
			continue
		}

		if _, exists := activeBookings[slot.ID]; exists {
			continue
		}

		availableSlots = append(availableSlots, slot)
	}

	return availableSlots, nil
}

func (s *RoomService) collectSlots(schedule domain.Schedule, startDate time.Time, days int) ([]domain.Slot, error) {
	slots := make([]domain.Slot, 0)
	for i := 0; i < days; i++ {
		date := startDate.AddDate(0, 0, i)
		dailySlots, err := s.buildSlotsForDate(schedule, date)
		if err != nil {
			return nil, err
		}

		slots = append(slots, dailySlots...)
	}

	return slots, nil
}

func (s *RoomService) buildSlotsForDate(schedule domain.Schedule, date time.Time) ([]domain.Slot, error) {
	if !slices.Contains(schedule.Weekdays, date.UTC().Weekday()) {
		return []domain.Slot{}, nil
	}

	slotCount := (schedule.EndMinute - schedule.StartMinute) / slotDurationMinutes
	slots := make([]domain.Slot, 0, slotCount)
	for minute := schedule.StartMinute; minute < schedule.EndMinute; minute += slotDurationMinutes {
		slotID, err := uuidutil.NewString()
		if err != nil {
			return nil, domain.WrapInternal("generate slot id", err)
		}

		startsAt := date.Add(time.Duration(minute) * time.Minute).UTC()
		endsAt := startsAt.Add(slotDurationMinutes * time.Minute)

		slots = append(slots, domain.Slot{
			ID:        slotID,
			RoomID:    schedule.RoomID,
			StartsAt:  startsAt,
			EndsAt:    endsAt,
			CreatedAt: s.clock.Now().UTC(),
		})
	}

	return slots, nil
}

func normalizeWeekdays(weekdays []time.Weekday) ([]time.Weekday, error) {
	if len(weekdays) == 0 {
		return nil, domain.NewBadRequest("at least one weekday is required")
	}

	unique := make(map[time.Weekday]struct{}, len(weekdays))
	normalized := make([]time.Weekday, 0, len(weekdays))
	for _, weekday := range weekdays {
		if weekday < time.Sunday || weekday > time.Saturday {
			return nil, domain.NewBadRequest("weekday value is invalid")
		}

		if _, exists := unique[weekday]; exists {
			continue
		}

		unique[weekday] = struct{}{}
		normalized = append(normalized, weekday)
	}

	sort.Slice(normalized, func(i int, j int) bool {
		return normalized[i] < normalized[j]
	})

	return normalized, nil
}

func startOfDayUTC(value time.Time) time.Time {
	value = value.UTC()
	return time.Date(value.Year(), value.Month(), value.Day(), 0, 0, 0, 0, time.UTC)
}
