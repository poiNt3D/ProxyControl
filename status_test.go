package main

import (
	"image/color"
	"testing"
)

// TestServiceStateText verifies the service indicator's state word matches
// the reworked spec (Running / Stopped), with no port or autostart.
func TestServiceStateText(t *testing.T) {
	cases := []struct {
		active bool
		want   string
	}{
		{true, "Запущен"},
		{false, "Остановлен"},
	}
	for _, c := range cases {
		if got := serviceStateText(c.active); got != c.want {
			t.Errorf("serviceStateText(%v) = %q, want %q", c.active, got, c.want)
		}
	}
}

// TestConnectionStateText verifies the connection indicator's state word:
// OK when the probe succeeded, Ошибка (Failed) otherwise — also used when
// the service is stopped.
func TestConnectionStateText(t *testing.T) {
	cases := []struct {
		ok   bool
		want string
	}{
		{true, "OK"},
		{false, "Ошибка"},
	}
	for _, c := range cases {
		if got := connectionStateText(c.ok); got != c.want {
			t.Errorf("connectionStateText(%v) = %q, want %q", c.ok, got, c.want)
		}
	}
}

// TestStatusDotColor verifies the dot is green for a good state and red for
// a bad one — the single palette shared by the service and connection dots.
func TestStatusDotColor(t *testing.T) {
	green := color.NRGBA{R: 40, G: 180, B: 40, A: 255}
	red := color.NRGBA{R: 200, G: 40, B: 40, A: 255}
	if got := statusDotColor(true); got != green {
		t.Errorf("statusDotColor(true) = %v, want green %v", got, green)
	}
	if got := statusDotColor(false); got != red {
		t.Errorf("statusDotColor(false) = %v, want red %v", got, red)
	}
}

// TestStatusTextHasNoPortOrAutostart guards against regressions: neither
// indicator's state word may mention the port or autostart, which now live
// only in the settings dialog.
func TestStatusTextHasNoPortOrAutostart(t *testing.T) {
	for _, s := range []string{
		serviceStateText(true), serviceStateText(false),
		connectionStateText(true), connectionStateText(false),
	} {
		for _, bad := range []string{"Порт", "Авто", "порт", "авто"} {
			if containsSubstring(s, bad) {
				t.Errorf("status text %q must not mention %q", s, bad)
			}
		}
	}
}

func containsSubstring(s, sub string) bool {
	for i := 0; i+len(sub) <= len(s); i++ {
		if s[i:i+len(sub)] == sub {
			return true
		}
	}
	return false
}
