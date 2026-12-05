package app

import (
	"runtime"

	"mytiez/locales"
)

// currentOS defaults to runtime.GOOS and can be overridden in tests to exercise
// cross-platform guards without building on another OS.
var currentOS = runtime.GOOS

func isDarwin() bool {
	return currentOS == "darwin"
}

func supportsNoFocusMode() bool {
	return currentOS == "windows"
}

func supportsEdgeDocking() bool {
	return currentOS == "windows"
}

func supportsRestartAdmin() bool {
	return currentOS == "windows"
}

func supportsWinVOverride() bool {
	return currentOS == "windows"
}

func supportsPasteMethodChoice() bool {
	return currentOS == "windows"
}

func supportsHideTrayIcon() bool {
	return currentOS == "windows"
}

func supportsAutoUpdater() bool {
	return currentOS == "windows"
}

func hotkeyNeedModMessage() string {
	if isDarwin() {
		return locales.SettingsHotkeyNeedModMac()
	}
	return locales.SettingsHotkeyNeedMod()
}

func defaultGlobalShortcutsForOS(goos string) []string {
	if goos == "darwin" {
		return []string{"Cmd+Shift+V", "Alt+Shift+V", "Ctrl+Shift+V"}
	}
	return []string{"Alt+V", "Ctrl+Shift+V", "Alt+Shift+V"}
}

func (a *clipApp) shouldPanelAlwaysOnTop(focus bool) bool {
	// On macOS, Panel windows do not activate the app; keep them at floating
	// level so they appear above the current foreground application.
	return a.winPinned || !focus || isDarwin()
}
