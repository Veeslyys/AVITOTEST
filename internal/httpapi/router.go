package httpapi

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/hozyain/avito-room-booking/internal/auth"
	"github.com/hozyain/avito-room-booking/internal/clock"
	"github.com/hozyain/avito-room-booking/internal/domain"
	"github.com/hozyain/avito-room-booking/internal/service"
)

type Server struct {
	authService    *service.AuthService
	roomService    *service.RoomService
	bookingService *service.BookingService
	jwtManager     *auth.JWTManager
	clock          clock.Clock
}

func NewRouter(
	authService *service.AuthService,
	roomService *service.RoomService,
	bookingService *service.BookingService,
	jwtManager *auth.JWTManager,
	clk clock.Clock,
) http.Handler {
	server := &Server{
		authService:    authService,
		roomService:    roomService,
		bookingService: bookingService,
		jwtManager:     jwtManager,
		clock:          clk,
	}

	mux := http.NewServeMux()
	mux.HandleFunc("GET /", server.handleInfo)
	mux.HandleFunc("GET /_info", server.handleInfo)
	mux.HandleFunc("POST /dummyLogin", server.handleDummyLogin)

	mux.HandleFunc("GET /rooms/list", server.authenticated(server.handleListRooms))
	mux.HandleFunc("POST /rooms/create", server.adminOnly(server.handleCreateRoom))

	mux.HandleFunc("POST /rooms/{roomId}/schedule/create", server.adminOnly(server.handleCreateSchedule))

	mux.HandleFunc("GET /rooms/{roomId}/slots/list", server.authenticated(server.handleListAvailableSlots))

	mux.HandleFunc("POST /bookings/create", server.userOnly(server.handleCreateBooking))
	mux.HandleFunc("GET /bookings/list", server.adminOnly(server.handleListAllBookings))
	mux.HandleFunc("GET /bookings/my", server.userOnly(server.handleListMyBookings))
	mux.HandleFunc("POST /bookings/{bookingId}/cancel", server.userOnly(server.handleCancelBooking))

	return loggingMiddleware(mux)
}

type authHandler func(http.ResponseWriter, *http.Request, domain.AuthClaims)

func (s *Server) authenticated(next authHandler) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		token, err := extractBearerToken(r.Header.Get("Authorization"))
		if err != nil {
			writeError(w, domain.NewUnauthorized("missing or invalid authorization header"))
			return
		}

		claims, err := s.jwtManager.Parse(token, s.clock.Now().UTC())
		if err != nil {
			writeError(w, domain.NewUnauthorized("invalid access token"))
			return
		}

		next(w, r, claims)
	}
}

func (s *Server) adminOnly(next authHandler) http.HandlerFunc {
	return s.authenticated(func(w http.ResponseWriter, r *http.Request, claims domain.AuthClaims) {
		if claims.Role != domain.RoleAdmin {
			writeError(w, domain.NewForbidden("admin role is required"))
			return
		}

		next(w, r, claims)
	})
}

func (s *Server) userOnly(next authHandler) http.HandlerFunc {
	return s.authenticated(func(w http.ResponseWriter, r *http.Request, claims domain.AuthClaims) {
		if claims.Role != domain.RoleUser {
			writeError(w, domain.NewForbidden("user role is required"))
			return
		}

		next(w, r, claims)
	})
}

func (s *Server) handleInfo(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
}

func (s *Server) handleDummyLogin(w http.ResponseWriter, r *http.Request) {
	var request dummyLoginRequest
	if err := decodeJSON(r, &request); err != nil {
		writeError(w, domain.NewBadRequest("invalid request body"))
		return
	}

	result, err := s.authService.DummyLogin(r.Context(), request.Role)
	if err != nil {
		writeError(w, err)
		return
	}

	writeJSON(w, http.StatusOK, tokenResponse{Token: result.AccessToken})
}

func (s *Server) handleCreateRoom(w http.ResponseWriter, r *http.Request, claims domain.AuthClaims) {
	var request createRoomRequest
	if err := decodeJSON(r, &request); err != nil {
		writeError(w, domain.NewBadRequest("invalid request body"))
		return
	}

	room, err := s.roomService.CreateRoom(r.Context(), claims, request.Name, request.Description, request.Capacity)
	if err != nil {
		writeError(w, err)
		return
	}

	writeJSON(w, http.StatusCreated, createRoomResponse{Room: toRoomResponse(room)})
}

