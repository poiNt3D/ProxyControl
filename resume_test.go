package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/godbus/dbus/v5"
)

// TestIsResumeEvent verifies the PrepareForSleep signal interpretation:
// only a resume (boolean argument false) on the right signal counts.
func TestIsResumeEvent(t *testing.T) {
	const name = "org.freedesktop.login1.Manager.PrepareForSleep"
	cases := []struct {
		label string
		sig   *dbus.Signal
		want  bool
	}{
		{"resume (false)", &dbus.Signal{Name: name, Body: []interface{}{false}}, true},
		{"suspend (true)", &dbus.Signal{Name: name, Body: []interface{}{true}}, false},
		{"empty body", &dbus.Signal{Name: name, Body: nil}, false},
		{"missing argument", &dbus.Signal{Name: name, Body: []interface{}{}}, false},
		{"wrong type", &dbus.Signal{Name: name, Body: []interface{}{"notabool"}}, false},
		{"different signal name", &dbus.Signal{Name: "org.freedesktop.login1.Manager.SomethingElse", Body: []interface{}{false}}, false},
		{"nil signal", nil, false},
	}
	for _, c := range cases {
		if got := isResumeEvent(c.sig); got != c.want {
			t.Errorf("%s: got %v, want %v", c.label, got, c.want)
		}
	}
}

// TestResumeUnitContent verifies the resume unit runs the binary with
// --resume (not a shell helper or dbus-monitor), carries the generated
// marker so its ExecStart can be refreshed, and keeps Restart=always.
func TestResumeUnitContent(t *testing.T) {
	got := resumeUnitContent("/usr/local/bin/proxycontrol")

	if !strings.HasPrefix(got, generatedMarker) {
		t.Errorf("resume unit must start with the generated marker:\n%s", got)
	}
	if !strings.Contains(got, "ExecStart=/usr/local/bin/proxycontrol --resume") {
		t.Errorf("resume unit ExecStart must run the binary with --resume:\n%s", got)
	}
	if !strings.Contains(got, "Restart=always") {
		t.Errorf("resume unit must keep Restart=always:\n%s", got)
	}
	if strings.Contains(got, "dbus-monitor") {
		t.Errorf("resume unit must not reference dbus-monitor (uses the binary in-process):\n%s", got)
	}
	if strings.Contains(got, "proxycontrol-resume.sh") {
		t.Errorf("resume unit must not reference the old shell script:\n%s", got)
	}
	if strings.Contains(got, "ConditionPathExists") {
		t.Errorf("resume unit must not carry a ConditionPathExists guard (no dbus-monitor dependency):\n%s", got)
	}
}

// TestEnsureSystemdUnitsResumeUnit is an integration check that
// EnsureSystemdUnits writes proxycontrol-resume.service with an
// ExecStart that runs the binary with --resume, and that it no longer
// drops the proxycontrol-resume.sh shell helper next to the configs.
// HOME is redirected to a temp dir; systemctl enable/start/daemon-reload
// calls fail silently in the test env (their errors are ignored).
func TestEnsureSystemdUnitsResumeUnit(t *testing.T) {
	tmpHome := t.TempDir()
	t.Setenv("HOME", tmpHome)

	cfg := &Config{WPPath: "/x/wireproxy", BDPath: "/x/byedpi", NDPath: "/x/nodpi"}
	EnsureSystemdUnits(cfg)

	unit, err := os.ReadFile(filepath.Join(tmpHome, ".config", "systemd", "user", resumeUnitName))
	if err != nil {
		t.Fatalf("resume unit not written: %v", err)
	}
	if !strings.HasPrefix(string(unit), generatedMarker) {
		t.Errorf("resume unit missing generated marker:\n%s", unit)
	}
	if !strings.Contains(string(unit), " --resume") {
		t.Errorf("resume unit ExecStart must run the binary with --resume:\n%s", unit)
	}
	if strings.Contains(string(unit), "proxycontrol-resume.sh") {
		t.Errorf("resume unit still references the old shell script:\n%s", unit)
	}

	// The shell helper must no longer be generated next to the configs.
	if _, err := os.Stat(filepath.Join(tmpHome, ".config", "proxycontrol", "proxycontrol-resume.sh")); err == nil {
		t.Error("proxycontrol-resume.sh should no longer be written; the binary handles resume in-process")
	}
}

