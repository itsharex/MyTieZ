package app

import (
	"errors"
	"strings"
	"testing"
	"time"

	"mytiez/locales"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
)

type fakeTray struct {
	opts      mygo.TrayOptions
	menuCount int
	onClick   func()
	destroyed int
}

func (f *fakeTray) SetMenu(*mygo.Menu) {
	f.menuCount++
}

func (f *fakeTray) OnClick(fn func()) func() {
	f.onClick = fn
	return func() { f.onClick = nil }
}

func (f *fakeTray) Destroy() {
	f.destroyed++
}

func stubTrayHooks(t *testing.T, isDev bool) *[]*fakeTray {
	t.Helper()
	var created []*fakeTray

	origReady := appIsReadyFn
	origIsDev := isDevFn
	origNewTray := newTrayFn

	appIsReadyFn = func() bool { return true }
	isDevFn = func() bool { return isDev }
	newTrayFn = func(opts mygo.TrayOptions) (trayHandle, error) {
		ft := &fakeTray{opts: opts}
		created = append(created, ft)
		return ft, nil
	}

	t.Cleanup(func() {
		appIsReadyFn = origReady
		isDevFn = origIsDev
		newTrayFn = origNewTray
	})
	return &created
}

func TestHideTrayIconToggleStartupAndReset(t *testing.T) {
	created := stubTrayHooks(t, false)
	msgs := locales.In("zh-Hans")

	st, a := newTestAppWithStore(t)
	a.shortcut = a.settings.Hotkey

	// 1. Default startup shows tray icon with stable ID and menu.
	a.syncTray()
	if len(*created) != 1 {
		t.Fatalf("expected 1 tray created on startup, got %d", len(*created))
	}
	first := (*created)[0]
	if first.opts.ID != mainTrayID {
		t.Fatalf("expected tray ID %q, got %q", mainTrayID, first.opts.ID)
	}
	if first.menuCount != 1 || first.onClick == nil || a.tray.openItem == nil {
		t.Fatalf("expected tray menu and click handler configured, menuCount=%d onClick=%v openItem=%v",
			first.menuCount, first.onClick != nil, a.tray.openItem != nil)
	}

	// Idempotent sync while visible should not recreate tray.
	a.syncTray()
	if len(*created) != 1 || first.destroyed != 0 {
		t.Fatalf("expected idempotent syncTray, created=%d destroyed=%d", len(*created), first.destroyed)
	}

	// 2. Toggle switch ON in Settings -> destroys tray, clears trayOpenItem, persists setting.
	a.showSettings = true
	a.expanded.general = true
	tt := ui.NewTester(a.view, panelWidth, panelHeight)
	tt.SetLocale("zh-Hans")
	tt.Advance(250 * time.Millisecond)

	if err := tt.Click(msgs.SettingsSwitchA11y(msgs.SettingsHideTrayIcon())); err != nil {
		t.Fatalf("click hide tray switch (enable): %v", err)
	}
	if !a.settings.HideTrayIcon {
		t.Fatalf("expected HideTrayIcon=true after enabling switch")
	}
	if a.tray.handle != nil || a.tray.openItem != nil || first.destroyed != 1 {
		t.Fatalf("expected tray destroyed and references cleared, tray=%v openItem=%v destroyed=%d",
			a.tray.handle != nil, a.tray.openItem != nil, first.destroyed)
	}
	if loaded, err := st.LoadSettings(); err != nil || !loaded.HideTrayIcon {
		t.Fatalf("expected persisted HideTrayIcon=true, err=%v cfg=%+v", err, loaded)
	}

	// Updating tray menu while hidden must be a safe no-op.
	a.updateTrayMenu()
	if a.tray.openItem != nil {
		t.Fatalf("expected tray.openItem to remain nil while tray is hidden")
	}

	// 3. Toggle switch OFF in Settings -> recreates tray with same stable ID and persists.
	if err := tt.Click(msgs.SettingsSwitchA11y(msgs.SettingsHideTrayIcon())); err != nil {
		t.Fatalf("click hide tray switch (disable): %v", err)
	}
	if a.settings.HideTrayIcon {
		t.Fatalf("expected HideTrayIcon=false after disabling switch")
	}
	if len(*created) != 2 || a.tray.handle == nil || a.tray.openItem == nil {
		t.Fatalf("expected tray recreated, created=%d tray=%v openItem=%v", len(*created), a.tray.handle != nil, a.tray.openItem != nil)
	}
	second := (*created)[1]
	if second.opts.ID != mainTrayID || second.menuCount != 1 || second.onClick == nil {
		t.Fatalf("expected recreated tray with ID %q, menu, and click handler, got %+v", mainTrayID, second)
	}
	if loaded, err := st.LoadSettings(); err != nil || loaded.HideTrayIcon {
		t.Fatalf("expected persisted HideTrayIcon=false, err=%v cfg=%+v", err, loaded)
	}

	// 4. Hide tray again, then resetSettings() -> restores HideTrayIcon=false and recreates tray.
	a.settings.HideTrayIcon = true
	a.syncTray()
	if a.tray.handle != nil || second.destroyed != 1 {
		t.Fatalf("expected second tray destroyed before reset, tray=%v destroyed=%d", a.tray.handle != nil, second.destroyed)
	}
	a.resetSettings()
	if a.settings.HideTrayIcon || a.tray.handle == nil || len(*created) != 3 {
		t.Fatalf("expected resetSettings to restore tray icon, hide=%v tray=%v created=%d",
			a.settings.HideTrayIcon, a.tray.handle != nil, len(*created))
	}
}