func (s *Server) handleListRooms(w http.ResponseWriter, r *http.Request, _ domain.AuthClaims) {
	rooms, err := s.roomService.ListRooms(r.Context())
	if err != nil {
		writeError(w, err)
		return
	}

	items := make([]roomResponse, 0, len(rooms))
	for _, room := range rooms {
		items = append(items, toRoomResponse(room))
	}

	writeJSON(w, http.StatusOK, listRoomsResponse{Rooms: items})
}

func (s *Server) handleCreateSchedule(w http.ResponseWriter, r *http.Request, claims domain.AuthClaims) {
	var request createScheduleRequest
	if err := decodeJSON(r, &request); err != nil {
		writeError(w, domain.NewBadRequest("invalid request body"))
		return
	}

	roomID := r.PathValue("roomId")
	if strings.TrimSpace(request.RoomID) != "" && request.RoomID != roomID {
		writeError(w, domain.NewBadRequest("roomId in body must match path parameter"))
		return
	}

	weekdays, err := parseDaysOfWeek(request.DaysOfWeek)
	if err != nil {
		writeError(w, err)
		return
	}

	startMinute, err := parseClockTime(request.StartTime)
	if err != nil {
		writeError(w, err)
		return
	}

	endMinute, err := parseClockTime(request.EndTime)
	if err != nil {
		writeError(w, err)
		return
	}

	schedule, err := s.roomService.CreateSchedule(r.Context(), claims, roomID, weekdays, startMinute, endMinute)
	if err != nil {
		writeError(w, err)
		return
	}

	writeJSON(w, http.StatusCreated, createScheduleResponse{Schedule: toScheduleResponse(schedule)})
}

func (s *Server) handleListAvailableSlots(w http.ResponseWriter, r *http.Request, _ domain.AuthClaims) {
	dateValue := strings.TrimSpace(r.URL.Query().Get("date"))
	if dateValue == "" {
		writeError(w, domain.NewBadRequest("date query parameter is required"))
		return
	}

	date, err := time.Parse("2006-01-02", dateValue)
	if err != nil {
		writeError(w, domain.NewBadRequest("date must use YYYY-MM-DD format"))
		return
	}

	slots, err := s.roomService.ListAvailableSlots(r.Context(), r.PathValue("roomId"), date.UTC())
	if err != nil {
		writeError(w, err)
		return
	}

	items := make([]slotResponse, 0, len(slots))
	for _, slot := range slots {
		items = append(items, toSlotResponse(slot))
	}

	writeJSON(w, http.StatusOK, listSlotsResponse{Slots: items})
}

func (s *Server) handleCreateBooking(w http.ResponseWriter, r *http.Request, claims domain.AuthClaims) {
	var request createBookingRequest
	if err := decodeJSON(r, &request); err != nil {
		writeError(w, domain.NewBadRequest("invalid request body"))
		return
	}

	if strings.TrimSpace(request.SlotID) == "" {
		writeError(w, domain.NewBadRequest("slotId is required"))
		return
	}

	booking, err := s.bookingService.CreateBooking(r.Context(), claims, request.SlotID, request.CreateConferenceLink)
	if err != nil {
		writeError(w, err)
		return
	}

	writeJSON(w, http.StatusCreated, createBookingResponse{Booking: toBookingResponse(booking)})
}

func (s *Server) handleCancelBooking(w http.ResponseWriter, r *http.Request, claims domain.AuthClaims) {
	booking, err := s.bookingService.CancelBooking(r.Context(), claims, r.PathValue("bookingId"))
	if err != nil {
		writeError(w, err)
		return
	}

	writeJSON(w, http.StatusOK, createBookingResponse{Booking: toBookingResponse(booking)})
}

func (s *Server) handleListMyBookings(w http.ResponseWriter, r *http.Request, claims domain.AuthClaims) {
	bookings, err := s.bookingService.ListMyBookings(r.Context(), claims)
	if err != nil {
		writeError(w, err)
		return
	}

	items := make([]bookingResponse, 0, len(bookings))
	for _, booking := range bookings {
		items = append(items, toBookingResponse(booking))
	}

	writeJSON(w, http.StatusOK, listBookingsResponse{Bookings: items})
}

