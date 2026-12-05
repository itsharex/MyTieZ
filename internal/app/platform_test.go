package app

import (
	"slices"
	"testing"
	"time"

	"mytiez/internal/store"
	"mytiez/locales"

	"github.com/egoist/mygo/ui"
)

func withCurrentOS(t *testing.T, goos string) {
	t.Helper()
	prev := currentOS
	currentOS = goos
	t.Cleanup(func() {
		currentOS = prev
	})
}

func TestPlatformDefaultsAndHelpersForDarwin(t *testing.T) {
	withCurrentOS(t, "darwin")

	if !isDarwin() {
		t.Fatal("expected isDarwin() to be true")
	}
	if supportsNoFocusMode() || supportsEdgeDocking() || supportsRestartAdmin() || supportsWinVOverride() || supportsPasteMethodChoice() || supportsHideTrayIcon() || supportsAutoUpdater() {
		t.Fatal("expected Windows-only feature capabilities to be false on darwin")
	}
	if got := hotkeyNeedModMessage(); got != locales.SettingsHotkeyNeedModMac() {
		t.Fatalf("darwin hotkeyNeedModMessage = %q, want %q", got, locales.SettingsHotkeyNeedModMac())
	}

	shortcuts := defaultGlobalShortcutsForOS("darwin")
	if len(shortcuts) == 0 || shortcuts[0] != "Cmd+Shift+V" {
		t.Fatalf("unexpected darwin default shortcuts: %v", shortcuts)
	}

	if got := modifierPartsForOS("darwin", ui.Super|ui.Shift); !slices.Equal(got, []string{"Shift", "Cmd"}) {
		t.Fatalf("darwin modifierParts = %v, want [Shift Cmd]", got)
	}
	if got := modifierPartsForOS("windows", ui.Super|ui.Shift); !slices.Equal(got, []string{"Shift", "Win"}) {
		t.Fatalf("windows modifierParts = %v, want [Shift Win]", got)
	}

	cmd, args := buildLaunchCommand("darwin", "/Applications/TextEdit.app", "/tmp/note.txt", true)
	if cmd != "open" || !slices.Equal(args, []string{"-a", "/Applications/TextEdit.app", "/tmp/note.txt"}) {
		t.Fatalf("darwin launch command = (%q, %v)", cmd, args)
	}

	msgs := locales.In("zh-Hans")
	if got, want := fmtDefaultFontLabel(msgs), msgs.SettingsFontDefault()+" ("+msgs.SettingsFontSystem()+")"; got != want {
		t.Fatalf("darwin default font label = %q, want %q", got, want)
	}

	app := &clipApp{}
	if !app.shouldPanelAlwaysOnTop(true) {
		t.Fatal("expected darwin panel to stay always-on-top even when focused and unpinned")
	}
	withCurrentOS(t, "windows")
	if !supportsHideTrayIcon() || !supportsAutoUpdater() {
		t.Fatal("expected hideTrayIcon and autoUpdater supported on windows")
	}
	if got := hotkeyNeedModMessage(); got != locales.SettingsHotkeyNeedMod() {
		t.Fatalf("windows hotkeyNeedModMessage = %q, want %q", got, locales.SettingsHotkeyNeedMod())
	}
	if app.shouldPanelAlwaysOnTop(true) {
		t.Fatal("expected windows focused unpinned panel not to force always-on-top")
	}
	if !app.shouldPanelAlwaysOnTop(false) {
		t.Fatal("expected windows unfocused panel to stay always-on-top")
	}
}

