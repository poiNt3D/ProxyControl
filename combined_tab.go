package main

import (
	"strings"
	"time"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/dialog"
	"fyne.io/fyne/v2/widget"
)

// combinedTab is the first tab (Общий).  It presents a radio group that
// selects which backend proxy the combined SOCKS5 listener on :8880
// chains to, plus a split-tunneling control: when enabled, only domains
// in the user's pattern list are forwarded through the proxy; all other
// traffic gets a direct connection.
//
// The listener itself runs in a separate background process
// (proxycontrol-bg.service, started with --background).  This tab does
// NOT run the listener — it persists the user's choices to the config
// files and restarts the background service so it picks them up.
type combinedTab struct {
	services map[string]*ServiceDef
	win      fyne.Window
	cfg      *Config

	radio        *widget.RadioGroup
	status       *widget.Label
	startBtn     *widget.Button // label toggles Start/Restart like service tabs
	splitCheck   *widget.Check
	splitLabel   *widget.Label
	splitDomains []string // loaded from ~/.config/proxycontrol/.split_domains
	content      fyne.CanvasObject

	suppress bool // true during programmatic SetSelected
}

// newCombinedTab builds the Combined tab.  The persisted backend is
// shown in the radio but the background service is not started here;
// call Restore after the window is shown so any start-up error is
// visible.  Split-tunnel domains are loaded from the .split_domains
// file so the status label can show the count.
func newCombinedTab(services map[string]*ServiceDef, win fyne.Window, cfg *Config) *combinedTab {
	t := &combinedTab{services: services, win: win, cfg: cfg}
	t.splitDomains = LoadSplitDomains()

	title := widget.NewLabel(T("combined.title"))
	title.TextStyle = fyne.TextStyle{Bold: true}

	t.status = widget.NewLabel(T("combined.status_off"))
	t.status.TextStyle = fyne.TextStyle{Italic: true}

	t.radio = widget.NewRadioGroup(
		[]string{T("combined.off"), "WireProxy", "ByeDPI", "NoDPI"},
		func(sel string) {
			if t.suppress {
				return
			}
			t.applySelection(sel)
		},
	)
	t.radio.Horizontal = false

	// Split-tunneling controls.  Create splitLabel first so the check
	// callback (fired by SetChecked below) can safely call
	// refreshSplitStatus.
	t.splitLabel = widget.NewLabel("")
	t.splitLabel.TextStyle = fyne.TextStyle{Italic: true}

	t.splitCheck = widget.NewCheck(T("split.enable"), func(on bool) {
		if t.suppress {
			return
		}
		t.cfg.SplitEnabled = on
		_ = t.cfg.Save()
		t.applySplit()
		t.refreshSplitStatus()
	})

	splitBtn := widget.NewButton(T("split.domains_btn"), func() {
		t.showSplitDomainsWindow()
	})

	splitRow := container.NewHBox(t.splitCheck, splitBtn)

	// Control buttons for the background proxy service
	// (proxycontrol-bg.service).  These mirror the service tabs: a single
	// Start button whose label switches to "Restart" when the service is
	// already running (see refreshStatus), plus Stop and Settings.  The
	// radio selects which backend to chain to; these buttons give direct
	// service control.
	t.startBtn = widget.NewButton(T("btn.start"), func() {
		if BgIsActive() {
			_ = BgRestart()
		} else {
			_ = BgStart()
		}
		t.refreshStatus()
	})
	stopBtn := widget.NewButton(T("btn.stop"), func() {
		_ = BgStop()
		t.refreshStatus()
	})
	settingsBtn := widget.NewButton(T("btn.settings"), func() {
		showGeneralSettingsDialog(t.win, t.cfg, func() {})
	})

	buttonRow := container.NewHBox(t.startBtn, stopBtn, settingsBtn)

	// Set the checkbox without triggering the callback (suppress is
	// still true from the radio init below, but set it here too for
	// clarity).
	t.suppress = true
	t.splitCheck.SetChecked(cfg.SplitEnabled)
	t.suppress = false
	t.refreshSplitStatus()

	// Show the persisted selection in the radio without triggering apply.
	saved := LoadCombinedBackend()
	t.suppress = true
	t.radio.SetSelected(labelForKey(saved))
	t.suppress = false

	// Border layout anchors the button row to the bottom of the window
	// regardless of size; the status/radio/split controls sit at the top.
	topContent := container.NewVBox(title, t.status, t.radio, splitRow, t.splitLabel)
	t.content = container.NewBorder(topContent, buttonRow, nil, nil, nil)
	return t
}

// Content returns the root canvas object for this tab.
func (t *combinedTab) Content() fyne.CanvasObject { return t.content }

// Restore starts the background proxy service if the persisted backend
// is not "off".  Call after the window is shown so any error is visible.
// Safe to call from a goroutine.
func (t *combinedTab) Restore(key string) {
	if key == "" || key == "off" {
		t.refreshStatus()
		return
	}
	if err := BgStart(); err != nil {
		dialog.ShowError(err, t.win)
		t.suppress = true
		t.radio.SetSelected(T("combined.off"))
		t.suppress = false
		SaveCombinedBackend("off")
	}
	t.refreshStatus()
}

