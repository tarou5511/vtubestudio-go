package vts

import (
	"errors"
	"fmt"
	"strings"
	"testing"
)

func TestR5_2_R5_5_R5_6_R5_7_R5_8_R5_9_R5_10_R5_11_R5_12_APIErrorKinds(t *testing.T) {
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
		"no such item file":  ErrItemFileNotFound,
		"too many items":     ErrTooManyItems,
		"order taken":        ErrItemOrderTaken,
		"item rejected":      ErrItemRejected,
		"no such art mesh":   ErrArtMeshNotFound,
		"not now":            ErrUnavailable,
		"no physics":         ErrNoPhysics,
		"physics in use":     ErrPhysicsInUse,
		"no such group":      ErrPhysicsGroupNotFound,
		"no such preset":     ErrPresetNotFound,
		"restricted":         ErrEffectRestricted,
		"NDI cooldown":       ErrNDICooldown,
		"permission denied":  ErrPermissionDenied,
		"selection canceled": ErrSelectionCanceled,
	}
	tests := []struct {
		id   int
		want string // 空なら、どの種類でもない
	}{
		{1, "disabled"},
		{850, "no such item"},
		{900, "no such item"},
		{1050, "no such item"},
		{1250, "no such item"},
		{1000, "no model loaded"},
		{1052, "no such model"},
		{751, "no such item file"},
		{754, "too many items"},
		{756, "order taken"},
		{902, "order taken"},
		{760, "item rejected"},
		{1002, "no such art mesh"},
		{1053, "no such art mesh"},
		{753, "not now"},
		{800, "not now"},
		{903, "not now"},
		{1001, "not now"},
		{1101, "not now"},
		{1255, "not now"},
		{1200, "not now"},
		{700, "no model loaded"},
		{701, "no physics"},
		{702, "physics in use"},
		{704, "no such group"},
		{1203, "no such preset"},
		{1206, "restricted"},
		{550, "NDI cooldown"},
		{551, ""},
		{703, ""},
		{705, ""},
		{706, ""},
		{1150, ""},
		{1201, ""},
		{1202, ""},
		{1204, ""},
		{1205, ""},
		{750, ""},
		{752, ""},
		{755, ""},
		{757, ""},
		{758, ""},
		{759, ""},
		{851, ""},
		{901, ""},
		{1003, ""},
		{1051, ""},
		{1054, ""},
		{1100, ""},
		{1102, ""},
		{1251, ""},
		{1254, ""},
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

func TestR5_3_NoMessage(t *testing.T) {
	if got := (&APIError{ID: 900}).Error(); got != "VTube Studio error 900" {
		t.Errorf("got %q", got)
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