func TestDarwinUnsupportedFeatureGuardsSilent(t *testing.T) {
	withCurrentOS(t, "darwin")
	prevElev := elevatedAutoStartSupportedFn
	elevatedAutoStartSupportedFn = func() bool { return false }
	t.Cleanup(func() { elevatedAutoStartSupportedFn = prevElev })

	a := &clipApp{
		settings: store.Settings{
			PasteMethod: "ctrl_v",
		},
	}

	// 1. Restart as admin
	a.pendingToast = ""
	a.restartAsAdmin(locales.Messages{})
	if a.restartingAdmin || a.pendingToast != "" {
		t.Fatalf("restartAsAdmin: restartingAdmin=%v toast=%q want empty", a.restartingAdmin, a.pendingToast)
	}

	// 2. Elevated autostart
	a.pendingToast = ""
	a.setAutoStartMode("admin")
	if a.settings.ElevatedAutoStart || a.pendingToast != "" {
		t.Fatalf("setAutoStartMode(admin): elevated=%v toast=%q want empty", a.settings.ElevatedAutoStart, a.pendingToast)
	}

	// 3. No-focus mode
	a.pendingToast = ""
	a.applyNoFocusMode(true)
	if a.settings.NoFocusMode || a.pendingToast != "" {
		t.Fatalf("applyNoFocusMode(true): noFocus=%v toast=%q want empty", a.settings.NoFocusMode, a.pendingToast)
	}

	// 4. Win+V override
	a.pendingToast = ""
	a.settings.OverrideWinV = true
	a.applyWinVOverride()
	if a.settings.OverrideWinV || a.pendingToast != "" {
		t.Fatalf("applyWinVOverride: override=%v toast=%q want empty", a.settings.OverrideWinV, a.pendingToast)
	}

	// 5. Paste method choice (non-ctrl_v silently ignored, ctrl_v allowed)
	for _, method := range []string{"auto", "shift_insert", "game_mode"} {
		a.pendingToast = ""
		a.setPasteMethod(method)
		if a.settings.PasteMethod != "ctrl_v" || a.pendingToast != "" {
			t.Fatalf("setPasteMethod(%q): method=%q toast=%q want empty", method, a.settings.PasteMethod, a.pendingToast)
		}
	}
	a.pendingToast = ""
	a.setPasteMethod("ctrl_v")
	if a.settings.PasteMethod != "ctrl_v" || a.pendingToast != "" {
		t.Fatalf("setPasteMethod(ctrl_v): method=%q toast=%q", a.settings.PasteMethod, a.pendingToast)
	}
}

