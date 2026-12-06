package main

import (
	"fmt"
	"image/color"
	"os"
	"strings"
	"sync"
	"time"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/canvas"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/dialog"
	"fyne.io/fyne/v2/layout"
	"fyne.io/fyne/v2/widget"
)

// Window heights for expanded / collapsed log modes.  The collapsible
// log header toggles between these so the window physically shrinks when
// the log is hidden.  The collapsed height fits status + header + buttons.
const (
	logExpandedHeight  = 480
	logCollapsedHeight = 150
)

// serviceTab holds the UI widgets for one service tab and runs the
// background refresh goroutines that keep them up to date.
//
// A tab has two modes:
//   - normal: the binary exists at the configured path → status panel,
//     log, control buttons, config dropdown.
//   - install: the binary is missing → two centered buttons ("select
//     local binary" / "download from GitHub").  Background loops are
//     not started in this mode.
type serviceTab struct {
	svc         *ServiceDef
	cfg         *Config
	win         fyne.Window
	onToggleLog func()
	onRebuild   func() // called after content is swapped (install → normal)

	// Status row: two indicators — service (left) and connection (right),
	// each a coloured canvas.Circle + a state label.  Port and autostart
	// are shown in the settings dialog, not in the status row.
	stateDot  *canvas.Circle // service: green=running, red=stopped
	stateText *widget.Label
	connDot   *canvas.Circle // connection: green=ok, red=failed
	connText  *widget.Label

	topPanel   fyne.CanvasObject // status row (reused in buildContent)
	buttonsRow fyne.CanvasObject // control buttons + config dropdown (reused)
	logLabel   *widget.Label
	logScroll  *container.Scroll
	logHeader  *widget.Button // collapsible header bar (placeholder when collapsed)

	// Inline config dropdown (right-aligned on the button row).
	configSelect   *widget.Select
	suppressConfig bool // true during programmatic SetSelected

	startBtn *widget.Button
	stopBtn  *widget.Button

	// rightSide holds the config-dropdown cluster (or nil).  It is hidden
	// when the binary is missing, since there is nothing to configure.
	rightSide fyne.CanvasObject

	content fyne.CanvasObject

	loopsRunning bool // true once the background goroutines have been started

	// networkMu prevents overlapping network checks.
	netMu   sync.Mutex
	netBusy bool
}

// newDotCell wraps a canvas.Circle in a fixed-size cell with a transparent
// 6px spacer above it.  The HBox top-aligns children, so without the spacer
// the 14px circle would sit at the top of the ~22px text row; the spacer
// (plus VBox padding ≈10px) shifts it down to align with the text.
func newDotCell(dot *canvas.Circle) fyne.CanvasObject {
	inner := container.NewGridWrap(fyne.NewSize(14, 14), dot)
	spacer := container.NewGridWrap(fyne.NewSize(14, 6),
		canvas.NewRectangle(color.Transparent))
	return container.NewVBox(spacer, inner)
}

// statusDotColor returns green for a good state (service running or
// connection ok) and red for a bad one.  Shared by both indicators so the
// service and connection dots always use the same palette.
func statusDotColor(good bool) color.Color {
	if good {
		return color.NRGBA{R: 40, G: 180, B: 40, A: 255} // green
	}
	return color.NRGBA{R: 200, G: 40, B: 40, A: 255} // red
}

// serviceStateText returns the service indicator's state word (i18n).
func serviceStateText(active bool) string {
	if active {
		return T("status.running")
	}
	return T("status.stopped")
}

// connectionStateText returns the connection indicator's state word (i18n).
func connectionStateText(ok bool) string {
	if ok {
		return T("status.ok")
	}
	return T("status.failed")
}

// newServiceTab creates the tab UI.  If the service's binary is missing
// the tab starts in install mode (two buttons); otherwise it starts in
// normal mode with the background refresh loops running.
func newServiceTab(svc *ServiceDef, cfg *Config, win fyne.Window,
	onToggleLog func(), onRebuild func()) *serviceTab {

	t := &serviceTab{
		svc:         svc,
		cfg:         cfg,
		win:         win,
		onToggleLog: onToggleLog,
		onRebuild:   onRebuild,
	}

	// Create the normal-mode widgets up front — they are cheap struct
	// allocations and are reused when the tab switches from the install
	// screen to normal mode after a binary is provided.  The binary and
	// the systemd unit are handled by separate UIs: when the binary is
	// missing the binary-install screen is shown (Select file / Download
	// from GitHub); when the binary exists the normal controls are shown,
	// and the Start/Install/Restart button there manages the systemd unit
	// only (Install when the unit is missing, Start/Restart otherwise).
	t.initNormalWidgets()
	if svc.BinaryExists() {
		t.enterNormalMode(false)
	} else {
		t.content = t.buildInstallContent()
	}

	return t
}

