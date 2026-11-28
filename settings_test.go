package main

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

// TestApplyServiceSettingsBinaryPath verifies that changing the binary
// path via the settings dialog persists the new path, flips
// BinaryExists, and rewrites the unit's ExecStart to point at the new
// binary.  It also covers clearing the path (empty string), which must
// drop BinaryExists without rewriting the unit (there is no binary to
// point at).  HOME is redirected to a temp dir so the real config and
// units are untouched; UpdateUnitBinaryPath ignores systemctl errors, so
// no running systemd is needed.
func TestApplyServiceSettingsBinaryPath(t *testing.T) {
	tmpHome := t.TempDir()
	t.Setenv("HOME", tmpHome)

	// Two real files on disk so the dialog's existence validation would
	// pass and BinaryExists() flips true.
	oldBin := filepath.Join(tmpHome, "old-wireproxy")
	newBin := filepath.Join(tmpHome, "new-wireproxy")
	for _, p := range []string{oldBin, newBin} {
		if err := os.WriteFile(p, []byte("#!/bin/sh\nexit 0\n"), 0o755); err != nil {
			t.Fatal(err)
		}
	}

	cfg := &Config{WPPath: oldBin, BDPath: "/x/byedpi", NDPath: "/x/nodpi"}
	svc := NewService("wireproxy", cfg)

	// Seed the unit file directly (EnsureUnit would daemon-reload and
	// surface that error in a test env without systemd).  It carries the
	// generatedMarker so UpdateUnitBinaryPath will rewrite it.
	unitPath := filepath.Join(systemdUserDir(), svc.UnitName)
	if err := os.MkdirAll(filepath.Dir(unitPath), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(unitPath, []byte(wireproxyUnitContent(oldBin)), 0o644); err != nil {
		t.Fatal(err)
	}

	// Apply a new binary path.  Pass the current port so ApplyPort is
	// skipped (no systemctl side effects); auto=false -> Disable, errors
	// ignored by applyServiceSettings.
	applyServiceSettings(cfg, svc, false, strconv.Itoa(svc.Port()), svc.RepoSlug(), newBin)

	if got := svc.BinaryPath(); got != newBin {
		t.Errorf("BinaryPath after apply = %q, want %q", got, newBin)
	}
	if !svc.BinaryExists() {
		t.Errorf("BinaryExists = false after setting a real path, want true")
	}
	data, err := os.ReadFile(unitPath)
	if err != nil {
		t.Fatalf("read unit: %v", err)
	}
	if !strings.Contains(string(data), "ExecStart="+newBin) {
		t.Errorf("unit ExecStart not updated to %q:\n%s", newBin, data)
	}
	if strings.Contains(string(data), oldBin) {
		t.Errorf("unit still references the old binary %q:\n%s", oldBin, data)
	}

	// Now clear the path: BinaryExists must drop to false, and the unit
	// must be left as-is (UpdateUnitBinaryPath is skipped for empty).
	applyServiceSettings(cfg, svc, false, strconv.Itoa(svc.Port()), svc.RepoSlug(), "")
	if svc.BinaryPath() != "" {
		t.Errorf("BinaryPath after clear = %q, want empty", svc.BinaryPath())
	}
	if svc.BinaryExists() {
		t.Errorf("BinaryExists = true after clearing the path, want false")
	}
	data, err = os.ReadFile(unitPath)
	if err != nil {
		t.Fatalf("read unit after clear: %v", err)
	}
	// The unit should still reference the last-set binary (newBin), not
	// be rewritten to empty.
	if !strings.Contains(string(data), "ExecStart="+newBin) {
		t.Errorf("unit ExecStart changed after clearing path; should be left as-is:\n%s", data)
	}
}