func (s *Server) handleListAllBookings(w http.ResponseWriter, r *http.Request, claims domain.AuthClaims) {
	page, err := parseIntQuery(r, "page", 1)
	if err != nil {
		writeError(w, domain.NewBadRequest("page must be a positive integer"))
		return
	}

	pageSize, err := parseIntQuery(r, "pageSize", 20)
	if err != nil {
		writeError(w, domain.NewBadRequest("pageSize must be a positive integer"))
		return
	}

	result, err := s.bookingService.ListAllBookings(r.Context(), claims, domain.Pagination{
		Page:     page,
		PageSize: pageSize,
	})
	if err != nil {
		writeError(w, err)
		return
	}

	items := make([]bookingResponse, 0, len(result.Items))
	for _, booking := range result.Items {
		items = append(items, toBookingResponse(booking))
	}

	writeJSON(w, http.StatusOK, paginatedBookingsResponse{
		Bookings: items,
		Pagination: paginationResponse{
			Page:     result.Page,
			PageSize: result.PageSize,
			Total:    result.Total,
		},
	})
}

type dummyLoginRequest struct {
	Role string `json:"role"`
}

type createRoomRequest struct {
	Name        string  `json:"name"`
	Description *string `json:"description"`
	Capacity    *int    `json:"capacity"`
}

type createScheduleRequest struct {
	ID         string `json:"id"`
	RoomID     string `json:"roomId"`
	DaysOfWeek []int  `json:"daysOfWeek"`
	StartTime  string `json:"startTime"`
	EndTime    string `json:"endTime"`
}

type createBookingRequest struct {
	SlotID               string `json:"slotId"`
	CreateConferenceLink bool   `json:"createConferenceLink"`
}

type tokenResponse struct {
	Token string `json:"token"`
}

type createRoomResponse struct {
	Room roomResponse `json:"room"`
}

type createScheduleResponse struct {
	Schedule scheduleResponse `json:"schedule"`
}

type createBookingResponse struct {
	Booking bookingResponse `json:"booking"`
}

type listRoomsResponse struct {
	Rooms []roomResponse `json:"rooms"`
}

type listSlotsResponse struct {
	Slots []slotResponse `json:"slots"`
}

type listBookingsResponse struct {
	Bookings []bookingResponse `json:"bookings"`
}

type paginatedBookingsResponse struct {
	Bookings   []bookingResponse  `json:"bookings"`
	Pagination paginationResponse `json:"pagination"`
}

type paginationResponse struct {
	Page     int `json:"page"`
	PageSize int `json:"pageSize"`
	Total    int `json:"total"`
}

type roomResponse struct {
	ID          string  `json:"id"`
	Name        string  `json:"name"`
	Description *string `json:"description"`
	Capacity    *int    `json:"capacity"`
	CreatedAt   string  `json:"createdAt,omitempty"`
}

type scheduleResponse struct {
	RoomID     string `json:"roomId"`
	DaysOfWeek []int  `json:"daysOfWeek"`
	StartTime  string `json:"startTime"`
	EndTime    string `json:"endTime"`
}

type slotResponse struct {
	ID     string `json:"id"`
	RoomID string `json:"roomId"`
	Start  string `json:"start"`
	End    string `json:"end"`
}

type bookingResponse struct {
	ID             string  `json:"id"`
	SlotID         string  `json:"slotId"`
	UserID         string  `json:"userId"`
	Status         string  `json:"status"`
	ConferenceLink *string `json:"conferenceLink"`
	CreatedAt      string  `json:"createdAt,omitempty"`
}

type errorResponse struct {
	Error errorBody `json:"error"`
}

type errorBody struct {
	Code    string `json:"code"`
	Message string `json:"message"`
}

func toRoomResponse(room domain.Room) roomResponse {
	return roomResponse{
		ID:          room.ID,
		Name:        room.Name,
		Description: cloneStringPointer(room.Description),
		Capacity:    cloneIntPointer(room.Capacity),
		CreatedAt:   room.CreatedAt.UTC().Format(time.RFC3339),
	}
}

func toScheduleResponse(schedule domain.Schedule) scheduleResponse {
	return scheduleResponse{
		RoomID:     schedule.RoomID,
		DaysOfWeek: formatDaysOfWeek(schedule.Weekdays),
		StartTime:  formatClockTime(schedule.StartMinute),
		EndTime:    formatClockTime(schedule.EndMinute),
	}
}

func toSlotResponse(slot domain.Slot) slotResponse {
	return slotResponse{
		ID:     slot.ID,
		RoomID: slot.RoomID,
		Start:  slot.StartsAt.UTC().Format(time.RFC3339),
		End:    slot.EndsAt.UTC().Format(time.RFC3339),
	}
}

func toBookingResponse(view domain.BookingView) bookingResponse {
	return bookingResponse{
		ID:             view.Booking.ID,
		SlotID:         view.Booking.SlotID,
		UserID:         view.Booking.UserID,
		Status:         string(view.Booking.Status),
		ConferenceLink: cloneStringPointer(view.Booking.ConferenceLink),
		CreatedAt:      view.Booking.CreatedAt.UTC().Format(time.RFC3339),
	}
}