// initNormalWidgets builds the status panel, log panel, control buttons
// and config dropdown.  It does NOT set t.content or start loops — that
// is done by enterNormalMode so the same widgets can be reused after an
// install.
func (t *serviceTab) initNormalWidgets() {
	// --- Status row: "Service <dot> <state>  [spacer]  Connection <dot> <state>" ---
	// One row, two indicators: the service state on the left and the
	// connection state on the right, with a spacer between so they spread
	// to the window edges.  Port and autostart are omitted — they live in
	// the settings dialog now.
	t.stateDot = canvas.NewCircle(statusDotColor(false)) // red initially
	t.stateText = widget.NewLabel(T("status.stopped"))
	t.stateText.TextStyle = fyne.TextStyle{Bold: true}

	t.connDot = canvas.NewCircle(statusDotColor(false)) // red initially
	t.connText = widget.NewLabel(T("status.failed"))
	t.connText.TextStyle = fyne.TextStyle{Bold: true}

	serviceLbl := widget.NewLabel(T("status.service"))
	serviceLbl.TextStyle = fyne.TextStyle{Bold: true}
	connLbl := widget.NewLabel(T("status.connection"))
	connLbl.TextStyle = fyne.TextStyle{Bold: true}

	statusRow := container.NewHBox(
		serviceLbl,
		newDotCell(t.stateDot),
		t.stateText,
		layout.NewSpacer(),
		connLbl,
		newDotCell(t.connDot),
		t.connText,
	)

	t.topPanel = statusRow

	// --- Log panel (collapsible) ---
	t.logHeader = widget.NewButton(T("log.collapsed"), t.onToggleLog)
	t.logHeader.Importance = widget.LowImportance

	t.logLabel = widget.NewLabel("")
	t.logLabel.Wrapping = fyne.TextWrapWord
	t.logScroll = container.NewVScroll(t.logLabel)
	t.logScroll.SetMinSize(fyne.NewSize(0, 200))

	// --- Control buttons ---
	// The Start/Install/Restart button manages the systemd SERVICE UNIT
	// only — the binary is handled by the separate install screen.  When
	// the unit file is missing the button reads "Install" and creates it
	// (starting a non-existent unit would only fail); otherwise it is
	// Start or Restart depending on activity.  refreshButtonState /
	// refreshStatus keep the label in sync.
	t.startBtn = widget.NewButton(T("btn.start"), func() {
		if !t.svc.UnitExists() {
			t.installUnit()
			return
		}
		if t.svc.IsActive() {
			_ = t.svc.Restart()
			t.refreshStatus()
			return
		}
		if !t.svc.HasActiveConfig() {
			dialog.ShowInformation(
				T("config.no_config_title", t.svc.Label),
				T("config.no_config_body"),
				t.win,
			)
			return
		}
		_ = t.svc.Start()
		t.refreshStatus()
	})

	t.stopBtn = widget.NewButton(T("btn.stop"), func() {
		_ = t.svc.Stop()
		t.refreshStatus()
	})

	settingsBtn := widget.NewButton(T("btn.settings"), func() {
		// A binary-path change in the settings dialog can flip the
		// binary's presence: capture it before opening, and on Apply
		// swap the tab between the install screen and normal mode when
		// it changed.  A plain refresh suffices otherwise — and it
		// preserves the log expand state, which a full rebuild would
		// collapse.
		wasPresent := t.svc.BinaryExists()
		showServiceSettingsDialog(t.win, t.svc, t.cfg, func() {
			if t.svc.BinaryExists() != wasPresent {
				t.rebuildForBinaryState()
			} else {
				t.refreshAll()
			}
		})
	})

	leftBtns := container.NewHBox(t.startBtn, t.stopBtn, settingsBtn)

	// Right side: inline config dropdown (only for services with profiles).
	if t.svc.HasProfiles {
		t.buildConfigSelect()
		cfgLabel := widget.NewLabel(T("config.label"))
		t.rightSide = container.NewHBox(cfgLabel, t.configSelect)
	}

	if t.rightSide != nil {
		t.buttonsRow = container.NewHBox(leftBtns, layout.NewSpacer(), t.rightSide)
	} else {
		t.buttonsRow = container.NewHBox(leftBtns, layout.NewSpacer())
	}
}

