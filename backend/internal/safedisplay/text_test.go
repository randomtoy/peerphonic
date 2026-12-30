package safedisplay

import "testing"

func TestText(t *testing.T) {
	for _, raw := range []string{"Books passkey=key", "API_KEY = secret", "apiKey=a", "Password=123", "TOKEN%3Dsecret", "magnet:?xt=value", "https://private.invalid"} {
		if Text(raw) != "" {
			t.Errorf("published %q", raw)
		}
	}
	if Text("  100% A+B — Токен  ") != "100% A+B — Токен" {
		t.Fatal("altered display text")
	}
}
