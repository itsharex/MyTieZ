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
	opts         mygo.TrayOptions
	menuCount    int
	lastMenu     *mygo.Menu
	popUpCount   int
	popUpMenus   []*mygo.Menu
	onPopUp      func()
	onClick      func()
	onRightClick func()
	destroyed    int
}

func (f *fakeTray) SetMenu(m *mygo.Menu) {
	f.menuCount++
	f.lastMenu = m
}

func (f *fakeTray) PopUpMenu() {
	f.popUpCount++
	f.popUpMenus = append(f.popUpMenus, f.lastMenu)
	if f.onPopUp != nil {
		f.onPopUp()
	}
}

func (f *fakeTray) OnClick(fn func()) func() {
	f.onClick = fn
	return func() { f.onClick = nil }
}

func (f *fakeTray) OnRightClick(fn func()) func() {
	f.onRightClick = fn
	return func() { f.onRightClick = nil }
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
	withCurrentOS(t, "windows")
	created := stubTrayHooks(t, false)
	msgs := locales.In("zh-Hans")

	st, a := newTestAppWithStore(t)
	a.hotkeys.toggle = a.settings.Hotkey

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
	a.settingsPage.open = true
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
	withCurrentOS(t, "windows")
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
	withCurrentOS(t, "windows")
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
	a.settingsPage.open = true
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
	if !strings.Contains(a.toast.message, "shell tray unavailable") {
		t.Fatalf("expected tray creation error toast, got %q", a.toast.message)
	}
}

func TestSettingsFooterQuitButtonWhenTrayHidden(t *testing.T) {
	withCurrentOS(t, "windows")
	quitCalls := 0
	origQuit := appQuitFn
	appQuitFn = func() { quitCalls++ }
	t.Cleanup(func() { appQuitFn = origQuit })

	msgs := locales.In("zh-Hans")
	_, a := newTestAppWithStore(t)
	a.settingsPage.open = true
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
	withCurrentOS(t, "windows")
	created := stubTrayHooks(t, false)
	_, a := newTestAppWithStore(t)
	a.syncTray()

	if len(*created) != 1 || a.tray.pauseItem == nil {
		t.Fatalf("expected tray and pause menu item created")
	}
	if a.clipWatch.paused || a.tray.pauseItem.Checked || a.tray.pauseItem.Type != mygo.MenuItemCheckbox {
		t.Fatalf("expected initial unchecked checkbox menu item, paused=%v item=%+v", a.clipWatch.paused, a.tray.pauseItem)
	}

	// Clicking pause item toggles clipWatch.paused and refreshes tray menu.
	a.tray.pauseItem.Click(a.tray.pauseItem, nil)
	if !a.clipWatch.paused || !a.tray.pauseItem.Checked || (*created)[0].menuCount != 2 {
		t.Fatalf("expected clipWatch.paused=true and menu refreshed, paused=%v checked=%v menuCount=%d",
			a.clipWatch.paused, a.tray.pauseItem.Checked, (*created)[0].menuCount)
	}

	// Clicking again resumes monitoring.
	a.tray.pauseItem.Click(a.tray.pauseItem, nil)
	if a.clipWatch.paused || a.tray.pauseItem.Checked || (*created)[0].menuCount != 3 {
		t.Fatalf("expected clipWatch.paused=false after second click, paused=%v checked=%v menuCount=%d",
			a.clipWatch.paused, a.tray.pauseItem.Checked, (*created)[0].menuCount)
	}
}

func TestDarwinTrayLeftClickAndRightClickPopupMenu(t *testing.T) {
	withCurrentOS(t, "darwin")
	created := stubTrayHooks(t, false)
	_, a := newTestAppWithStore(t)
	a.syncTray()

	if len(*created) != 1 {
		t.Fatalf("expected 1 tray created, got %d", len(*created))
	}
	ft := (*created)[0]
	if ft.onClick == nil || ft.onRightClick == nil {
		t.Fatalf("expected both OnClick and OnRightClick registered on darwin, onClick=%v onRightClick=%v",
			ft.onClick != nil, ft.onRightClick != nil)
	}
	if ft.lastMenu != nil {
		t.Fatalf("expected no persistent menu attached on darwin so left-clicks reach OnClick")
	}
	if a.tray.menu == nil {
		t.Fatalf("expected tray menu retained in app state for right-click popup")
	}

	// Right-click transiently attaches the menu, pops it up, then clears it back to nil.
	initialMenu := a.tray.menu
	ft.onRightClick()
	if ft.popUpCount != 1 || len(ft.popUpMenus) != 1 || ft.popUpMenus[0] != initialMenu {
		t.Fatalf("expected PopUpMenu called with current menu, count=%d menus=%v", ft.popUpCount, ft.popUpMenus)
	}
	if ft.lastMenu != nil {
		t.Fatalf("expected menu detached after right-click popup so subsequent left-clicks still work")
	}

	// Toggling watch pause rebuilds the stored menu without persistently attaching it.
	a.tray.pauseItem.Click(a.tray.pauseItem, nil)
	if !a.clipWatch.paused || !a.tray.pauseItem.Checked || ft.lastMenu != nil || a.tray.menu == initialMenu {
		t.Fatalf("expected updated menu kept detached on darwin, paused=%v lastMenu=%v", a.clipWatch.paused, ft.lastMenu != nil)
	}
	updatedMenu := a.tray.menu
	ft.onRightClick()
	if ft.popUpCount != 2 || ft.popUpMenus[1] != updatedMenu || ft.lastMenu != nil {
		t.Fatalf("expected second right-click to pop up updated menu and detach afterward")
	}

	// Destroying the tray inside a popup action must not call SetMenu(nil) on the destroyed handle.
	ft.onPopUp = func() {
		a.destroyTray()
	}
	menuCallsBefore := ft.menuCount
	ft.onRightClick()
	if ft.destroyed != 1 || a.tray.handle != nil || a.tray.menu != nil {
		t.Fatalf("expected tray destroyed cleanly during popup, destroyed=%d handle=%v menu=%v",
			ft.destroyed, a.tray.handle != nil, a.tray.menu != nil)
	}
	if ft.menuCount != menuCallsBefore+1 {
		t.Fatalf("expected SetMenu called only once (attach) when tray destroyed mid-popup, got +%d",
			ft.menuCount-menuCallsBefore)
	}
}

func TestPanelCornerRadiusMatchesMacOSWindowStyle(t *testing.T) {
	if panelCornerRadius != 12 {
		t.Fatalf("panelCornerRadius = %d, want 12", panelCornerRadius)
	}
}