// enterNormalMode builds the normal (status + log + buttons) content and
// starts the background refresh loops if they are not already running.
// logVisible controls whether the log scroll is shown.
func (t *serviceTab) enterNormalMode(logVisible bool) {
	t.content = t.buildContent(logVisible)
	if !t.logVisibleState() && logVisible {
		t.logHeader.SetText(T("log.expanded"))
	} else {
		t.logHeader.SetText(T("log.collapsed"))
	}
	t.refreshStatus()
	t.refreshLog()
	if !t.loopsRunning {
		t.loopsRunning = true
		go t.statusLoop()
		go t.logLoop()
		go t.networkLoop()
	}
}

// logVisibleState reports whether the log scroll is currently part of
// the content (expanded).  It inspects the content tree rather than a
// stored flag so it stays correct after rebuilds.
func (t *serviceTab) logVisibleState() bool {
	// After enterNormalMode/buildContent the header text tells us: "▾"
	// means expanded, "▸" means collapsed.
	return t.logHeader != nil && t.logHeader.Text == T("log.expanded")
}

// refreshButtonState shows/hides the Stop button and the config dropdown
// (t.rightSide) according to the systemd-unit state.  It runs only in
// normal mode (binary present — when the binary is missing the
// binary-install screen is shown instead, with no main controls).  When
// the unit file is missing there is no service to stop or configure, so
// both are hidden; otherwise they are shown.  The Start button LABEL
// (Install/Start/Restart) is owned by refreshStatus, which calls this
// every status-loop tick so visibility tracks the unit state live.
func (t *serviceTab) refreshButtonState() {
	if !t.svc.UnitExists() {
		t.stopBtn.Hide()
		if t.rightSide != nil {
			t.rightSide.Hide()
		}
	} else {
		t.stopBtn.Show()
		if t.rightSide != nil {
			t.rightSide.Show()
		}
	}
}

// buildConfigSelect creates the inline profile dropdown.  The callback
// applies the selected profile immediately — no separate Apply button.
func (t *serviceTab) buildConfigSelect() {
	profiles := t.svc.Profiles()
	t.configSelect = widget.NewSelect(profiles, func(selected string) {
		if t.suppressConfig {
			return
		}
		_ = t.svc.ApplyProfile(selected)
		t.refreshAll()
	})
	t.configSelect.PlaceHolder = T("config.placeholder")

	t.suppressConfig = true
	if active := t.svc.ActiveProfileName(); active != "" {
		t.configSelect.SetSelected(active)
	}
	t.suppressConfig = false
}

// Content returns the root canvas object for this tab.
func (t *serviceTab) Content() fyne.CanvasObject { return t.content }

// buildInstallContent builds the binary-installation screen shown when
// the service's binary is missing.  It offers two ways to provide the
// binary: select an existing local file, or download the latest release
// from GitHub.  This screen is responsible for the BINARY only — once a
// binary is present the tab switches to normal mode, where the
// Start/Install/Restart button handles the systemd unit separately.
func (t *serviceTab) buildInstallContent() fyne.CanvasObject {
	title := widget.NewLabel(T("install.binary_not_found", t.svc.Label))
	title.Alignment = fyne.TextAlignCenter
	title.TextStyle = fyne.TextStyle{Bold: true}

	path := widget.NewLabel(t.svc.BinaryPath())
	path.Alignment = fyne.TextAlignCenter

	selectBtn := widget.NewButton(T("btn.select_file"), t.onSelectBinary)
	downloadBtn := widget.NewButton(T("btn.download_github"), t.onDownloadBinary)

	buttons := container.NewHBox(selectBtn, downloadBtn)
	centered := container.NewHBox(layout.NewSpacer(), buttons, layout.NewSpacer())

	return container.NewVBox(title, path, centered)
}

