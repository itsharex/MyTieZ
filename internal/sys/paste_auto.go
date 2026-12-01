package sys

import (
	"path/filepath"
	"strings"
)

// ResolveAutoPasteMethod picks the most compatible paste keystroke scheme for
// the target foreground process name ("ctrl_shift_v", "ctrl_v", or "shift_insert").
func ResolveAutoPasteMethod(procName string) string {
	name := strings.ToLower(strings.TrimSpace(filepath.Base(procName)))
	name = strings.TrimSuffix(name, ".exe")
	if name == "" {
		return "shift_insert"
	}

	switch name {
	// Modern terminal emulators that intercept Ctrl+V or expect Ctrl+Shift+V.
	case "windowsterminal", "wt", "openconsole", "alacritty", "wezterm-gui", "wezterm",
		"kitty", "mintty", "hyper", "tabby", "foot", "konsole", "gnome-terminal":
		return "ctrl_shift_v"

	// Browsers, chat apps, Electron / modern GUI editors, Office, and classic consoles.
	case "chrome", "msedge", "firefox", "brave", "opera", "vivaldi", "arc", "waterfox", "zen",
		"360chrome", "qqbrowser", "chromium",
		"wechat", "weixin", "wxwork", "qq", "tim", "dingtalk", "feishu", "lark",
		"slack", "discord", "telegram", "teams", "ms-teams",
		"code", "cursor", "windsurf", "trae", "antigravity", "obsidian", "notion", "typora", "figma",
		"wps", "winword", "excel", "powerpnt", "onenote",
		"cmd", "powershell", "pwsh":
		return "ctrl_v"

	default:
		return "shift_insert"
	}
}
