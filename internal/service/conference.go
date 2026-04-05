package service

import (
	"context"
	"fmt"
	"strings"
)

type MockConferenceService struct {
	BaseURL string
	Fail    bool
}

func (s MockConferenceService) CreateLink(_ context.Context, roomID string, slotID string, userID string) (string, error) {
	if s.Fail {
		return "", fmt.Errorf("conference service failed")
	}

	baseURL := strings.TrimRight(s.BaseURL, "/")
	return fmt.Sprintf("%s/%s/slots/%s?user=%s", baseURL, roomID, slotID, userID), nil
}