// buildContent constructs the normal-mode root layout.  A border layout
// is always used so the button row + config dropdown stays anchored to
// the bottom of the window regardless of its size.  When the log is
// expanded the scroll fills the center; when collapsed the center is an
// empty container (the buttons still sit at the bottom, with the status
// panel at the top).
func (t *serviceTab) buildContent(includeLog bool) fyne.CanvasObject {
	topWithHeader := container.NewVBox(t.topPanel, t.logHeader)
	var center fyne.CanvasObject
	if includeLog {
		center = t.logScroll
	} else {
		center = container.NewVBox() // empty: buttons still anchor to bottom
	}
	return container.NewBorder(
		topWithHeader, // top: status + log header
		t.buttonsRow,  // bottom: control buttons + config dropdown
		nil, nil,
		center, // center: scrollable log (or empty when collapsed)
	)
}

// --- install button handlers -----------------------------------------
// The Install button (Start button relabelled when the binary is missing)
// triggers onDownloadBinary.  onSelectBinary is kept for the local-file
// install flow.

// onSelectBinary opens a file picker; the chosen path is saved to the
// config and the tab switches to normal mode.
func (t *serviceTab) onSelectBinary() {
	dlg := dialog.NewFileOpen(func(reader fyne.URIReadCloser, err error) {
		if err != nil || reader == nil {
			return
		}
		path := reader.URI().Path()
		reader.Close()

		// Validate it looks like a file (not a directory).
		if info, e := os.Stat(path); e != nil || info.IsDir() {
			dialog.ShowError(fmt.Errorf(T("install.not_a_file")), t.win)
			return
		}

		t.svc.SetBinaryPath(path)
		UpdateUnitBinaryPath(t.svc)
		t.rebuildForBinaryState()
	}, t.win)
	dlg.Resize(fyne.NewSize(800, 600))
	dlg.Show()
}

// onDownloadBinary fetches the latest GitHub release, downloads + extracts
// the binary, then asks where to install it.  Used in install mode (binary
// missing).  A progress dialog is shown during the download.
func (t *serviceTab) onDownloadBinary() {
	t.downloadWithProgress(func(tmp string) {
		t.askInstallLocation(tmp)
	})
}

// installUnit creates the systemd user unit file for this service (from
// the template, using the configured binary path) and daemon-reloads, so
// the service can then be started.  Called by the Install button when the
// binary exists but the unit file is missing.  The binary state is
// unchanged, so only the status/visibility is refreshed (the label flips
// from Install to Start and Stop + the dropdown reappear); a full content
// rebuild is not needed.  On error a dialog is shown.
func (t *serviceTab) installUnit() {
	if err := EnsureUnit(t.svc); err != nil {
		t.showError(err)
		return
	}
	t.refreshStatus()
}

// onUpdateBinary downloads the latest release and installs it over the
// existing binary (same path).  Used when an update is available.  The
// install location is inferred from the current path: /usr/local/bin →
// system-wide (sudo), anything else → user-local.
func (t *serviceTab) onUpdateBinary() {
	destPath := t.svc.BinaryPath()
	t.downloadWithProgress(func(tmp string) {
		t.doInstall(tmp, destPath)
	})
}

// downloadWithProgress shows a progress dialog, fetches the latest
// release, downloads + extracts the binary, then calls onDone with the
// temp file path (the callback owns cleanup via doInstall).  On error
// it hides the dialog and shows the error.
func (t *serviceTab) downloadWithProgress(onDone func(tmpBinary string)) {
	progress := widget.NewProgressBar()
	progress.Min = 0
	progress.Max = 1
	statusLabel := widget.NewLabel(T("install.fetching_release"))
	statusLabel.Alignment = fyne.TextAlignCenter

	content := container.NewVBox(statusLabel, progress)
	dlg := dialog.NewCustomWithoutButtons(
		T("install.downloading", t.svc.Label), content, t.win)
	dlg.Show()

	go func() {
		rel, err := t.svc.FetchLatestRelease()
		if err != nil {
			dlg.Hide()
			t.showError(err)
			return
		}
		statusLabel.SetText(T("install.downloading_tag", rel.TagName))
		tmp, err := t.svc.DownloadAndExtract(rel, func(done, total int64) {
			if total > 0 {
				progress.SetValue(float64(done) / float64(total))
			}
		})
		if err != nil {
			dlg.Hide()
			t.showError(err)
			return
		}
		dlg.Hide()
		onDone(tmp)
	}()
}

