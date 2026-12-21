package privacy_test

import (
	"testing"

	"github.com/alaya-agi/alaya/internal/privacy"
)

func TestContainsSensitive(t *testing.T) {
	cases := []struct {
		name  string
		value any
		want  bool
	}{
		{"plain text", "parser failed on escaped quotes", false},
		{"ordinary small words", "small fallback handling improvements", false},
		{"bearer token", "Authorization: Bearer abcdefghijklmnopqrstuvwxyz012345", true},
		{"api key assignment", "api_key=sk-abcdefghijklmnopqrstuvwx", true},
		{"camel key", map[string]any{"accessToken": "secret"}, true},
		{"nested", map[string]any{"items": []any{map[string]any{"password": "x"}}}, true},
	}
	for _, tc := range cases {
		if got := privacy.ContainsSensitive(tc.value); got != tc.want {
			t.Errorf("%s: ContainsSensitive = %v, want %v", tc.name, got, tc.want)
		}
	}
}
