package app

import (
	"log"
	"time"

	"mytiez/internal/sys"
	"mytiez/locales"

	"github.com/egoist/mygo"
)

func (a *clipApp) applyWinVOverride() {
	if a.settings.OverrideWinV {
		if !supportsWinVOverride() {
			a.settings.OverrideWinV = false
			return
		}
		if !mygo.App.IsReady() {
			return
		}
		if a.shortcut != "" {
			mygo.GlobalShortcut.Unregister(a.shortcut)
		}
		_, ok := sys.StartGlobalHotkeyHook(0x56, true, false, false, false, func() {
			if a.panel != nil {
				a.panel.Update(a.togglePanel)
			}
		})
		if !ok {
			a.settings.OverrideWinV = false
			a.persistSettings()
			a.registerFallbackHotkey()
			a.setStatus(locales.SettingsOverrideWinVErr())
			return
		}
		if a.tray.openItem != nil {
			a.tray.openItem.SetAccelerator("Win+V")
		}
		a.syncGlobalPlainPasteHotkey()
		a.syncSequentialPasteHotkey()
		return
	}
	sys.StopGlobalHotkeyHook()
	a.syncGlobalPlainPasteHotkey()
	a.syncSequentialPasteHotkey()
	if a.settings.Hotkey != "" {
		_ = a.switchHotkey(a.settings.Hotkey)
	}
}

func (a *clipApp) registerFallbackHotkey() {
	candidates := append([]string{a.settings.Hotkey}, defaultGlobalShortcutsForOS(currentOS)...)
	for _, s := range candidates {
		if s == "" {
			continue
		}
		if !mygo.GlobalShortcut.IsRegistered(s) {
			if err := mygo.GlobalShortcut.Register(s, a.togglePanel); err != nil {
				log.Printf("register shortcut %s: %v", s, err)
				continue
			}
		}
		a.shortcut = s
		a.settings.Hotkey = s
		if a.tray.openItem != nil {
			a.tray.openItem.SetAccelerator(s)
		}
		return
	}
}

func (a *clipApp) switchHotkey(newKey string) error {
	if newKey == "" {
		return nil
	}
	if !mygo.App.IsReady() || (supportsWinVOverride() && a.settings.OverrideWinV) {
		a.shortcut = newKey
		return nil
	}
	if newKey == a.shortcut && mygo.GlobalShortcut.IsRegistered(newKey) {
		return nil
	}
	oldKey := a.shortcut
	if oldKey != "" {
		mygo.GlobalShortcut.Unregister(oldKey)
	}
	if err := mygo.GlobalShortcut.Register(newKey, a.togglePanel); err != nil {
		if oldKey != "" && !mygo.GlobalShortcut.IsRegistered(oldKey) {
			_ = mygo.GlobalShortcut.Register(oldKey, a.togglePanel)
		}
		return err
	}
	a.shortcut = newKey
	if a.tray.openItem != nil {
		a.tray.openItem.SetAccelerator(newKey)
	}
	return nil
}

const mainTrayID = "main"

type trayHandle interface {
	SetMenu(*mygo.Menu)
	OnClick(func()) func()
	Destroy()
}

type trayState struct {
	handle    trayHandle
	openItem  *mygo.MenuItem
	pauseItem *mygo.MenuItem
}

var (
	appIsReadyFn = func() bool { return mygo.App.IsReady() }
	appQuitFn    = func() {
		if appIsReadyFn() {
			mygo.App.Quit()
		}
	}
	isDevFn   = mygo.IsDev
	newTrayFn = func(opts mygo.TrayOptions) (trayHandle, error) { return mygo.NewTray(opts) }
)

func (a *clipApp) quitApp() {
	if a.quitting {
		return
	}
	a.quitting = true
	a.closeAllStickers()
	appQuitFn()
}

