package sys

import (
	"path/filepath"
	"strings"
)

// ResolveAutoPasteMethod picks the paste keystroke scheme for the target
// foreground window ("ctrl_shift_v", "ctrl_v", or "shift_insert"), matching
// tiez-clipboard's Windows auto paste rules.
func ResolveAutoPasteMethod(className, procName string) string {
	appName := strings.ToLower(strings.TrimSpace(filepath.Base(procName)))

	// mintty (Git Bash), PuTTY and ConEmu paste with Shift+Insert out of the
	// box but bind Ctrl+Shift+V only when the user turns it on, so they keep
	// Shift+Insert (tiez-clipboard #112).
	if strings.Contains(className, "ConsoleWindowClass") ||
		strings.Contains(className, "CASCADIA_HOSTING_WINDOW_CLASS") ||
		strings.Contains(appName, "windowsterminal") {
		return "ctrl_shift_v"
	}

	if strings.Contains(className, "Chrome_WidgetWin") ||
		strings.Contains(appName, "qq") ||
		strings.Contains(appName, "telegram") ||
		strings.Contains(appName, "wechat") ||
		strings.Contains(appName, "weixin") ||
		strings.Contains(appName, "txplatform") {
		return "ctrl_v"
	}

	return "shift_insert"
}
