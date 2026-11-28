package main

import "testing"

// TestMatchAssetSkipsWindows verifies that MatchAsset never picks a
// Windows (mingw-w64) build when a Linux build for the same arch token
// exists.  This is the root cause of the "exec format error" bug on
// byedpi: GitHub lists byedpi-<v>-x86_64-w64.zip (a PE executable)
// alongside byedpi-<v>-x86_64.tar.gz (an ELF), both containing the
// "x86_64" token, and the old code returned whichever came first.
func TestMatchAssetSkipsWindows(t *testing.T) {
	// Real byedpi v0.17.3 asset names, with the Windows zip FIRST
	// (the worst case — the old code would have picked it).
	assets := []githubAsset{
		{Name: "byedpi-17.3-x86_64-w64.zip"},  // Windows mingw — must skip
		{Name: "byedpi-17.3-x86_64.tar.gz"},   // Linux ELF — must pick
		{Name: "byedpi-17.3-aarch64.tar.gz"},
		{Name: "byedpi-17.3-i686-w64.zip"},    // Windows mingw 32-bit
		{Name: "byedpi-17.3-i686.tar.gz"},
		{Name: "byedpi-17.3-armv7l.tar.gz"},
	}
	rel := &githubRelease{TagName: "v0.17.3", Assets: assets}

	cfg := &Config{WPPath: "/x/wireproxy", BDPath: "/x/byedpi", NDPath: "/x/nodpi"}
	svc := NewService("byedpi", cfg)

	got, err := svc.MatchAsset(rel)
	if err != nil {
		t.Fatalf("MatchAsset error: %v", err)
	}
	if got.Name != "byedpi-17.3-x86_64.tar.gz" {
		t.Errorf("picked %q; want byedpi-17.3-x86_64.tar.gz (Linux, not the Windows -w64.zip)", got.Name)
	}
}

// TestMatchAssetWireproxyAndNodpi confirms the Linux arch tokens for
// wireproxy ("linux_amd64") and nodpi ("linux_x64") still match and are
// not falsely rejected as Windows.
func TestMatchAssetWireproxyAndNodpi(t *testing.T) {
	cfg := &Config{WPPath: "/x/wireproxy", BDPath: "/x/byedpi", NDPath: "/x/nodpi"}

	wp := NewService("wireproxy", cfg)
	wpRel := &githubRelease{Assets: []githubAsset{
		{Name: "wireproxy_1.0.18_linux_amd64.tar.gz"},
		{Name: "wireproxy_1.0.18_windows_amd64.zip"},
	}}
	got, err := wp.MatchAsset(wpRel)
	if err != nil {
		t.Fatalf("wireproxy MatchAsset error: %v", err)
	}
	if got.Name != "wireproxy_1.0.18_linux_amd64.tar.gz" {
		t.Errorf("wireproxy picked %q; want the linux_amd64 tarball", got.Name)
	}

	nd := NewService("nodpi", cfg)
	ndRel := &githubRelease{Assets: []githubAsset{
		{Name: "nodpi_v2.3_linux_x64.zip"}, // nodpi ships a PyInstaller .zip on Linux
	}}
	got, err = nd.MatchAsset(ndRel)
	if err != nil {
		t.Fatalf("nodpi MatchAsset error: %v", err)
	}
	if got.Name != "nodpi_v2.3_linux_x64.zip" {
		t.Errorf("nodpi picked %q; want nodpi_v2.3_linux_x64.zip", got.Name)
	}
}

// TestIsWindowsAsset covers the Windows-detection predicate directly.
func TestIsWindowsAsset(t *testing.T) {
	cases := map[string]bool{
		"byedpi-17.3-x86_64-w64.zip":  true,  // mingw-w64
		"byedpi-17.3-i686-w64.zip":    true,
		"foo_windows.zip":             true,
		"foo-mingw.tar.gz":            true,
		"ciadpi.exe":                  true,
		"byedpi-17.3-x86_64.tar.gz":   false, // Linux
		"wireproxy_1.0.18_linux_amd64.tar.gz": false,
		"nodpi_v2.3_linux_x64.zip":    false, // Linux PyInstaller bundle
	}
	for name, want := range cases {
		if got := isWindowsAsset(name); got != want {
			t.Errorf("isWindowsAsset(%q) = %v; want %v", name, got, want)
		}
	}
}