func TestStartupWithHideTrayIconSkipsTrayCreation(t *testing.T) {
	created := stubTrayHooks(t, false)

	_, a := newTestAppWithStore(t)
	a.settings.HideTrayIcon = true
	a.syncTray()

	if len(*created) != 0 || a.tray.handle != nil || a.tray.openItem != nil {
		t.Fatalf("expected no tray created when HideTrayIcon=true on startup, created=%d tray=%v openItem=%v",
			len(*created), a.tray.handle != nil, a.tray.openItem != nil)
	}
}

func TestHideTrayIconIgnoredInDevMode(t *testing.T) {
	created := stubTrayHooks(t, true)
	msgs := locales.In("zh-Hans")

	st, a := newTestAppWithStore(t)
	a.settings.HideTrayIcon = true
	a.syncTray()

	if len(*created) != 1 || a.tray.handle == nil || a.tray.openItem == nil {
		t.Fatalf("expected tray created in dev mode even when HideTrayIcon=true, created=%d tray=%v openItem=%v",
			len(*created), a.tray.handle != nil, a.tray.openItem != nil)
	}
	tray := (*created)[0]

	// Switching HideTrayIcon off then on in Settings still persists, while keeping tray visible in dev mode.
	a.showSettings = true
	a.expanded.general = true
	tt := ui.NewTester(a.view, panelWidth, panelHeight)
	tt.SetLocale("zh-Hans")
	tt.Advance(250 * time.Millisecond)

	if err := tt.Click(msgs.SettingsSwitchA11y(msgs.SettingsHideTrayIcon())); err != nil {
		t.Fatalf("click hide tray switch (disable in dev): %v", err)
	}
	if a.settings.HideTrayIcon {
		t.Fatalf("expected HideTrayIcon=false after clicking switch")
	}
	if err := tt.Click(msgs.SettingsSwitchA11y(msgs.SettingsHideTrayIcon())); err != nil {
		t.Fatalf("click hide tray switch (enable in dev): %v", err)
	}
	if !a.settings.HideTrayIcon {
		t.Fatalf("expected HideTrayIcon=true after clicking switch again")
	}
	if loaded, err := st.LoadSettings(); err != nil || !loaded.HideTrayIcon {
		t.Fatalf("expected HideTrayIcon=true persisted in dev mode, err=%v cfg=%+v", err, loaded)
	}
	if a.tray.handle == nil || tray.destroyed != 0 || len(*created) != 1 {
		t.Fatalf("expected tray kept alive in dev mode, tray=%v destroyed=%d created=%d",
			a.tray.handle != nil, tray.destroyed, len(*created))
	}
}

