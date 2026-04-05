package domain

import (
	"context"
	"errors"
	"fmt"
	"net/http"
)

var ErrNotFound = errors.New("not found")

const (
	ErrorCodeInvalidRequest = "INVALID_REQUEST"
	ErrorCodeUnauthorized   = "UNAUTHORIZED"
	ErrorCodeNotFound       = "NOT_FOUND"
	ErrorCodeRoomNotFound   = "ROOM_NOT_FOUND"
	ErrorCodeSlotNotFound   = "SLOT_NOT_FOUND"
	ErrorCodeSlotBooked     = "SLOT_ALREADY_BOOKED"
	ErrorCodeBookingMissing = "BOOKING_NOT_FOUND"
	ErrorCodeForbidden      = "FORBIDDEN"
	ErrorCodeScheduleExists = "SCHEDULE_EXISTS"
	ErrorCodeInternal       = "INTERNAL_ERROR"
)

type AppError struct {
	Code    string
	Message string
	Status  int
}

func (e *AppError) Error() string {
	return e.Message
}

func (e *AppError) Unwrap() error {
	return nil
}

func NewBadRequest(message string) error {
	return &AppError{Code: ErrorCodeInvalidRequest, Message: message, Status: http.StatusBadRequest}
}

func NewUnauthorized(message string) error {
	return &AppError{Code: ErrorCodeUnauthorized, Message: message, Status: http.StatusUnauthorized}
}

func NewForbidden(message string) error {
	return &AppError{Code: ErrorCodeForbidden, Message: message, Status: http.StatusForbidden}
}

func NewNotFound(message string) error {
	return &AppError{Code: ErrorCodeNotFound, Message: message, Status: http.StatusNotFound}
}

func NewConflict(message string) error {
	return &AppError{Code: ErrorCodeInvalidRequest, Message: message, Status: http.StatusConflict}
}

func NewUnavailable(message string) error {
	return &AppError{Code: ErrorCodeInternal, Message: message, Status: http.StatusInternalServerError}
}

func NewRoomNotFound(message string) error {
	return &AppError{Code: ErrorCodeRoomNotFound, Message: message, Status: http.StatusNotFound}
}

func NewSlotNotFound(message string) error {
	return &AppError{Code: ErrorCodeSlotNotFound, Message: message, Status: http.StatusNotFound}
}

func NewBookingNotFound(message string) error {
	return &AppError{Code: ErrorCodeBookingMissing, Message: message, Status: http.StatusNotFound}
}

func NewScheduleExists(message string) error {
	return &AppError{Code: ErrorCodeScheduleExists, Message: message, Status: http.StatusConflict}
}

func NewSlotAlreadyBooked(message string) error {
	return &AppError{Code: ErrorCodeSlotBooked, Message: message, Status: http.StatusConflict}
}

func WrapInternal(message string, err error) error {
	if err == nil {
		return nil
	}

	return fmt.Errorf("%s: %w", message, err)
}

func IsNotFound(err error) bool {
	return errors.Is(err, ErrNotFound)
}

func HTTPStatus(err error) int {
	var appErr *AppError
	if errors.As(err, &appErr) {
		return appErr.Status
	}

	if errors.Is(err, context.Canceled) {
		return http.StatusRequestTimeout
	}

	return http.StatusInternalServerError
}

func ErrorCode(err error) string {
	var appErr *AppError
	if errors.As(err, &appErr) {
		return appErr.Code
	}

	return ErrorCodeInternal
}