func TestDarwinSettingsUIHiddenItemsAndAdaptedOptions(t *testing.T) {
	withCurrentOS(t, "darwin")
	prevElev := elevatedAutoStartSupportedFn
	elevatedAutoStartSupportedFn = func() bool { return false }
	t.Cleanup(func() { elevatedAutoStartSupportedFn = prevElev })

	created := stubTrayHooks(t, false)
	msgs := locales.In("zh-Hans")

	st, a := newTestAppWithStore(t)
	a.settings.HideTrayIcon = true // Even if imported from Windows backup, macOS keeps tray visible.
	a.settings.DeleteAfterPaste = true
	for _, txt := range []string{"first item", "second item", "third item"} {
		if _, err := st.SaveText(txt, store.SaveOptions{Deduplicate: false}); err != nil {
			t.Fatal(err)
		}
	}
	a.reload()
	a.syncTray()
	if len(*created) != 1 || a.tray.handle == nil {
		t.Fatalf("expected tray created on darwin even when HideTrayIcon=true, created=%d", len(*created))
	}

	a.showSettings = true
	a.expanded.general = true
	a.expanded.window = true
	a.expanded.shortcuts = true
	a.expanded.clipboard = true
	a.expanded.privacy = true
	a.settings.CopyRulesEnabled = true
	a.expanded.copyRulesApps = true

	tt := ui.NewTester(a.view, 720, panelHeight)
	tt.SetLocale("zh-Hans")

	// 1. General group on darwin: shows autostart switch (no admin mode), hides HideTrayIcon and RestartAdmin.
	if !tt.HasText(msgs.SettingsAutostart()) {
		t.Fatalf("expected darwin autostart row, texts=%q", tt.Texts())
	}
	if tt.HasText(msgs.SettingsAutostartAdmin()) || tt.HasText(msgs.SettingsAutostartStandard()) {
		t.Fatalf("did not expect Windows 3-way autostart options on darwin, texts=%q", tt.Texts())
	}
	for _, forbidden := range []string{
		msgs.SettingsHideTrayIcon(),
		msgs.SettingsRestartAdmin(),
	} {
		if tt.HasText(forbidden) {
			t.Fatalf("did not expect Windows-only general setting %q on darwin", forbidden)
		}
	}

	// 2. Window group on darwin: hides EdgeDocking and NoFocusMode.
	if err := tt.Click(msgs.SettingsGroupWindow()); err != nil {
		t.Fatalf("click window nav: %v", err)
	}
	for _, forbidden := range []string{
		msgs.SettingsEdgeDocking(),
		msgs.SettingsNoFocusMode(),
	} {
		if tt.HasText(forbidden) {
			t.Fatalf("did not expect Windows-only window setting %q on darwin", forbidden)
		}
	}
	if !tt.HasText(msgs.SettingsAutoHide()) {
		t.Fatalf("expected AutoHide setting visible on darwin")
	}

	// 3. Shortcuts group on darwin: hides Win+V override, adapts QuickPaste to Option/Cmd/Ctrl.
	if err := tt.Click(msgs.SettingsGroupShortcuts()); err != nil {
		t.Fatalf("click shortcuts nav: %v", err)
	}
	if tt.HasText(msgs.SettingsOverrideWinV()) {
		t.Fatalf("did not expect Win+V override on darwin")
	}
	for _, want := range []string{"Option+1~9", "Cmd+1~9", "Ctrl+1~9"} {
		if !tt.HasText(want) {
			t.Fatalf("expected quick paste option %q on darwin, texts=%q", want, tt.Texts())
		}
	}
	if err := tt.Click(msgs.SettingsQuickPasteCmdA11y()); err != nil {
		t.Fatalf("click Cmd+1~9 option: %v", err)
	}
	if a.settings.QuickPasteModifier != "cmd" {
		t.Fatalf("expected QuickPasteModifier=cmd, got %q", a.settings.QuickPasteModifier)
	}

	// 4. Clipboard group on darwin: hides PasteMethod selector.
	if err := tt.Click(msgs.SettingsGroupClipboard()); err != nil {
		t.Fatalf("click clipboard nav: %v", err)
	}
	if tt.HasText(msgs.SettingsPasteMethod()) {
		t.Fatalf("did not expect PasteMethod on darwin")
	}

	// 5. About pane on darwin: hides CheckUpdate and QuitApp button.
	if err := tt.Click(msgs.SettingsGroupAbout()); err != nil {
		t.Fatalf("click about nav: %v", err)
	}
	if tt.HasText(msgs.SettingsCheckUpdate()) || tt.HasText(msgs.SettingsQuitApp()) {
		t.Fatalf("did not expect CheckUpdate or QuitApp button on darwin, texts=%q", tt.Texts())
	}

	// 6. Search should match macOS autostart desc, and never surface hidden Windows items or Windows-only registry/admin keywords.
	a.settingsSearch.open = true
	a.settingsSearch.query = "登录 macOS"
	tt.Frame()
	if !tt.HasText(msgs.SettingsAutostart()) {
		t.Fatalf("expected search for macOS autostart desc to match autostart row, texts=%q", tt.Texts())
	}
	for _, q := range []string{"管理员", "Win+V", "贴边", "粘贴方案", "检查更新", "注册表", "托盘"} {
		a.settingsSearch.query = q
		tt.Frame()
		if !tt.HasText(msgs.SettingsSearchEmpty()) {
			t.Fatalf("search %q on darwin should yield empty state, got texts=%q", q, tt.Texts())
		}
	}
	a.settingsSearch.open = false
	a.settingsSearch.query = ""

	// 7. Copy rules placeholder & password manager presets omit .exe on darwin.
	if got := copyAppInputPlaceholder(msgs); got != msgs.SettingsCopyAppInputPlaceholderMac() {
		t.Fatalf("darwin copyAppInputPlaceholder = %q, want %q", got, msgs.SettingsCopyAppInputPlaceholderMac())
	}
	if apps := commonPasswordManagerAppsForOS("darwin"); !slices.Equal(apps, []string{"KeePassXC", "1Password", "Bitwarden", "Passwords"}) {
		t.Fatalf("unexpected darwin password manager apps: %v", apps)
	}

	// 8. Cmd+2 quick paste works on darwin.
	a.closeSettings()
	tt.SetSize(panelWidth, panelHeight)
	tt.Advance(250 * time.Millisecond)
	secondText := a.items[1].Text
	tt.Key(ui.Super, ui.Key2)
	if tt.HasText(secondText) {
		t.Fatalf("expected second item %q deleted after Cmd+2 quick paste on darwin", secondText)
	}
}

func TestFilterSettingsGroupsDropsHiddenEntriesAndEmptyGroups(t *testing.T) {
	groups := []settingGroupDef{
		{
			key: "all-hidden",
			entries: []settingEntry{
				{hidden: true},
				{hidden: true},
			},
		},
		{
			key: "mixed",
			entries: []settingEntry{
				{hidden: true},
				{hidden: false},
			},
		},
	}
	got := filterSettingsGroups(groups)
	if len(got) != 1 || got[0].key != "mixed" || len(got[0].entries) != 1 {
		t.Fatalf("unexpected filtered groups: %+v", got)
	}
}