func decodeJSON(r *http.Request, target any) error {
	decoder := json.NewDecoder(r.Body)
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(target); err != nil {
		return err
	}

	var extra any
	if err := decoder.Decode(&extra); err != io.EOF {
		if err == nil {
			return errors.New("unexpected trailing data")
		}
		return err
	}

	return nil
}

func writeJSON(w http.ResponseWriter, status int, payload any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(payload)
}

func writeError(w http.ResponseWriter, err error) {
	status := domain.HTTPStatus(err)
	code := domain.ErrorCode(err)
	message := "internal server error"

	var appErr *domain.AppError
	if errors.As(err, &appErr) {
		message = appErr.Message
	}

	writeJSON(w, status, errorResponse{
		Error: errorBody{
			Code:    code,
			Message: message,
		},
	})
}

func parseIntQuery(r *http.Request, name string, fallback int) (int, error) {
	value := strings.TrimSpace(r.URL.Query().Get(name))
	if value == "" {
		return fallback, nil
	}

	parsed, err := strconv.Atoi(value)
	if err != nil || parsed <= 0 {
		if err == nil {
			err = errors.New("must be positive")
		}
		return 0, err
	}

	return parsed, nil
}

func extractBearerToken(headerValue string) (string, error) {
	parts := strings.SplitN(headerValue, " ", 2)
	if len(parts) != 2 || !strings.EqualFold(parts[0], "Bearer") {
		return "", errors.New("invalid authorization header")
	}

	token := strings.TrimSpace(parts[1])
	if token == "" {
		return "", errors.New("empty bearer token")
	}

	return token, nil
}

func parseClockTime(value string) (int, error) {
	value = strings.TrimSpace(value)
	if value == "" {
		return 0, domain.NewBadRequest("time value is required")
	}

	parts := strings.Split(value, ":")
	if len(parts) != 2 {
		return 0, domain.NewBadRequest("time must use HH:MM format")
	}

	hour, err := strconv.Atoi(parts[0])
	if err != nil {
		return 0, domain.NewBadRequest("time must use HH:MM format")
	}

	if len(parts[1]) != 2 {
		return 0, domain.NewBadRequest("time must use HH:MM format")
	}

	minute, err := strconv.Atoi(parts[1])
	if err != nil {
		return 0, domain.NewBadRequest("time must use HH:MM format")
	}

	if hour < 0 || hour > 23 || minute < 0 || minute > 59 {
		return 0, domain.NewBadRequest("time must use HH:MM format")
	}

	return hour*60 + minute, nil
}

func formatClockTime(totalMinutes int) string {
	hour := totalMinutes / 60
	minute := totalMinutes % 60
	return fmt.Sprintf("%02d:%02d", hour, minute)
}

func parseDaysOfWeek(values []int) ([]time.Weekday, error) {
	if len(values) == 0 {
		return nil, domain.NewBadRequest("daysOfWeek are required")
	}

	parsed := make([]time.Weekday, 0, len(values))
	for _, value := range values {
		switch value {
		case 1:
			parsed = append(parsed, time.Monday)
		case 2:
			parsed = append(parsed, time.Tuesday)
		case 3:
			parsed = append(parsed, time.Wednesday)
		case 4:
			parsed = append(parsed, time.Thursday)
		case 5:
			parsed = append(parsed, time.Friday)
		case 6:
			parsed = append(parsed, time.Saturday)
		case 7:
			parsed = append(parsed, time.Sunday)
		default:
			return nil, domain.NewBadRequest("daysOfWeek values must be in range 1..7")
		}
	}

	return parsed, nil
}

func formatDaysOfWeek(values []time.Weekday) []int {
	result := make([]int, 0, len(values))
	for _, value := range values {
		switch value {
		case time.Monday:
			result = append(result, 1)
		case time.Tuesday:
			result = append(result, 2)
		case time.Wednesday:
			result = append(result, 3)
		case time.Thursday:
			result = append(result, 4)
		case time.Friday:
			result = append(result, 5)
		case time.Saturday:
			result = append(result, 6)
		case time.Sunday:
			result = append(result, 7)
		}
	}

	return result
}

func cloneStringPointer(value *string) *string {
	if value == nil {
		return nil
	}

	copied := *value
	return &copied
}

func cloneIntPointer(value *int) *int {
	if value == nil {
		return nil
	}

	copied := *value
	return &copied
}
