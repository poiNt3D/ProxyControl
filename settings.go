package main

import (
	"fmt"
	"os"
	"strconv"
	"strings"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/dialog"
	"fyne.io/fyne/v2/widget"
)

// showServiceSettingsDialog opens a separate window with the settings
// that apply to a single service: autostart toggle, port, GitHub fork
// slug, the binary path (editable manually or via a file picker), and an
// "open folder" button.  Each service tab opens this with its own
// ServiceDef, so the dialog shows only that service's fields.  On Apply
// the port is applied to the service config (restarting if active), the
// fork slug is persisted, the binary path is validated and (if changed)
// persisted with the unit's ExecStart updated, and autostart is enabled
// or disabled.
func showServiceSettingsDialog(win fyne.Window, svc *ServiceDef, cfg *Config, onApplied func()) {
	autoCheck := widget.NewCheck(T("settings.autostart_check"), nil)
	autoCheck.SetChecked(svc.IsEnabled())

	portEntry := widget.NewEntry()
	portEntry.SetText(strconv.Itoa(svc.Port()))
	portEntry.Validator = portValidator

	repoEntry := widget.NewEntry()
	repoEntry.SetText(svc.RepoSlug())
	repoEntry.PlaceHolder = "owner/repo"

	// Binary path: editable manually (the entry) or via a file picker
	// (Browse).  Pre-filled with the currently configured path; an empty
	// value clears it (the tab then shows the install screen).  Apply
	// validates a non-empty changed path points at an existing file.
	binaryEntry := widget.NewEntry()
	binaryEntry.SetText(svc.BinaryPath())
	binaryEntry.PlaceHolder = "/usr/local/bin/" + svc.BinaryName()
	browseBtn := widget.NewButton(T("btn.browse"), func() {
		dlg := dialog.NewFileOpen(func(reader fyne.URIReadCloser, err error) {
			if err != nil || reader == nil {
				return
			}
			binaryEntry.SetText(reader.URI().Path())
			reader.Close()
		}, win)
		dlg.Resize(fyne.NewSize(800, 600))
		dlg.Show()
	})
	binaryRow := container.NewBorder(nil, nil, nil, browseBtn, binaryEntry)

	folderBtn := widget.NewButton(T("btn.open"), func() {
		svc.OpenConfigDir()
	})

	items := []*widget.FormItem{
		{Text: T("settings.autostart"), Widget: autoCheck},
		{Text: T("settings.port_proto", strings.ToUpper(svc.ProxyType())), Widget: portEntry},
		{Text: T("settings.fork"), Widget: repoEntry},
		{Text: T("settings.binary_path"), Widget: binaryRow},
		{Text: T("settings.folder"), Widget: folderBtn},
	}

	var rows []fyne.CanvasObject
	for _, item := range items {
		label := widget.NewLabel(item.Text)
		rows = append(rows, container.NewBorder(nil, nil, label, nil, item.Widget))
	}
	scroll := container.NewVScroll(container.NewVBox(rows...))

	sw := fyne.CurrentApp().NewWindow(T("settings.service_title", svc.Label))

	applyBtn := widget.NewButton(T("btn.apply"), func() {
		// Validate a changed binary path before closing the dialog: a
		// non-empty path must point at an existing file (not a
		// directory).  An empty path is allowed — it clears the binary.
		newPath := strings.TrimSpace(binaryEntry.Text)
		if newPath != strings.TrimSpace(svc.BinaryPath()) && newPath != "" {
			if info, err := os.Stat(newPath); err != nil || info.IsDir() {
				dialog.ShowError(fmt.Errorf(T("settings.binary_not_found")), win)
				return
			}
		}
		sw.Close()
		applyServiceSettings(cfg, svc, autoCheck.Checked, portEntry.Text, repoEntry.Text, newPath)
		onApplied()
	})
	cancelBtn := widget.NewButton(T("btn.cancel"), func() {
		sw.Close()
	})

	bottomBar := container.NewHBox(cancelBtn, applyBtn)
	content := container.NewBorder(nil, bottomBar, nil, nil, scroll)

	sw.SetContent(content)
	sw.Resize(fyne.NewSize(520, 340))
	sw.Show()
}

