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
		if a.hotkeys.toggle != "" {
			mygo.GlobalShortcut.Unregister(a.hotkeys.toggle)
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
		a.syncQuickPasteHotkeys()
		return
	}
	sys.StopGlobalHotkeyHook()
	a.syncGlobalPlainPasteHotkey()
	a.syncSequentialPasteHotkey()
	a.syncQuickPasteHotkeys()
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
		a.hotkeys.toggle = s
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
		a.hotkeys.toggle = newKey
		return nil
	}
	if newKey == a.hotkeys.toggle && mygo.GlobalShortcut.IsRegistered(newKey) {
		return nil
	}
	oldKey := a.hotkeys.toggle
	if oldKey != "" {
		mygo.GlobalShortcut.Unregister(oldKey)
	}
	if err := mygo.GlobalShortcut.Register(newKey, a.togglePanel); err != nil {
		if oldKey != "" && !mygo.GlobalShortcut.IsRegistered(oldKey) {
			_ = mygo.GlobalShortcut.Register(oldKey, a.togglePanel)
		}
		return err
	}
	a.hotkeys.toggle = newKey
	if a.tray.openItem != nil {
		a.tray.openItem.SetAccelerator(newKey)
	}
	return nil
}

const mainTrayID = "main"

type trayHandle interface {
	SetMenu(*mygo.Menu)
	PopUpMenu()
	OnClick(func()) func()
	OnRightClick(func()) func()
	Destroy()
}

type trayState struct {
	handle    trayHandle
	menu      *mygo.Menu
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
		a.stopLanSync()
		sys.CancelGameModePaste()
		sys.StopGlobalHotkeyHook()
		if a.hotkeys.plainPaste != "" && mygo.App.IsReady() {
			mygo.GlobalShortcut.Unregister(a.hotkeys.plainPaste)
			a.hotkeys.plainPaste = ""
		}
		if a.hotkeys.seqPaste != "" && mygo.App.IsReady() {
			mygo.GlobalShortcut.Unregister(a.hotkeys.seqPaste)
			a.hotkeys.seqPaste = ""
		}
		a.unregisterQuickPasteHotkeys()
		a.stopOutsideClickWatch()
		a.stopKeyRouting()
		a.stopEdgeDocking()
		if a.panelWin.resizeTimer != nil {
			a.panelWin.resizeTimer.Stop()
		}
		a.stopSearchTimer()
		a.stopHeapReleaseTimer()
		a.stopIdleUnloadTimer()
		a.flushPendingSettingsPersist()
		if a.updater.timer != nil {
			a.updater.timer.Stop()
		}
		a.saveWindowSize()
		if a.clipWatch.stop != nil {
			a.clipWatch.stop()
		}
		if a.uiScale.stopDisplays != nil {
			a.uiScale.stopDisplays()
			a.uiScale.stopDisplays = nil
		}
		if a.panelWin.stopTrack != nil {
			a.panelWin.stopTrack()
			a.panelWin.stopTrack = nil
		}
		a.closeAllStickers()
		a.discardClearUndo()
		a.cleanupTempFiles()
		a.destroyTray()
		a.stopMemDebugServer()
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
		if time.Since(a.panelWin.lastOutsideHide) < 300*time.Millisecond {
			return
		}
		a.togglePanel()
	})
	if usesTrayPopupOnRightClick() {
		a.tray.handle.OnRightClick(a.popupTrayMenu)
	}
}

func (a *clipApp) popupTrayMenu() {
	h := a.tray.handle
	menu := a.tray.menu
	if h == nil || menu == nil {
		return
	}
	// Attach the menu only for this right-click popup so primary clicks keep
	// toggling the panel on macOS.
	h.SetMenu(menu)
	defer func() {
		if a.tray.handle == h {
			h.SetMenu(nil)
		}
	}()
	h.PopUpMenu()
}

func (a *clipApp) destroyTray() {
	if a.tray.handle != nil {
		a.tray.handle.Destroy()
		a.tray.handle = nil
	}
	a.tray.menu = nil
	a.tray.openItem = nil
	a.tray.pauseItem = nil
}

func (a *clipApp) toggleClipboardWatch() {
	a.clipWatch.paused = !a.clipWatch.paused
	a.updateTrayMenu()
}

func (a *clipApp) updateTrayMenu() {
	if a.tray.handle == nil {
		return
	}
	accel := a.hotkeys.toggle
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
		Checked: a.clipWatch.paused,
		Click:   func(*mygo.MenuItem, *mygo.Window) { a.toggleClipboardWatch() },
	}
	menu := mygo.NewMenu([]*mygo.MenuItem{
		a.tray.openItem,
		a.tray.pauseItem,
		mygo.Separator(),
		{Role: mygo.RoleQuit, Label: locales.TrayQuit()},
	})
	a.tray.menu = menu
	if usesTrayPopupOnRightClick() {
		a.tray.handle.SetMenu(nil)
		return
	}
	a.tray.handle.SetMenu(menu)
}
