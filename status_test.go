package main

import (
	"image/color"
	"testing"
)

// withLang sets currentStrings to the given locale's table for the
// duration of fn and restores it afterwards, so helper tests see a
// deterministic language.
func withLang(t *testing.T, code string, fn func()) {
	t.Helper()
	saved := currentStrings
	defer func() { currentStrings = saved }()
	currentStrings = loadLangStrings("", code)
	fn()
}

// TestServiceStateText verifies the service indicator's state word in both
// locales (Running / Stopped), with no port or autostart.
func TestServiceStateText(t *testing.T) {
	withLang(t, "en", func() {
		if got := serviceStateText(true); got != "Running" {
			t.Errorf("en serviceStateText(true) = %q, want Running", got)
		}
		if got := serviceStateText(false); got != "Stopped" {
			t.Errorf("en serviceStateText(false) = %q, want Stopped", got)
		}
	})
	withLang(t, "ru", func() {
		if got := serviceStateText(true); got != "Запущен" {
			t.Errorf("ru serviceStateText(true) = %q, want Запущен", got)
		}
		if got := serviceStateText(false); got != "Остановлен" {
			t.Errorf("ru serviceStateText(false) = %q, want Остановлен", got)
		}
	})
}

// TestConnectionStateText verifies the connection indicator's state word:
// OK when the probe succeeded, Failed otherwise — in both locales.
func TestConnectionStateText(t *testing.T) {
	withLang(t, "en", func() {
		if got := connectionStateText(true); got != "OK" {
			t.Errorf("en connectionStateText(true) = %q, want OK", got)
		}
		if got := connectionStateText(false); got != "Failed" {
			t.Errorf("en connectionStateText(false) = %q, want Failed", got)
		}
	})
	withLang(t, "ru", func() {
		if got := connectionStateText(true); got != "OK" {
			t.Errorf("ru connectionStateText(true) = %q, want OK", got)
		}
		if got := connectionStateText(false); got != "Ошибка" {
			t.Errorf("ru connectionStateText(false) = %q, want Ошибка", got)
		}
	})
}

// TestStatusDotColor verifies the shared dot palette: green for a good
// state, red for a bad one (used by both the service and connection dots).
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

// TestStatusTextHasNoPortOrAutostart guards against regressions: none of
// the status-row words may mention port or autostart in any locale — they
// live only in the settings dialog now.
func TestStatusTextHasNoPortOrAutostart(t *testing.T) {
	for _, code := range []string{"en", "ru"} {
		withLang(t, code, func() {
			for _, s := range []string{
				serviceStateText(true), serviceStateText(false),
				connectionStateText(true), connectionStateText(false),
				T("status.service"), T("status.connection"),
			} {
				for _, bad := range []string{"Port", "Авто", "порт", "авто"} {
					if containsSubstring(s, bad) {
						t.Errorf("locale %s: status text %q must not mention %q", code, s, bad)
					}
				}
			}
		})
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