// applyServiceSettings persists the port, fork-slug and binary-path
// changes for one service, applies the port to its config files
// (restarting if active), updates the unit's ExecStart when the binary
// path changed, and enables or disables its autostart.  A non-empty
// binaryPath was already validated as an existing file by the dialog; an
// empty one clears the configured binary (the tab then shows the install
// screen).
func applyServiceSettings(cfg *Config, svc *ServiceDef, auto bool, portStr, repo, binaryPath string) {
	if port, err := strconv.Atoi(portStr); err == nil && port >= 1 && port <= 65535 {
		if port != svc.Port() {
			_ = svc.ApplyPort(port)
		}
	}
	cfg.SetRepoForService(svc.Key, strings.TrimSpace(repo))
	_ = cfg.Save()

	newPath := strings.TrimSpace(binaryPath)
	if newPath != strings.TrimSpace(svc.BinaryPath()) {
		svc.SetBinaryPath(newPath)
		// Rewrite ExecStart + daemon-reload.  No-op if the unit doesn't
		// exist yet (the Install button creates it).  Skipped for an
		// empty path — there is no binary to point at.
		if newPath != "" {
			UpdateUnitBinaryPath(svc)
		}
	}

	if auto {
		_ = svc.Enable()
	} else {
		_ = svc.Disable()
	}
}

// showGeneralSettingsDialog opens a separate window with the
// application-wide settings: the UI language selector and the
// startup binary-update check toggle.  These are not tied to any one
// service, so they live on the Combined tab.  If the language changes,
// a restart notice is shown on Apply.
func showGeneralSettingsDialog(win fyne.Window, cfg *Config, onApplied func()) {
	langs := ListAvailableLangs(LangDir())
	langNames := make([]string, len(langs))
	for i, l := range langs {
		langNames[i] = l.Name
	}
	langSelect := widget.NewSelect(langNames, nil)
	langSelect.SetSelected(LangCodeToName(langs, cfg.Language))
	if langSelect.Selected == "" && len(langNames) > 0 {
		langSelect.SetSelected(langNames[0])
	}

	checkUpdatesCheck := widget.NewCheck(T("settings.check_updates"), nil)
	checkUpdatesCheck.SetChecked(cfg.CheckUpdates)

	// Autostart for the proxycontrol background service (proxycontrol-bg.service,
	// the combined-mode SOCKS5 listener that survives GUI closure).  The state
	// is read live from systemd (is-enabled) — the same pattern as the per-service
	// autostart checkbox — so no boolean is persisted in the config file.
	bgAutoCheck := widget.NewCheck(T("settings.bg_autostart_check"), nil)
	bgAutoCheck.SetChecked(BgIsEnabled())

	items := []*widget.FormItem{
		{Text: T("settings.language"), Widget: langSelect},
		{Text: T("settings.updates"), Widget: checkUpdatesCheck},
		{Text: T("settings.bg_autostart"), Widget: bgAutoCheck},
	}

	var rows []fyne.CanvasObject
	for _, item := range items {
		label := widget.NewLabel(item.Text)
		rows = append(rows, container.NewBorder(nil, nil, label, nil, item.Widget))
	}
	scroll := container.NewVScroll(container.NewVBox(rows...))

	sw := fyne.CurrentApp().NewWindow(T("settings.title_general"))

	applyBtn := widget.NewButton(T("btn.apply"), func() {
		sw.Close()
		newLang := LangNameToCode(langs, langSelect.Selected)
		langChanged := newLang != "" && newLang != cfg.Language
		applyGeneralSettings(cfg, newLang, checkUpdatesCheck.Checked, bgAutoCheck.Checked)
		onApplied()
		if langChanged {
			dialog.ShowInformation(T("settings.restart"), T("settings.lang_changed"), win)
		}
	})
	cancelBtn := widget.NewButton(T("btn.cancel"), func() {
		sw.Close()
	})

	bottomBar := container.NewHBox(cancelBtn, applyBtn)
	content := container.NewBorder(nil, bottomBar, nil, nil, scroll)

	sw.SetContent(content)
	sw.Resize(fyne.NewSize(420, 260))
	sw.Show()
}

// applyGeneralSettings persists the language and update-check changes, and
// enables or disables the proxycontrol background service for autostart on
// login.  The autostart state is not stored in the config file — systemd
// (is-enabled) is the source of truth, matching the per-service autostart.
func applyGeneralSettings(cfg *Config, language string, checkUpdates bool, bgAutostart bool) {
	if language != "" {
		cfg.Language = language
	}
	cfg.CheckUpdates = checkUpdates
	_ = cfg.Save()
	if bgAutostart {
		_ = BgEnable()
	} else {
		_ = BgDisable()
	}
}

// portValidator validates that the entry text is a port number 1–65535.
func portValidator(s string) error {
	port, err := strconv.Atoi(s)
	if err != nil {
		return fmt.Errorf(T("settings.port_not_number"))
	}
	if port < 1 || port > 65535 {
		return fmt.Errorf(T("settings.port_range"))
	}
	return nil
}