// askInstallLocation shows a dialog with two choices: user bin
// (~/.local/bin, no privilege needed) or system-wide (/usr/local/bin,
// pkexec/sudo).  After the choice, the binary is installed, the path is
// saved, the systemd unit is updated, and the tab rebuilds.
func (t *serviceTab) askInstallLocation(tmpBinary string) {
	userDir := UserBinDir()
	systemDir := SystemBinDir()

	// Declare up front so the button closures can hide the dialog.
	var dlg *dialog.CustomDialog

	userBtn := widget.NewButton(T("install.user_dir", userDir), func() {
		dlg.Hide()
		t.doInstall(tmpBinary, userDir+"/"+t.svc.BinaryName())
	})
	systemBtn := widget.NewButton(T("install.system_dir", systemDir), func() {
		dlg.Hide()
		t.doInstall(tmpBinary, systemDir+"/"+t.svc.BinaryName())
	})

	msg := widget.NewLabel(T("install.where_to_install"))
	msg.Alignment = fyne.TextAlignCenter

	content := container.NewVBox(msg, userBtn, systemBtn)
	dlg = dialog.NewCustomWithoutButtons("Установка", content, t.win)
	dlg.Show()
}

// doInstall copies the temp binary to destPath (full path including the
// file name), finalises the config + unit, and rebuilds the tab.
// systemWide is inferred from the destination path prefix
// (/usr/local/bin → privileged).  A busy dialog is shown during the
// potentially blocking privileged copy.
func (t *serviceTab) doInstall(tmpBinary, destPath string) {
	systemWide := strings.HasPrefix(destPath, SystemBinDir())

	dlg := dialog.NewCustomWithoutButtons(
		"Установка…", widget.NewLabel(T("install.copying")), t.win)
	if systemWide {
		dlg.Show() // pkexec will block; show the busy dialog
	}

	go func() {
		err := InstallBinary(tmpBinary, destPath, systemWide)
		_ = os.Remove(tmpBinary)
		if systemWide {
			dlg.Hide()
		}
		if err != nil {
			t.showError(err)
			return
		}
		t.svc.FinalizeInstall(destPath)
		t.rebuildForBinaryState()
	}()
}

// rebuildForBinaryState is called after a binary is installed (or
// removed).  It refreshes the button state (Start ↔ Install, Stop /
// config-dropdown visibility) and the status panel, then notifies the
// parent app so the AppTabs item is refreshed.  No content swap is
// needed — the normal layout is always shown.
// rebuildForBinaryState is called after a binary is installed, selected,
// or removed.  It swaps the tab between the binary-install screen (shown
// when the binary is missing) and the normal controls (shown when the
// binary exists, where the Start/Install/Restart button manages the
// systemd unit).  enterNormalMode also kicks off the status/log loops
// and refreshes the status panel.
func (t *serviceTab) rebuildForBinaryState() {
	if t.svc.BinaryExists() {
		t.enterNormalMode(false)
	} else {
		t.content = t.buildInstallContent()
	}
	if t.onRebuild != nil {
		t.onRebuild()
	}
}

// showError displays an error dialog (safe to call from a goroutine).
func (t *serviceTab) showError(err error) {
	dialog.ShowError(err, t.win)
}

// setLogVisible rebuilds the tab content with or without the log scroll
// and updates the header chevron.  The button row stays anchored to the
// bottom in both states (buildContent always uses a border layout).
func (t *serviceTab) setLogVisible(visible bool) {
	t.content = t.buildContent(visible)
	t.content.Refresh()
	if visible {
		t.logHeader.SetText(T("log.expanded"))
	} else {
		t.logHeader.SetText(T("log.collapsed"))
	}
}

// --- refresh functions (each safe to call from a goroutine) ----------------

// refreshStatus updates the status field widgets and the Start button text.
func (t *serviceTab) refreshStatus() {
	active := t.svc.IsActive()
	t.stateDot.FillColor = statusDotColor(active)
	t.stateText.SetText(serviceStateText(active))
	t.stateDot.Refresh()

	// The Start button label depends on the systemd-unit state and the
	// service activity: "Install" when the unit file is missing (the
	// binary is guaranteed present here — this runs in normal mode, and
	// the binary-install screen is shown when it isn't), "Restart" when
	// the service is running, "Start" otherwise.  refreshButtonState
	// (called next) keeps Stop + the dropdown's visibility in sync with
	// the unit state on every status-loop tick.
	if !t.svc.UnitExists() {
		t.startBtn.SetText(T("btn.install"))
	} else if active {
		t.startBtn.SetText(T("btn.restart"))
	} else {
		t.startBtn.SetText(T("btn.start"))
	}
	t.refreshButtonState()

	t.refreshConfigDropdown()
}

