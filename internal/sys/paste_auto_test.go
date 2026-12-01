package sys

import "testing"

func TestResolveAutoPasteMethod(t *testing.T) {
	cases := []struct {
		proc string
		want string
	}{
		{"WindowsTerminal.exe", "ctrl_shift_v"},
		{`C:\Users\me\AppData\Local\Programs\WezTerm\wezterm-gui.exe`, "ctrl_shift_v"},
		{"alacritty.exe", "ctrl_shift_v"},
		{"chrome.exe", "ctrl_v"},
		{"WeChat.exe", "ctrl_v"},
		{"Code.exe", "ctrl_v"},
		{"pwsh.exe", "ctrl_v"},
		{"notepad.exe", "shift_insert"},
		{"", "shift_insert"},
		{"Unknown", "shift_insert"},
	}

	for _, tc := range cases {
		if got := ResolveAutoPasteMethod(tc.proc); got != tc.want {
			t.Errorf("ResolveAutoPasteMethod(%q) = %q, want %q", tc.proc, got, tc.want)
		}
	}
}
