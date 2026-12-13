package app

import (
	"slices"
	"testing"
	"time"

	"mytiez/internal/store"
	"mytiez/internal/sys"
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
	if supportsNoFocusMode() || supportsEdgeDocking() || supportsRestartAdmin() || supportsWinVOverride() || supportsPasteMethodChoice() || supportsHideTrayIcon() {
		t.Fatal("expected Windows-only feature capabilities to be false on darwin")
	}
	if !supportsAutoUpdater() {
		t.Fatal("expected autoUpdater to be supported on darwin")
	}
	if !supportsAccessibilityGuide() {
		t.Fatal("expected accessibility guide to be supported on darwin")
	}
	if got := hotkeyNeedModMessage(); got != locales.SettingsHotkeyNeedModMac() {
		t.Fatalf("darwin hotkeyNeedModMessage = %q, want %q", got, locales.SettingsHotkeyNeedModMac())
	}

	shortcuts := defaultGlobalShortcutsForOS("darwin")
	if !slices.Equal(shortcuts, []string{"Alt+V", "Cmd+Shift+V", "Ctrl+Shift+V"}) {
		t.Fatalf("unexpected darwin default shortcuts: %v", shortcuts)
	}

	if got := modifierPartsForOS("darwin", ui.Super|ui.Shift); !slices.Equal(got, []string{"Shift", "Cmd"}) {
		t.Fatalf("darwin modifierParts = %v, want [Shift Cmd]", got)
	}
	if got := modifierPartsForOS("windows", ui.Super|ui.Shift); !slices.Equal(got, []string{"Shift", "Win"}) {
		t.Fatalf("windows modifierParts = %v, want [Shift Win]", got)
	}

	cmd, args := buildLaunchCommand("darwin", "/Applications/TextEdit.app", "/tmp/note.txt", true)
	if cmd != "open" || !slices.Equal(args, []string{"-a", "/Applications/TextEdit.app", "--", "/tmp/note.txt"}) {
		t.Fatalf("darwin launch command = (%q, %v)", cmd, args)
	}

	if defPath, filters := appPickerDialogConfig(); defPath != "/Applications" || len(filters) != 1 || !slices.Equal(filters[0].Extensions, []string{"app"}) {
		t.Fatalf("unexpected darwin appPickerDialogConfig: path=%q filters=%+v", defPath, filters)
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
	a.toast.message = ""
	a.restartAsAdmin(locales.Messages{})
	if a.adminOps.restarting || a.toast.message != "" {
		t.Fatalf("restartAsAdmin: restarting=%v toast=%q want empty", a.adminOps.restarting, a.toast.message)
	}

	// 2. Elevated autostart
	a.toast.message = ""
	a.setAutoStartMode("admin")
	if a.settings.ElevatedAutoStart || a.toast.message != "" {
		t.Fatalf("setAutoStartMode(admin): elevated=%v toast=%q want empty", a.settings.ElevatedAutoStart, a.toast.message)
	}

	// 3. No-focus mode
	a.toast.message = ""
	a.applyNoFocusMode(true)
	if a.settings.NoFocusMode || a.toast.message != "" {
		t.Fatalf("applyNoFocusMode(true): noFocus=%v toast=%q want empty", a.settings.NoFocusMode, a.toast.message)
	}

	// 4. Win+V override
	a.toast.message = ""
	a.settings.OverrideWinV = true
	a.applyWinVOverride()
	if a.settings.OverrideWinV || a.toast.message != "" {
		t.Fatalf("applyWinVOverride: override=%v toast=%q want empty", a.settings.OverrideWinV, a.toast.message)
	}

	// 5. Paste method choice (non-ctrl_v silently ignored, ctrl_v allowed)
	for _, method := range []string{"auto", "shift_insert", "game_mode"} {
		a.toast.message = ""
		a.setPasteMethod(method)
		if a.settings.PasteMethod != "ctrl_v" || a.toast.message != "" {
			t.Fatalf("setPasteMethod(%q): method=%q toast=%q want empty", method, a.settings.PasteMethod, a.toast.message)
		}
	}
	a.toast.message = ""
	a.setPasteMethod("ctrl_v")
	if a.settings.PasteMethod != "ctrl_v" || a.toast.message != "" {
		t.Fatalf("setPasteMethod(ctrl_v): method=%q toast=%q", a.settings.PasteMethod, a.toast.message)
	}
}

func TestDarwinSettingsUIHiddenItemsAndAdaptedOptions(t *testing.T) {
	withCurrentOS(t, "darwin")
	prevElev := elevatedAutoStartSupportedFn
	elevatedAutoStartSupportedFn = func() bool { return false }
	t.Cleanup(func() { elevatedAutoStartSupportedFn = prevElev })

	created := stubTrayHooks(t, false)
	gs := newStubGlobalShortcuts(t)
	_ = stubWriteClipItem(t)
	msgs := locales.In("zh-Hans")

	st, a := newTestAppWithStore(t)
	a.settings.HideTrayIcon = true // Even if imported from Windows backup, macOS keeps tray visible.
	a.settings.DeleteAfterPaste = true
	for _, txt := range []string{"first item", "second item", "third item"} {
		item, err := st.SaveText(txt, store.SaveOptions{Deduplicate: false})
		if err != nil {
			t.Fatal(err)
		}
		if _, err := st.TogglePin(item.ID); err != nil {
			t.Fatal(err)
		}
	}
	a.reload()
	a.syncTray()
	if len(*created) != 1 || a.tray.handle == nil {
		t.Fatalf("expected tray created on darwin even when HideTrayIcon=true, created=%d", len(*created))
	}

	a.settingsPage.open = true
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

	// 3. Shortcuts group on darwin: hides Win+V override, adapts QuickPaste to Option/Ctrl.
	if err := tt.Click(msgs.SettingsGroupShortcuts()); err != nil {
		t.Fatalf("click shortcuts nav: %v", err)
	}
	if tt.HasText(msgs.SettingsOverrideWinV()) {
		t.Fatalf("did not expect Win+V override on darwin")
	}
	quickOpts := []string{
		msgs.SettingsQuickPasteOffA11y(),
		msgs.SettingsQuickPasteOptionA11y(),
		msgs.SettingsQuickPasteCtrlA11y(),
	}
	var firstY float32
	for i, a11y := range quickOpts {
		r, ok := tt.Find(a11y)
		if !ok {
			t.Fatalf("expected quick paste option %q on darwin, texts=%q", a11y, tt.Texts())
		}
		if i == 0 {
			firstY = r.Y
		} else if r.Y != firstY {
			t.Fatalf("expected quick paste option %q to stay on single row (y=%v vs %v)", a11y, r.Y, firstY)
		}
	}
	if tt.HasText("Cmd+1~9") {
		t.Fatalf("did not expect Cmd+1~9 option on darwin")
	}
	if err := tt.Click(msgs.SettingsQuickPasteOptionA11y()); err != nil {
		t.Fatalf("click Option+1~9 option: %v", err)
	}
	if a.settings.QuickPasteModifier != "alt" {
		t.Fatalf("expected QuickPasteModifier=alt, got %q", a.settings.QuickPasteModifier)
	}

	// Verify 352px macOS narrow window still keeps all 3 QuickPaste pills on a single horizontal row.
	a.settingsSearch.open = true
	a.settingsSearch.query = msgs.SettingsQuickPaste()
	narrowTT := ui.NewTester(a.view, 352, 400)
	narrowTT.SetLocale("zh-Hans")
	narrowTT.Frame()
	var narrowY float32
	for i, a11y := range quickOpts {
		r, ok := narrowTT.Find(a11y)
		if !ok {
			t.Fatalf("narrow 352px: expected quick paste option %q", a11y)
		}
		if i == 0 {
			narrowY = r.Y
		} else if r.Y != narrowY {
			t.Fatalf("narrow 352px: expected quick paste option %q on single row (y=%v vs %v)", a11y, r.Y, narrowY)
		}
	}
	a.settingsSearch.open = false
	a.settingsSearch.query = ""

	// 4. Clipboard group on darwin: hides PasteMethod selector.
	if err := tt.Click(msgs.SettingsGroupClipboard()); err != nil {
		t.Fatalf("click clipboard nav: %v", err)
	}
	if tt.HasText(msgs.SettingsPasteMethod()) {
		t.Fatalf("did not expect PasteMethod on darwin")
	}

	// 5. About pane on darwin: shows CheckUpdate and hides QuitApp button.
	if err := tt.Click(msgs.SettingsGroupAbout()); err != nil {
		t.Fatalf("click about nav: %v", err)
	}
	if !tt.HasText(msgs.SettingsCheckUpdate()) {
		t.Fatalf("expected CheckUpdate button on darwin, texts=%q", tt.Texts())
	}
	if tt.HasText(msgs.SettingsQuitApp()) {
		t.Fatalf("did not expect QuitApp button on darwin, texts=%q", tt.Texts())
	}

	// 6. Search should match macOS autostart desc & CheckUpdate, and never surface hidden Windows items or Windows-only registry/admin keywords.
	a.settingsSearch.open = true
	a.settingsSearch.query = "登录 macOS"
	tt.Frame()
	if !tt.HasText(msgs.SettingsAutostart()) {
		t.Fatalf("expected search for macOS autostart desc to match autostart row, texts=%q", tt.Texts())
	}
	a.settingsSearch.query = "⌥+1~9"
	tt.Frame()
	if !tt.HasText(msgs.SettingsQuickPaste()) {
		t.Fatalf("expected search for ⌥+1~9 to match QuickPaste on darwin, texts=%q", tt.Texts())
	}
	a.settingsSearch.query = "检查更新"
	tt.Frame()
	if !tt.HasText(msgs.SettingsCheckUpdate()) {
		t.Fatalf("expected search for CheckUpdate to match on darwin, texts=%q", tt.Texts())
	}
	for _, q := range []string{"管理员", "Win+V", "贴边", "粘贴方案", "注册表", "托盘"} {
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

	// 8. Option+2 quick paste works on darwin for pinned items.
	a.closeSettings()
	tt.SetSize(panelWidth, panelHeight)
	tt.Advance(250 * time.Millisecond)
	secondText := a.items[1].Text
	handler, ok := gs.handlers["Alt+2"]
	if !ok {
		t.Fatalf("expected Alt+2 global shortcut registered for pinned items, got %v", gs.registeredKeys())
	}
	handler()
	tt.Frame()
	if tt.HasText(secondText) {
		t.Fatalf("expected second item %q deleted after Option+2 quick paste on darwin", secondText)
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
	a.settingsPage.open = true
	a.settingsWide.activeKey = "appearance"
	a.expanded.appearance = true
	a.expanded.fontPicker = true

	tt := ui.NewTester(a.view, 720, panelHeight)
	tt.SetLocale("zh-Hans")
	tt.Frame()
	tt.Wheel(500, panelHeight/2, 0, 1200)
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

	// 5. English locale (both "en" and "en-US") shows raw family names while preserving bilingual search.
	if got := a.fontDisplayLabel("en-US", "PingFang SC"); got != "PingFang SC" {
		t.Fatalf("expected raw family name on en-US locale, got %q", got)
	}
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

func TestPastePermissionPrecheckShowsToastWithoutHiding(t *testing.T) {
	withCurrentOS(t, "darwin")
	prevReady := appIsReadyFn
	prevPerm := ensurePastePermissionFn
	prevOpen := openAccessibilitySettingsFn
	opened := 0
	appIsReadyFn = func() bool { return true }
	ensurePastePermissionFn = func() error { return sys.ErrAccessibilityPermission }
	openAccessibilitySettingsFn = func() error {
		opened++
		return nil
	}
	t.Cleanup(func() {
		appIsReadyFn = prevReady
		ensurePastePermissionFn = prevPerm
		openAccessibilitySettingsFn = prevOpen
	})

	_, a := newTestAppWithStore(t)
	a.pasteItemWithOptions(store.ClipItem{Kind: store.KindText, Text: "hello"}, pasteOptions{})
	if a.toast.message != locales.StatusAccessibilityRequired() {
		t.Fatalf("expected accessibility toast %q, got %q", locales.StatusAccessibilityRequired(), a.toast.message)
	}
	if a.toast.action != locales.ToastOpenSettings() || a.toast.onAction == nil {
		t.Fatalf("expected accessibility toast action %q with callback", locales.ToastOpenSettings())
	}
	a.toast.onAction()
	if opened != 1 {
		t.Fatalf("expected openAccessibilitySettingsFn to be called once, got %d", opened)
	}
}

func TestStartupAccessibilityGuidePromptsOnceWhenUntrusted(t *testing.T) {
	withCurrentOS(t, "darwin")
	prevReady := appIsReadyFn
	prevHas := hasPastePermissionFn
	prevEnsure := ensurePastePermissionFn
	ensureCalls := 0
	appIsReadyFn = func() bool { return true }
	hasPastePermissionFn = func() bool { return false }
	ensurePastePermissionFn = func() error {
		ensureCalls++
		return sys.ErrAccessibilityPermission
	}
	t.Cleanup(func() {
		appIsReadyFn = prevReady
		hasPastePermissionFn = prevHas
		ensurePastePermissionFn = prevEnsure
	})

	_, a := newTestAppWithStore(t)
	a.maybePromptAccessibilityOnShow()
	if ensureCalls != 1 {
		t.Fatalf("expected ensurePastePermissionFn called once, got %d", ensureCalls)
	}
	if a.toast.message != locales.StatusAccessibilityRequired() || a.toast.action != locales.ToastOpenSettings() {
		t.Fatalf("expected startup accessibility guide toast, got msg=%q action=%q", a.toast.message, a.toast.action)
	}

	// Second call in the same process must not re-prompt.
	a.toast = toastState{}
	a.maybePromptAccessibilityOnShow()
	if ensureCalls != 1 || a.toast.message != "" {
		t.Fatalf("expected no duplicate startup prompt, ensureCalls=%d msg=%q", ensureCalls, a.toast.message)
	}
}

func TestDarwinHotkeyDisplaySymbolsAndEdgeCases(t *testing.T) {
	if got := formatHotkeyDisplayForOS("darwin", "Alt+V"); got != "Option+V" {
		t.Fatalf("darwin Alt+V display = %q, want Option+V", got)
	}
	if got := formatHotkeyDisplayForOS("darwin", "Alt+Shift+V"); got != "Option+Shift+V" {
		t.Fatalf("darwin Alt+Shift+V display = %q, want Option+Shift+V", got)
	}
	if got := formatHotkeyDisplayForOS("darwin", "Win+V"); got != "Cmd+V" {
		t.Fatalf("darwin Win+V display = %q, want Cmd+V", got)
	}
	if got := formatHotkeyDisplayForOS("darwin", "F8"); got != "F8" {
		t.Fatalf("darwin F8 display = %q, want F8", got)
	}
	if got := formatHotkeyDisplayForOS("windows", "Alt+V"); got != "Alt+V" {
		t.Fatalf("windows Alt+V display = %q, want Alt+V", got)
	}

	if got := formatHotkeySymbolsForOS("windows", "Alt+V"); got != "Alt+V" {
		t.Fatalf("expected windows hotkeys to stay plain text, got %q", got)
	}
	if got := formatHotkeySymbolsForOS("darwin", "F8"); got != "F8" {
		t.Fatalf("expected single function key F8 to stay plain text, got %q", got)
	}
	if got := formatHotkeySymbolsForOS("darwin", ""); got != "" {
		t.Fatalf("expected empty combo to return empty, got %q", got)
	}
	if got := formatHotkeySymbolsForOS("darwin", "关闭"); got != "关闭" {
		t.Fatalf("expected Off label to stay unchanged, got %q", got)
	}
	if got := formatHotkeySymbolsForOS("darwin", "Alt+Shift+V"); got != "⌥+⇧+V" {
		t.Fatalf("unexpected darwin Alt+Shift+V symbols: got %q", got)
	}
	if got := formatHotkeySymbolsForOS("darwin", "Ctrl+Cmd+..."); got != "⌃+⌘+..." {
		t.Fatalf("unexpected darwin recording symbols: got %q", got)
	}

	// Verify rendered Settings Shortcuts view on darwin renders Unicode modifier symbols
	// instead of literal "Alt+V" / "Alt+Shift+V", while still matching "Option" in Settings search.
	withCurrentOS(t, "darwin")
	_, a := newTestAppWithStore(t)
	a.settingsPage.open = true
	a.expanded.shortcuts = true
	a.settingsPage.scroll.Y = 145
	tt := ui.NewTester(a.view, 352, 400)
	tt.SetLocale("zh-Hans")
	tt.Frame()
	if tt.HasText("Alt+V") || tt.HasText("Alt+Shift+V") {
		t.Fatalf("did not expect literal Windows Alt text in darwin hotkey pills, texts=%q", tt.Texts())
	}
	if !tt.HasText("⌥+V") || !tt.HasText("⌥+⇧+V") || !tt.HasText("⌥+1~9") || !tt.HasText("⌃+1~9") || !tt.HasText("关闭") {
		t.Fatalf("expected darwin modifier symbols and Off pill rendered, texts=%q", tt.Texts())
	}

	a.settingsSearch.open = true
	a.settingsSearch.query = "Option"
	tt.Frame()
	msgs := locales.In("zh-Hans")
	if !tt.HasText(msgs.SettingsHotkey()) || !tt.HasText(msgs.SettingsSeqPasteHotkey()) {
		t.Fatalf("expected searching Option on darwin to find hotkey settings, texts=%q", tt.Texts())
	}
}