func TestDarwinFontPickerAliasesSearchAndOrdering(t *testing.T) {
	withCurrentOS(t, "darwin")
	prevFonts := fontFamiliesFn
	prevLoc := localizedFontNamesFn
	fontFamiliesFn = func() []ui.FontFamily {
		return []ui.FontFamily{
			{Name: ".SF NS"},
			{Name: "@SimSun"},
			{Name: "Arial"},
			{Name: "Menlo", Monospaced: true},
			{Name: "Source Han Sans SC"},
			{Name: "Hiragino Sans GB"},
			{Name: "PingFang SC"},
		}
	}
	locCalls := 0
	localizedFontNamesFn = func(families []string) map[string]string {
		locCalls++
		return map[string]string{
			"PingFang SC":        "苹方-简",
			"Hiragino Sans GB":   "冬青黑体简体中文",
			"Source Han Sans SC": "思源黑体 SC",
		}
	}
	t.Cleanup(func() {
		fontFamiliesFn = prevFonts
		localizedFontNamesFn = prevLoc
	})

	st, a := newTestAppWithStore(t)
	a.showSettings = true
	a.settingsWide.activeKey = "appearance"
	a.expanded.appearance = true
	a.expanded.fontPicker = true

	tt := ui.NewTester(a.view, 720, panelHeight)
	tt.SetLocale("zh-Hans")
	tt.Frame()
	tt.Wheel(500, panelHeight/2, 0, 500)
	tt.Advance(250 * time.Millisecond)

	// 1. Hidden dot/vertical fonts skipped; macOS preferred fonts ordered ahead of Arial.
	gotNames := make([]string, len(a.fontPicker.fonts))
	for i, f := range a.fontPicker.fonts {
		gotNames[i] = f.Name
	}
	wantNames := []string{"PingFang SC", "Hiragino Sans GB", "Menlo", "Source Han Sans SC", "Arial"}
	if !slices.Equal(gotNames, wantNames) {
		t.Fatalf("darwin ordered fonts = %v, want %v", gotNames, wantNames)
	}
	if locCalls != 1 {
		t.Fatalf("expected localizedFontNamesFn called once and cached, got %d", locCalls)
	}

	// 2. Default label and runtime-resolved localized display names (including 3rd-party fonts) work on zh-Hans.
	msgs := locales.In("zh-Hans")
	wantDefault := msgs.SettingsFontDefault() + " (" + msgs.SettingsFontSystem() + ")"
	if !tt.HasText(wantDefault) {
		t.Fatalf("expected %q in font picker, texts=%q", wantDefault, tt.Texts())
	}
	if !tt.HasText("苹方-简 (PingFang SC)") || !tt.HasText("思源黑体 SC (Source Han Sans SC)") {
		t.Fatalf("expected runtime localized font labels in font picker, texts=%q", tt.Texts())
	}

	// 3. Searching Chinese alias or pinyin matches PingFang SC and persists raw family name.
	a.fontPicker.query = "思源"
	tt.Frame()
	if !tt.HasText("思源黑体 SC (Source Han Sans SC)") || tt.HasText("Arial") {
		t.Fatalf("expected Source Han Sans matched and Arial filtered out, texts=%q", tt.Texts())
	}
	a.fontPicker.query = "pf"
	tt.Frame()
	if !tt.HasText("苹方-简 (PingFang SC)") {
		t.Fatalf("expected pinyin initials 'pf' to match PingFang SC, texts=%q", tt.Texts())
	}
	if err := tt.Click("苹方-简 (PingFang SC)"); err != nil {
		t.Fatalf("click localized PingFang row: %v", err)
	}
	if a.settings.FontFamily != "PingFang SC" {
		t.Fatalf("expected persisted raw family 'PingFang SC', got %q", a.settings.FontFamily)
	}
	if loaded, err := st.LoadSettings(); err != nil || loaded.FontFamily != "PingFang SC" {
		t.Fatalf("expected stored FontFamily='PingFang SC', got %q err=%v", loaded.FontFamily, err)
	}

	// 4. Searching "microsoft" on darwin should not surface default option.
	a.fontPicker.query = "microsoft"
	tt.Frame()
	if !tt.HasText(msgs.SettingsFontEmpty()) {
		t.Fatalf("expected empty font state for 'microsoft' on darwin, texts=%q", tt.Texts())
	}

	// 5. English locale shows raw family names while preserving bilingual search.
	tt.SetLocale("en")
	a.fontPicker.query = "冬青"
	tt.Frame()
	if !tt.HasText("Hiragino Sans GB") || tt.HasText("冬青黑体简体中文 (Hiragino Sans GB)") {
		t.Fatalf("expected raw family name on en locale, texts=%q", tt.Texts())
	}
	if locCalls != 1 {
		t.Fatalf("expected no repeated localized font queries across frames, got %d", locCalls)
	}
}
