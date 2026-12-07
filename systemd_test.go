package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// TestReplaceExecStartLine covers the pure helper that swaps the ExecStart=
// line of a unit for the one taken from the current template (which carries
// the new binary path).  It must preserve every other line of the unit and
// return ok=false when either side has no ExecStart= line.
func TestReplaceExecStartLine(t *testing.T) {
	// The template's ExecStart= line is the source of truth for the new path.
	template := generatedMarker + "\n[Unit]\nDescription=x\n[Service]\nExecStart=/new/binary -c conf\nExecStartPre=-/bin/sh -c '> log'\n"

	tests := []struct {
		name        string
		data        string
		wantOK      bool
		wantExec    string // the new ExecStart= line that must appear
		wantKeep    string // a line that must be preserved verbatim
		mustNotKeep string // a substring that must be gone (the old binary)
	}{
		{
			name:        "marker unit regenerates exec only",
			data:        generatedMarker + "\n[Unit]\n[Service]\nExecStart=/old/binary -c conf\nExecStartPre=-/bin/sh -c '> log'\n",
			wantOK:      true,
			wantExec:    "ExecStart=/new/binary -c conf",
			wantKeep:    "ExecStartPre=-/bin/sh -c '> log'",
			mustNotKeep: "/old/binary",
		},
		{
			name:        "non-marker unit keeps custom lines",
			data:        "# hand-edited\n[Unit]\nDescription=custom\n[Service]\nExecStart=/old/binary -c conf\nRestart=always\nSomeCustom=keepme\n",
			wantOK:      true,
			wantExec:    "ExecStart=/new/binary -c conf",
			wantKeep:    "SomeCustom=keepme",
			mustNotKeep: "/old/binary",
		},
		{
			name:   "no ExecStart in data -> no-op",
			data:   "# no exec\n[Unit]\n[Service]\nRestart=always\n",
			wantOK: false,
		},
		{
			name:   "empty data -> no-op",
			data:   "",
			wantOK: false,
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			out, ok := replaceExecStartLine([]byte(tc.data), template)
			if ok != tc.wantOK {
				t.Fatalf("ok = %v, want %v (data=%q)", ok, tc.wantOK, tc.data)
			}
			if !ok {
				return
			}
			s := string(out)
			if !strings.Contains(s, tc.wantExec) {
				t.Errorf("output missing %q:\n%s", tc.wantExec, s)
			}
			if tc.wantKeep != "" && !strings.Contains(s, tc.wantKeep) {
				t.Errorf("output lost preserved line %q:\n%s", tc.wantKeep, s)
			}
			if tc.mustNotKeep != "" && strings.Contains(s, tc.mustNotKeep) {
				t.Errorf("output still references %q:\n%s", tc.mustNotKeep, s)
			}
		})
	}
}

// TestUpdateUnitBinaryPathNonMarkerUnit verifies that a unit created by the
// old bash version (or hand-edited) — which lacks the generatedMarker — still
// gets its ExecStart updated when the binary path changes, and that the
// user's other customisations survive (only the ExecStart= line is swapped).
// UpdateUnitBinaryPath ignores systemctl errors, so no running systemd is
// needed; only the on-disk unit file is asserted.
func TestUpdateUnitBinaryPathNonMarkerUnit(t *testing.T) {
	tmpHome := t.TempDir()
	t.Setenv("HOME", tmpHome)

	oldBin := filepath.Join(tmpHome, "old-wireproxy")
	newBin := filepath.Join(tmpHome, "new-wireproxy")
	for _, p := range []string{oldBin, newBin} {
		if err := os.WriteFile(p, []byte("#!/bin/sh\nexit 0\n"), 0o755); err != nil {
			t.Fatal(err)
		}
	}

	cfg := &Config{WPPath: oldBin, BDPath: "/x/byedpi", NDPath: "/x/nodpi"}
	svc := NewService("wireproxy", cfg)

	// A hand-edited unit (no generatedMarker) with custom lines that must
	// survive the binary-path update.
	unitPath := filepath.Join(systemdUserDir(), svc.UnitName)
	if err := os.MkdirAll(filepath.Dir(unitPath), 0o755); err != nil {
		t.Fatal(err)
	}
	custom := "# hand-edited unit\n" +
		"[Unit]\nDescription=custom\n" +
		"[Service]\nType=simple\n" +
		"ExecStart=" + oldBin + " -c %h/.config/proxycontrol/wireproxy/wireproxy.conf\n" +
		"Restart=always\nSomeCustom=keepme\n"
	if err := os.WriteFile(unitPath, []byte(custom), 0o644); err != nil {
		t.Fatal(err)
	}

	svc.SetBinaryPath(newBin)
	UpdateUnitBinaryPath(svc)

	data, err := os.ReadFile(unitPath)
	if err != nil {
		t.Fatalf("read unit: %v", err)
	}
	if !strings.Contains(string(data), "ExecStart="+newBin) {
		t.Errorf("ExecStart not updated to %q:\n%s", newBin, data)
	}
	if strings.Contains(string(data), oldBin) {
		t.Errorf("unit still references old binary %q:\n%s", oldBin, data)
	}
	// The targeted edit must preserve the user's customisations (a full
	// regenerate would have dropped them and added the generatedMarker).
	for _, want := range []string{"SomeCustom=keepme", "Restart=always", "# hand-edited unit"} {
		if !strings.Contains(string(data), want) {
			t.Errorf("unit lost customisation %q:\n%s", want, data)
		}
	}
	if strings.HasPrefix(string(data), generatedMarker) {
		t.Errorf("non-marker unit was regenerated with the marker (should be an in-place edit):\n%s", data)
	}
}

