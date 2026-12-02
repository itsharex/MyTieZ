package sys

import "testing"

func TestResolveAutoPasteMethod(t *testing.T) {
	cases := []struct {
		className string
		proc      string
		want      string
	}{
		{"CASCADIA_HOSTING_WINDOW_CLASS", "WindowsTerminal.exe", "ctrl_shift_v"},
		{"", "WindowsTerminal.exe", "ctrl_shift_v"},
		{"ConsoleWindowClass", "cmd.exe", "ctrl_shift_v"},
		{"ConsoleWindowClass", "powershell.exe", "ctrl_shift_v"},
		{"Chrome_WidgetWin_1", "chrome.exe", "ctrl_v"},
		{"Chrome_WidgetWin_1", "Code.exe", "ctrl_v"},
		{"Chrome_WidgetWin_1", "msedge.exe", "ctrl_v"},
		{"WeChatMainWndForPC", "WeChat.exe", "ctrl_v"},
		{"Qt51514QWindowIcon", "Weixin.exe", "ctrl_v"},
		{"TXGuiFoundation", "QQ.exe", "ctrl_v"},
		{"", "TXPlatform.exe", "ctrl_v"},
		{"Qt51515QWindowIcon", "Telegram.exe", "ctrl_v"},
		// mintty / PuTTY / ConEmu keep Shift+Insert out of the box (tiez-clipboard #112).
		{"mintty", "mintty.exe", "shift_insert"},
		{"PuTTY", "putty.exe", "shift_insert"},
		{"VirtualConsoleClass", "ConEmu64.exe", "shift_insert"},
		{"Notepad", "notepad.exe", "shift_insert"},
		{"OpusApp", "WINWORD.EXE", "shift_insert"},
		{"", "", "shift_insert"},
		{"", "Unknown", "shift_insert"},
	}

	for _, tc := range cases {
		if got := ResolveAutoPasteMethod(tc.className, tc.proc); got != tc.want {
			t.Errorf("ResolveAutoPasteMethod(%q, %q) = %q, want %q", tc.className, tc.proc, got, tc.want)
		}
	}
}
