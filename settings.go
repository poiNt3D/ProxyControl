package main

import (
	"fmt"
	"strconv"
	"strings"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/dialog"
	"fyne.io/fyne/v2/widget"
)

// showServiceSettingsDialog opens a separate window with the settings
// that apply to a single service: autostart toggle, port, GitHub fork
// slug, and an "open folder" button.  Each service tab opens this with
// its own ServiceDef, so the dialog shows only that service's fields.
// On Apply the port is applied to the service config (restarting if
// active), the fork slug is persisted, and autostart is enabled or
// disabled.
func showServiceSettingsDialog(win fyne.Window, svc *ServiceDef, cfg *Config, onApplied func()) {
	autoCheck := widget.NewCheck(T("settings.autostart_check"), nil)
	autoCheck.SetChecked(svc.IsEnabled())

	portEntry := widget.NewEntry()
	portEntry.SetText(strconv.Itoa(svc.Port()))
	portEntry.Validator = portValidator

	repoEntry := widget.NewEntry()
	repoEntry.SetText(svc.RepoSlug())
	repoEntry.PlaceHolder = "owner/repo"

	folderBtn := widget.NewButton(T("btn.open"), func() {
		svc.OpenConfigDir()
	})

	items := []*widget.FormItem{
		{Text: T("settings.autostart"), Widget: autoCheck},
		{Text: T("settings.port_proto", strings.ToUpper(svc.ProxyType())), Widget: portEntry},
		{Text: T("settings.fork"), Widget: repoEntry},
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
		sw.Close()
		applyServiceSettings(cfg, svc, autoCheck.Checked, portEntry.Text, repoEntry.Text)
		onApplied()
	})
	cancelBtn := widget.NewButton(T("btn.cancel"), func() {
		sw.Close()
	})

	bottomBar := container.NewHBox(cancelBtn, applyBtn)
	content := container.NewBorder(nil, bottomBar, nil, nil, scroll)

	sw.SetContent(content)
	sw.Resize(fyne.NewSize(480, 300))
	sw.Show()
}

// applyServiceSettings persists the port and fork-slug changes for one
// service, applies the port to its config files (restarting if active),
// and enables or disables its autostart.
func applyServiceSettings(cfg *Config, svc *ServiceDef, auto bool, portStr, repo string) {
	if port, err := strconv.Atoi(portStr); err == nil && port >= 1 && port <= 65535 {
		if port != svc.Port() {
			_ = svc.ApplyPort(port)
		}
	}
	cfg.SetRepoForService(svc.Key, strings.TrimSpace(repo))
	_ = cfg.Save()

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

	items := []*widget.FormItem{
		{Text: T("settings.language"), Widget: langSelect},
		{Text: T("settings.updates"), Widget: checkUpdatesCheck},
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
		applyGeneralSettings(cfg, newLang, checkUpdatesCheck.Checked)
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
	sw.Resize(fyne.NewSize(420, 220))
	sw.Show()
}

// applyGeneralSettings persists the language and update-check changes.
func applyGeneralSettings(cfg *Config, language string, checkUpdates bool) {
	if language != "" {
		cfg.Language = language
	}
	cfg.CheckUpdates = checkUpdates
	_ = cfg.Save()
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