func TestEnsureTrayErrorSetsStatus(t *testing.T) {
	origReady := appIsReadyFn
	origIsDev := isDevFn
	origNewTray := newTrayFn
	appIsReadyFn = func() bool { return true }
	isDevFn = func() bool { return false }
	newTrayFn = func(mygo.TrayOptions) (trayHandle, error) {
		return nil, errors.New("shell tray unavailable")
	}
	t.Cleanup(func() {
		appIsReadyFn = origReady
		isDevFn = origIsDev
		newTrayFn = origNewTray
	})

	_, a := newTestAppWithStore(t)
	a.syncTray()
	if a.tray.handle != nil {
		t.Fatalf("expected nil tray on creation error")
	}
	if !strings.Contains(a.pendingToast, "shell tray unavailable") {
		t.Fatalf("expected tray creation error toast, got %q", a.pendingToast)
	}
}

func TestSettingsFooterQuitButtonWhenTrayHidden(t *testing.T) {
	quitCalls := 0
	origQuit := appQuitFn
	appQuitFn = func() { quitCalls++ }
	t.Cleanup(func() { appQuitFn = origQuit })

	msgs := locales.In("zh-Hans")
	_, a := newTestAppWithStore(t)
	a.showSettings = true
	tt := ui.NewTester(a.view, panelWidth, panelHeight)
	tt.SetLocale("zh-Hans")
	tt.Frame()

	// Hidden when tray icon is visible.
	if tt.HasText(msgs.SettingsQuitApp()) {
		t.Fatalf("did not expect quit button when tray icon is visible")
	}

	// Shown and searchable when HideTrayIcon is enabled.
	a.settings.HideTrayIcon = true
	a.settingsSearch.open = true
	a.settingsSearch.query = "退出"
	tt.Frame()
	if !tt.HasText(msgs.SettingsQuitApp()) {
		t.Fatalf("expected quit button searchable when HideTrayIcon=true, texts=%q", tt.Texts())
	}
	if err := tt.Click(msgs.SettingsQuitApp()); err != nil {
		t.Fatalf("click quit app button: %v", err)
	}
	if !a.quitting || quitCalls != 1 {
		t.Fatalf("expected quitApp triggered once, quitting=%v quitCalls=%d", a.quitting, quitCalls)
	}
}

func TestTrayPauseClipboardWatch(t *testing.T) {
	created := stubTrayHooks(t, false)
	_, a := newTestAppWithStore(t)
	a.syncTray()

	if len(*created) != 1 || a.tray.pauseItem == nil {
		t.Fatalf("expected tray and pause menu item created")
	}
	if a.watchPaused || a.tray.pauseItem.Checked || a.tray.pauseItem.Type != mygo.MenuItemCheckbox {
		t.Fatalf("expected initial unchecked checkbox menu item, paused=%v item=%+v", a.watchPaused, a.tray.pauseItem)
	}

	// Clicking pause item toggles watchPaused and refreshes tray menu.
	a.tray.pauseItem.Click(a.tray.pauseItem, nil)
	if !a.watchPaused || !a.tray.pauseItem.Checked || (*created)[0].menuCount != 2 {
		t.Fatalf("expected watchPaused=true and menu refreshed, paused=%v checked=%v menuCount=%d",
			a.watchPaused, a.tray.pauseItem.Checked, (*created)[0].menuCount)
	}

	// Clicking again resumes monitoring.
	a.tray.pauseItem.Click(a.tray.pauseItem, nil)
	if a.watchPaused || a.tray.pauseItem.Checked || (*created)[0].menuCount != 3 {
		t.Fatalf("expected watchPaused=false after second click, paused=%v checked=%v menuCount=%d",
			a.watchPaused, a.tray.pauseItem.Checked, (*created)[0].menuCount)
	}
}
