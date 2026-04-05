package httpapi

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/hozyain/avito-room-booking/internal/auth"
	"github.com/hozyain/avito-room-booking/internal/clock"
	"github.com/hozyain/avito-room-booking/internal/service"
	"github.com/hozyain/avito-room-booking/internal/store/memory"
)

func TestE2ECreateRoomScheduleAndBooking(t *testing.T) {
	t.Parallel()

	handler := newTestHandler(time.Date(2026, 4, 6, 8, 0, 0, 0, time.UTC))

	adminToken := login(t, handler, "admin")
	userToken := login(t, handler, "user")

	roomResponse := doJSON[tCreateRoomResponse](t, handler, http.MethodPost, "/rooms/create", adminToken, map[string]any{
		"name":        "Board room",
		"description": "For interviews and syncs",
		"capacity":    10,
	}, http.StatusCreated)

	doJSON[tCreateScheduleResponse](t, handler, http.MethodPost, "/rooms/"+roomResponse.Room.ID+"/schedule/create", adminToken, map[string]any{
		"roomId":     roomResponse.Room.ID,
		"daysOfWeek": []int{1},
		"startTime":  "9:00",
		"endTime":    "11:00",
	}, http.StatusCreated)

	slots := doJSON[tSlotListResponse](t, handler, http.MethodGet, "/rooms/"+roomResponse.Room.ID+"/slots/list?date=2026-04-06", userToken, nil, http.StatusOK)
	if len(slots.Slots) == 0 {
		t.Fatalf("expected available slots, got none")
	}

	booking := doJSON[tCreateBookingResponse](t, handler, http.MethodPost, "/bookings/create", userToken, map[string]any{
		"slotId":               slots.Slots[0].ID,
		"createConferenceLink": true,
	}, http.StatusCreated)

	if booking.Booking.Status != "active" {
		t.Fatalf("expected active booking, got %s", booking.Booking.Status)
	}

	if booking.Booking.UserID != service.DummyUserID {
		t.Fatalf("expected booking user %s, got %s", service.DummyUserID, booking.Booking.UserID)
	}

	if booking.Booking.ConferenceLink == nil || *booking.Booking.ConferenceLink == "" {
		t.Fatalf("expected conference link to be filled")
	}
}

func TestE2ECancelBookingIsIdempotent(t *testing.T) {
	t.Parallel()

	handler := newTestHandler(time.Date(2026, 4, 6, 8, 0, 0, 0, time.UTC))

	adminToken := login(t, handler, "admin")
	userToken := login(t, handler, "user")

	roomResponse := doJSON[tCreateRoomResponse](t, handler, http.MethodPost, "/rooms/create", adminToken, map[string]any{
		"name":     "Product room",
		"capacity": 6,
	}, http.StatusCreated)

	doJSON[tCreateScheduleResponse](t, handler, http.MethodPost, "/rooms/"+roomResponse.Room.ID+"/schedule/create", adminToken, map[string]any{
		"roomId":     roomResponse.Room.ID,
		"daysOfWeek": []int{1},
		"startTime":  "09:00",
		"endTime":    "10:00",
	}, http.StatusCreated)

	slots := doJSON[tSlotListResponse](t, handler, http.MethodGet, "/rooms/"+roomResponse.Room.ID+"/slots/list?date=2026-04-06", userToken, nil, http.StatusOK)
	booking := doJSON[tCreateBookingResponse](t, handler, http.MethodPost, "/bookings/create", userToken, map[string]any{
		"slotId": slots.Slots[0].ID,
	}, http.StatusCreated)

	cancelled := doJSON[tCreateBookingResponse](t, handler, http.MethodPost, "/bookings/"+booking.Booking.ID+"/cancel", userToken, nil, http.StatusOK)
	if cancelled.Booking.Status != "cancelled" {
		t.Fatalf("expected cancelled status, got %s", cancelled.Booking.Status)
	}

	cancelledAgain := doJSON[tCreateBookingResponse](t, handler, http.MethodPost, "/bookings/"+booking.Booking.ID+"/cancel", userToken, nil, http.StatusOK)
	if cancelledAgain.Booking.Status != "cancelled" {
		t.Fatalf("expected cancelled status on second call, got %s", cancelledAgain.Booking.Status)
	}
}