// TestUpdateUnitBinaryPathMissingUnit verifies that supplying a binary
// location when the unit does not exist yet creates the unit (pointing its
// ExecStart at the configured binary) instead of silently no-op'ing.  This
// is the "supply a new binary location -> systemd service isn't updated"
// bug: previously UpdateUnitBinaryPath returned early when ReadFile failed.
func TestUpdateUnitBinaryPathMissingUnit(t *testing.T) {
	tmpHome := t.TempDir()
	t.Setenv("HOME", tmpHome)

	bin := filepath.Join(tmpHome, "wireproxy")
	if err := os.WriteFile(bin, []byte("#!/bin/sh\nexit 0\n"), 0o755); err != nil {
		t.Fatal(err)
	}

	cfg := &Config{WPPath: bin, BDPath: "/x/byedpi", NDPath: "/x/nodpi"}
	svc := NewService("wireproxy", cfg)

	unitPath := filepath.Join(systemdUserDir(), svc.UnitName)
	if _, err := os.Stat(unitPath); !os.IsNotExist(err) {
		t.Fatalf("unit should not exist before update, got err=%v", err)
	}

	svc.SetBinaryPath(bin)
	UpdateUnitBinaryPath(svc)

	data, err := os.ReadFile(unitPath)
	if err != nil {
		t.Fatalf("unit was not created; read err=%v", err)
	}
	if !strings.Contains(string(data), "ExecStart="+bin) {
		t.Errorf("created unit ExecStart not %q:\n%s", bin, data)
	}
	if !strings.Contains(string(data), generatedMarker) {
		t.Errorf("created unit missing generated marker:\n%s", data)
	}
	// EnsureUnit also pre-creates the log file.
	if _, err := os.Stat(svc.LogFile); err != nil {
		t.Errorf("log file not created at %q: %v", svc.LogFile, err)
	}
}

// TestEnsureLogFile verifies the helper creates a missing log file (and its
// parent directory) and leaves an existing file untouched.
func TestEnsureLogFile(t *testing.T) {
	tmp := t.TempDir()
	logPath := filepath.Join(tmp, "svc", "svc.log")

	if err := ensureLogFile(logPath); err != nil {
		t.Fatalf("ensureLogFile (create): %v", err)
	}
	info, err := os.Stat(logPath)
	if err != nil {
		t.Fatalf("log file not created: %v", err)
	}
	if info.Size() != 0 {
		t.Errorf("created log file size = %d, want 0", info.Size())
	}

	// Pre-existing content must survive a second call.
	want := "existing line\n"
	if err := os.WriteFile(logPath, []byte(want), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := ensureLogFile(logPath); err != nil {
		t.Fatalf("ensureLogFile (existing): %v", err)
	}
	got, err := os.ReadFile(logPath)
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != want {
		t.Errorf("log file content changed = %q, want %q", got, want)
	}

	if err := ensureLogFile(""); err != nil {
		t.Errorf("ensureLogFile(\"\") returned err=%v, want nil", err)
	}
}
