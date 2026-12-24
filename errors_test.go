package vts

import (
	"errors"
	"fmt"
	"strings"
	"testing"
)

func TestR5_2_APIErrorKinds(t *testing.T) {
	kinds := map[string]error{
		"disabled":          ErrAPIDisabled,
		"not authenticated": ErrNotAuthenticated,
		"permission":        ErrPermissionRequired,
		"denied":            ErrTokenDenied,
		"pending":           ErrTokenPending,
	}
	tests := []struct {
		id   int
		want string // 空なら、どの種類でもない
	}{
		{1, "disabled"},
		{8, "not authenticated"},
		{9, "permission"},
		{50, "denied"},
		{51, "pending"},
		{0, ""},
		{2, ""},
		{52, ""},
		{-1, ""},
	}
	for _, tt := range tests {
		t.Run(fmt.Sprint(tt.id), func(t *testing.T) {
			err := fmt.Errorf("wrapped: %w", &APIError{ID: tt.id, Message: "m"})
			for name, kind := range kinds {
				if got, want := errors.Is(err, kind), name == tt.want; got != want {
					t.Errorf("errors.Is(%d, %s) = %v, want %v", tt.id, name, got, want)
				}
			}
		})
	}
}

func TestR5_3_UnknownAPIErrorKeepsDetails(t *testing.T) {
	for _, id := range []int{0, 99999} {
		err := fmt.Errorf("wrapped: %w", &APIError{ID: id, Message: "something new"})
		var api *APIError
		if !errors.As(err, &api) || api.ID != id || api.Message != "something new" {
			t.Fatalf("id %d: got %+v", id, api)
		}
		if s := err.Error(); !strings.Contains(s, fmt.Sprint(id)) || !strings.Contains(s, "something new") {
			t.Errorf("id %d: Error() = %q", id, s)
		}
	}
}
