package agent

import (
	"encoding/base64"
	"encoding/json"
	"testing"
)

func TestCursorDPAPIRoundTrip(t *testing.T) {
	secret := `{"accessToken":"tok_test_123","refreshToken":"ref_456"}`
	encrypted, err := dpapiProtect([]byte(secret))
	if err != nil {
		t.Fatalf("dpapiProtect: %v", err)
	}
	wrapped, _ := json.Marshal(map[string]any{
		"version": 1,
		"dpapi":   base64.StdEncoding.EncodeToString(encrypted),
	})
	tok, err := extractTokenFromCursorDPAPI(wrapped)
	if err != nil {
		t.Fatalf("extractTokenFromCursorDPAPI: %v", err)
	}
	if tok != "tok_test_123" {
		t.Fatalf("got token %q, want tok_test_123", tok)
	}
}