func (a *clipApp) setupAppLifecycle() {
	mygo.App.OnLocaleChanged(func(string) {
		a.updateTrayMenu()
	})
	mygo.App.OnBeforeQuit(func(*mygo.QuitEvent) {
		a.quitting = true
	})
	mygo.App.OnQuitCanceled(func() {
		a.quitting = false
	})
	mygo.App.OnWillQuit(func(*mygo.QuitEvent) {
		sys.CancelGameModePaste()
		sys.StopGlobalHotkeyHook()
		if a.globalPlainShortcut != "" && mygo.App.IsReady() {
			mygo.GlobalShortcut.Unregister(a.globalPlainShortcut)
			a.globalPlainShortcut = ""
		}
		if a.seqPasteShortcut != "" && mygo.App.IsReady() {
			mygo.GlobalShortcut.Unregister(a.seqPasteShortcut)
			a.seqPasteShortcut = ""
		}
		a.stopOutsideClickWatch()
		a.stopKeyRouting()
		a.stopEdgeDocking()
		if a.resizeTimer != nil {
			a.resizeTimer.Stop()
		}
		a.stopSearchTimer()
		a.stopHeapReleaseTimer()
		a.stopIdleUnloadTimer()
		a.flushPendingSettingsPersist()
		if a.updater.timer != nil {
			a.updater.timer.Stop()
		}
		a.saveWindowSize()
		if a.stopWatch != nil {
			a.stopWatch()
		}
		if a.stopTrack != nil {
			a.stopTrack()
			a.stopTrack = nil
		}
		a.closeAllStickers()
		a.cleanupTempFiles()
		a.destroyTray()
	})
}

func (a *clipApp) syncTray() {
	if supportsHideTrayIcon() && a.settings.HideTrayIcon && !isDevFn() {
		a.destroyTray()
		return
	}
	a.ensureTray()
}

func (a *clipApp) ensureTray() {
	if a.tray.handle != nil || !appIsReadyFn() {
		return
	}
	tray, err := newTrayFn(mygo.TrayOptions{
		ID:      mainTrayID,
		Icon:    a.iconPNG,
		ToolTip: locales.TrayTooltip(),
	})
	if err != nil {
		log.Printf("create tray: %v", err)
		a.setStatus(locales.SettingsTrayCreateErr(err.Error()))
		return
	}
	a.tray.handle = tray
	a.updateTrayMenu()
	a.tray.handle.OnClick(func() {
		if time.Since(a.lastOutsideHide) < 300*time.Millisecond {
			return
		}
		a.togglePanel()
	})
}

func (a *clipApp) destroyTray() {
	if a.tray.handle != nil {
		a.tray.handle.Destroy()
		a.tray.handle = nil
	}
	a.tray.openItem = nil
	a.tray.pauseItem = nil
}

func (a *clipApp) toggleClipboardWatch() {
	a.watchPaused = !a.watchPaused
	a.updateTrayMenu()
}

func (a *clipApp) updateTrayMenu() {
	if a.tray.handle == nil {
		return
	}
	accel := a.shortcut
	if supportsWinVOverride() && a.settings.OverrideWinV {
		accel = "Win+V"
	}
	a.tray.openItem = &mygo.MenuItem{
		Label:       locales.TrayOpen(),
		Accelerator: accel,
		Click:       func(*mygo.MenuItem, *mygo.Window) { a.showPanel() },
	}
	a.tray.pauseItem = &mygo.MenuItem{
		Label:   locales.TrayPauseWatch(),
		Type:    mygo.MenuItemCheckbox,
		Checked: a.watchPaused,
		Click:   func(*mygo.MenuItem, *mygo.Window) { a.toggleClipboardWatch() },
	}
	menu := mygo.NewMenu([]*mygo.MenuItem{
		a.tray.openItem,
		a.tray.pauseItem,
		mygo.Separator(),
		{Role: mygo.RoleQuit, Label: locales.TrayQuit()},
	})
	a.tray.handle.SetMenu(menu)
}