func TestDummyLoginInvalidRoleReturnsSpecErrorCode(t *testing.T) {
	t.Parallel()

	handler := newTestHandler(time.Date(2026, 4, 6, 8, 0, 0, 0, time.UTC))

	response := doJSON[tErrorResponse](t, handler, http.MethodPost, "/dummyLogin", "", map[string]any{
		"role": "manager",
	}, http.StatusBadRequest)

	if response.Error.Code != "INVALID_REQUEST" {
		t.Fatalf("expected INVALID_REQUEST, got %s", response.Error.Code)
	}
}

func TestRootAndInfoEndpointsReturn200(t *testing.T) {
	t.Parallel()

	handler := newTestHandler(time.Date(2026, 4, 6, 8, 0, 0, 0, time.UTC))

	doJSON[map[string]string](t, handler, http.MethodGet, "/", "", nil, http.StatusOK)
	doJSON[map[string]string](t, handler, http.MethodGet, "/_info", "", nil, http.StatusOK)
}

func TestCreateRoomReturnsNullableFieldsAsNull(t *testing.T) {
	t.Parallel()

	handler := newTestHandler(time.Date(2026, 4, 6, 8, 0, 0, 0, time.UTC))
	adminToken := login(t, handler, "admin")

	response := doJSON[tCreateRoomResponse](t, handler, http.MethodPost, "/rooms/create", adminToken, map[string]any{
		"name": "Nullable room",
	}, http.StatusCreated)

	if response.Room.Description != nil {
		t.Fatalf("expected description to be null")
	}

	if response.Room.Capacity != nil {
		t.Fatalf("expected capacity to be null")
	}
}

func newTestHandler(now time.Time) http.Handler {
	store := memory.NewStore()
	clk := clock.FixedClock{Value: now}
	jwtManager := auth.NewJWTManager("test-secret", 24*time.Hour)
	return NewRouter(
		service.NewAuthService(store, clk, jwtManager),
		service.NewRoomService(store, clk),
		service.NewBookingService(store, clk, service.MockConferenceService{BaseURL: "https://conference.local"}),
		jwtManager,
		clk,
	)
}

func login(t *testing.T, handler http.Handler, role string) string {
	t.Helper()

	response := doJSON[tTokenResponse](t, handler, http.MethodPost, "/dummyLogin", "", map[string]any{
		"role": role,
	}, http.StatusOK)

	if response.Token == "" {
		t.Fatalf("expected token, got empty string")
	}

	return response.Token
}

func doJSON[T any](t *testing.T, handler http.Handler, method string, path string, token string, body any, expectedStatus int) T {
	t.Helper()

	var bodyReader io.Reader
	if body != nil {
		payloadBytes, err := json.Marshal(body)
		if err != nil {
			t.Fatalf("marshal request: %v", err)
		}
		bodyReader = bytes.NewReader(payloadBytes)
	}

	request := httptest.NewRequest(method, path, bodyReader)
	if body == nil {
		request.Body = io.NopCloser(bytes.NewReader(nil))
	}
	request.RequestURI = path
	if token != "" {
		request.Header.Set("Authorization", "Bearer "+token)
	}
	if body != nil {
		request.Header.Set("Content-Type", "application/json")
	}

	recorder := httptest.NewRecorder()
	handler.ServeHTTP(recorder, request)
	response := recorder.Result()
	defer response.Body.Close()

	if response.StatusCode != expectedStatus {
		var raw map[string]any
		_ = json.NewDecoder(response.Body).Decode(&raw)
		t.Fatalf("expected status %d, got %d, body=%v", expectedStatus, response.StatusCode, raw)
	}

	var decoded T
	if err := json.NewDecoder(response.Body).Decode(&decoded); err != nil {
		t.Fatalf("decode response: %v", err)
	}

	return decoded
}

type tTokenResponse struct {
	Token string `json:"token"`
}

type tCreateRoomResponse struct {
	Room tRoom `json:"room"`
}

type tCreateScheduleResponse struct {
	Schedule tSchedule `json:"schedule"`
}

type tCreateBookingResponse struct {
	Booking tBooking `json:"booking"`
}

type tRoom struct {
	ID          string  `json:"id"`
	Description *string `json:"description"`
	Capacity    *int    `json:"capacity"`
}

type tSchedule struct {
	RoomID string `json:"roomId"`
}

type tSlot struct {
	ID string `json:"id"`
}

type tSlotListResponse struct {
	Slots []tSlot `json:"slots"`
}

type tBooking struct {
	ID             string  `json:"id"`
	UserID         string  `json:"userId"`
	Status         string  `json:"status"`
	ConferenceLink *string `json:"conferenceLink"`
}

type tErrorResponse struct {
	Error struct {
		Code string `json:"code"`
	} `json:"error"`
}
