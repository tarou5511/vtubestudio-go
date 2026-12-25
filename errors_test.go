package vts

import (
	"errors"
	"fmt"
	"strings"
	"testing"
)

func TestR5_2_R5_5_R5_6_R5_7_R5_8_APIErrorKinds(t *testing.T) {
	kinds := map[string]error{
		"disabled":           ErrAPIDisabled,
		"not authenticated":  ErrNotAuthenticated,
		"permission":         ErrPermissionRequired,
		"denied":             ErrTokenDenied,
		"pending":            ErrTokenPending,
		"no such model":      ErrModelNotFound,
		"queue full":         ErrHotkeyQueueFull,
		"no model loaded":    ErrNoModelLoaded,
		"no such hotkey":     ErrHotkeyNotFound,
		"cooldown":           ErrHotkeyCooldown,
		"unavailable":        ErrHotkeyUnavailable,
		"no such item":       ErrItemNotFound,
		"unsupported":        ErrHotkeyUnsupported,
		"no such parameter":  ErrParameterNotFound,
		"parameter owned":    ErrParameterOwned,
		"parameter in use":   ErrParameterInUse,
		"model cooldown":     ErrModelCooldown,
		"model unavailable":  ErrModelUnavailable,
		"no such expression": ErrExpressionNotFound,
	}
	tests := []struct {
		id   int
		want string // 空なら、どの種類でもない
	}{
		{1, "disabled"},
		{250, "no model loaded"},
		{300, "no model loaded"},
		{652, "no model loaded"},
		{500, "no such parameter"},
		{153, "model cooldown"},
		{154, "model unavailable"},
		{601, "no such expression"},
		{651, "no such expression"},
		{151, ""},
		{600, ""},
		{650, ""},
		{252, ""},
		{302, ""},
		{8, "not authenticated"},
		{9, "permission"},
		{50, "denied"},
		{51, "pending"},
		{150, "no such model"}, // 実機が返す番号
		{152, "no such model"}, // 公式の一覧の番号
		{200, "queue full"},
		{201, "no model loaded"},
		{202, "no such hotkey"},
		{203, "cooldown"},
		{205, "unavailable"},
		{207, "no such item"},
		{208, "unsupported"},
		{453, "no such parameter"},
		{401, "no such parameter"},
		{352, "parameter owned"},
		{402, "parameter owned"},
		{454, "parameter in use"},
		{351, ""},
		{403, ""},
		{455, ""},
		{151, ""},
		{204, ""},
		{206, ""},
		{209, ""},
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
	for _, id := range []int{0, 204, 206, 99999} {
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