// refreshConfigDropdown syncs the dropdown options and selected item with
// the service's actual profile list and active profile.
func (t *serviceTab) refreshConfigDropdown() {
	if !t.svc.HasProfiles || t.configSelect == nil {
		return
	}
	profiles := t.svc.Profiles()

	changed := len(profiles) != len(t.configSelect.Options)
	if !changed {
		for i, p := range profiles {
			if t.configSelect.Options[i] != p {
				changed = true
				break
			}
		}
	}
	if changed {
		t.suppressConfig = true
		t.configSelect.Options = profiles
		t.configSelect.Refresh()
		t.suppressConfig = false
	}

	active := t.svc.ActiveProfileName()
	if active != "" && active != t.configSelect.Selected {
		t.suppressConfig = true
		t.configSelect.SetSelected(active)
		t.suppressConfig = false
	}
}

// refreshLog reads the latest log lines and scrolls to the bottom.
//
// The scroll-to-bottom is deferred by one frame. SetText updates the Label's
// Text field and queues a Refresh, but the renderer's segments — and thus
// Label.MinSize (which ScrollToBottom reads via Content.MinSize) — are not
// refreshed until the main loop lays the widget out. Scrolling immediately
// uses the *previous* text's height, so when the log grows large the bottom
// is left below the viewport and the latest lines appear cut off. Waiting one
// frame lets the layout settle so ScrollToBottom sees the current height.
// (Fyne v2.5 predates fyne.Do, so a short timer is the lightweight way to
// defer past the queued layout pass; the Scroll widget is already updated
// cross-thread by this loop, so calling it from the timer is no different.)
func (t *serviceTab) refreshLog() {
	text := t.svc.RecentLog(200)
	if text == "" {
		text = T("log.empty")
	}
	t.logLabel.SetText(text)
	time.AfterFunc(50*time.Millisecond, func() {
		t.logScroll.ScrollToBottom()
	})
}

// refreshNetwork runs the connectivity check in a goroutine and updates
// the connection indicator when done.  The connection is green only when
// the service is running AND the probe through it succeeds; stopped or
// unreachable both show red.
func (t *serviceTab) refreshNetwork() {
	t.netMu.Lock()
	if t.netBusy {
		t.netMu.Unlock()
		return
	}
	t.netBusy = true
	t.netMu.Unlock()

	go func() {
		defer func() {
			t.netMu.Lock()
			t.netBusy = false
			t.netMu.Unlock()
		}()

		if !t.svc.IsActive() {
			t.setConnection(false)
			return
		}
		t.setConnection(CheckNetwork(t.svc.Port(), t.svc.ProxyType()))
	}()
}

// setConnection updates the connection indicator: green "OK" when the
// probe succeeded, red "Failed" otherwise (also used when the service is
// stopped).
func (t *serviceTab) setConnection(ok bool) {
	t.connDot.FillColor = statusDotColor(ok)
	t.connText.SetText(connectionStateText(ok))
	t.connDot.Refresh()
}

// --- background loops ------------------------------------------------------

func (t *serviceTab) statusLoop() {
	tk := time.NewTicker(2 * time.Second)
	defer tk.Stop()
	for range tk.C {
		t.refreshStatus()
	}
}

func (t *serviceTab) logLoop() {
	tk := time.NewTicker(3 * time.Second)
	defer tk.Stop()
	for range tk.C {
		t.refreshLog()
	}
}

func (t *serviceTab) networkLoop() {
	time.Sleep(1 * time.Second)
	t.refreshNetwork()
	tk := time.NewTicker(10 * time.Second)
	defer tk.Stop()
	for range tk.C {
		t.refreshNetwork()
	}
}

// refreshAll forces an immediate refresh of status, log, and network.
func (t *serviceTab) refreshAll() {
	t.refreshStatus()
	t.refreshLog()
	t.refreshNetwork()
}