// applySelection is the radio OnChanged handler: maps the label to a
// service key, persists the choice, and starts or stops the background
// service accordingly.  The background process reads .combined_backend
// on startup to decide which backend to chain to.
func (t *combinedTab) applySelection(sel string) {
	key := keyForLabel(sel)
	SaveCombinedBackend(key)
	if key == "off" {
		_ = BgStop()
	} else {
		if err := BgRestart(); err != nil {
			dialog.ShowError(err, t.win)
			t.suppress = true
			t.radio.SetSelected(T("combined.off"))
			t.suppress = false
			SaveCombinedBackend("off")
		}
	}
	t.refreshStatus()
}

// applySplit restarts the background service so it picks up the current
// split-tunnel settings (enabled flag from config.json, domains from
// .split_domains).  Only restarts if the service is already running —
// if it is off the settings are simply persisted for next start.
func (t *combinedTab) applySplit() {
	if BgIsActive() {
		_ = BgRestart()
	}
}

// refreshStatus updates the one-line status label from the background
// service state and backend service activity, and toggles the Start
// button label between "Start" and "Restart" to match the service tabs.
func (t *combinedTab) refreshStatus() {
	// Toggle the Start button label first — runs regardless of which
	// early-return branch is taken below.
	if BgIsActive() {
		t.startBtn.SetText(T("btn.restart"))
	} else {
		t.startBtn.SetText(T("btn.start"))
	}
	if !BgIsActive() {
		t.status.SetText(T("combined.status_off"))
		return
	}
	backend := LoadCombinedBackend()
	if backend == "" || backend == "off" {
		t.status.SetText(T("combined.status_off"))
		return
	}
	svc := t.services[backend]
	if svc == nil {
		t.status.SetText(T("combined.status_off_short"))
		return
	}
	if svc.IsActive() {
		t.status.SetText(T("combined.status_active", combinedPort, svc.Label, svc.Port()))
	} else {
		t.status.SetText(T("combined.status_stopped", svc.Label))
	}
}

// refreshSplitStatus updates the split-tunnel status label.
func (t *combinedTab) refreshSplitStatus() {
	if !t.cfg.SplitEnabled {
		t.splitLabel.SetText("")
		return
	}
	t.splitLabel.SetText(T("split.status_on", len(t.splitDomains)))
}

// showSplitDomainsWindow opens a separate, freely-resizable window for
// editing the domain pattern list (one per line; lines starting with #
// are comments).  A separate window is used instead of a modal dialog
// because Fyne dialogs are constrained to the parent window's size —
// a multi-line text editor needs room the parent may not have.  On
// Apply the list is parsed, saved to ~/.config/proxycontrol/.split_domains,
// and applied to the CombinedMode.
func (t *combinedTab) showSplitDomainsWindow() {
	w := fyne.CurrentApp().NewWindow(T("split.domains_title"))

	entry := widget.NewMultiLineEntry()
	entry.SetMinRowsVisible(20)
	entry.Wrapping = fyne.TextWrapOff
	entry.SetText(strings.Join(t.splitDomains, "\n"))

	hint := widget.NewLabel(T("split.hint"))
	hint.TextStyle = fyne.TextStyle{Italic: true}

	applyBtn := widget.NewButton(T("btn.apply"), func() {
		domains := parseDomainList(entry.Text)
		if err := SaveSplitDomains(domains); err != nil {
			dialog.ShowError(err, w)
			return
		}
		t.splitDomains = domains
		t.applySplit()
		t.refreshSplitStatus()
		w.Close()
	})
	cancelBtn := widget.NewButton(T("btn.cancel"), func() {
		w.Close()
	})

	bottom := container.NewHBox(cancelBtn, applyBtn)
	editor := container.NewBorder(hint, bottom, nil, nil, entry)
	w.SetContent(editor)
	w.Resize(fyne.NewSize(560, 480))
	w.Show()
}

// parseDomainList splits the text area content into clean domain
// patterns: one per line, trimmed, blank lines and comments (#) removed.
func parseDomainList(text string) []string {
	var out []string
	for _, line := range strings.Split(text, "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		out = append(out, line)
	}
	return out
}

// statusLoop periodically refreshes the status label so it reflects
// backend stops/starts made from the service's own tab.
func (t *combinedTab) statusLoop() {
	tk := time.NewTicker(2 * time.Second)
	defer tk.Stop()
	for range tk.C {
		t.refreshStatus()
	}
}

// --- label ↔ key mapping --------------------------------------------------

func keyForLabel(label string) string {
	switch label {
	case "WireProxy":
		return "wireproxy"
	case "ByeDPI":
		return "byedpi"
	case "NoDPI":
		return "nodpi"
	}
	return "off"
}

func labelForKey(key string) string {
	switch key {
	case "wireproxy":
		return "WireProxy"
	case "byedpi":
		return "ByeDPI"
	case "nodpi":
		return "NoDPI"
	}
	return T("combined.off")
}
