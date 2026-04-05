package uuidutil

import "testing"

func TestNewStringProducesUUIDLikeValue(t *testing.T) {
	t.Parallel()

	value, err := NewString()
	if err != nil {
		t.Fatalf("new uuid string: %v", err)
	}

	if len(value) != 36 {
		t.Fatalf("expected UUID length 36, got %d", len(value))
	}

	if value[8] != '-' || value[13] != '-' || value[18] != '-' || value[23] != '-' {
		t.Fatalf("unexpected UUID format: %s", value)
	}
}
