package app

import (
	"testing"
	"time"

	"mytiez/internal/store"
	"mytiez/internal/theme"
	"mytiez/locales"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
)

func TestSettingsAndQuickPaste(t *testing.T) {
	withCurrentOS(t, "windows")
	st, err := store.OpenStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()

	for i := 0; i < 15; i++ {
		if _, err := st.SaveText(
			string(rune('A'+i))+" setting entry",
			store.SaveOptions{Deduplicate: false},
		); err != nil {
			t.Fatal(err)
		}
	}

	a := newClipApp(st, nil)
	a.reload()
	tt := ui.NewTester(a.view, panelWidth, panelHeight)

	if err := tt.Click("设置"); err != nil {
		t.Fatal(err)
	}
	tt.Advance(250 * time.Millisecond)
	if !a.settingsPage.open || !tt.HasText("常规与启动") || !tt.HasText("窗口行为") || !tt.HasText("快捷键") || !tt.HasText("剪贴板行为") {
		t.Fatalf("expected settings groups visible, texts=%q", tt.Texts())
	}
	if a.expanded.general || tt.HasText("开机自启动") {
		t.Fatalf("expected groups collapsed by default, texts=%q", tt.Texts())
	}

	// 窗口行为：失焦自动隐藏
	if err := tt.Click("窗口行为"); err != nil {
		t.Fatal(err)
	}
	tt.Advance(250 * time.Millisecond)
	if err := tt.Click("切换失焦自动隐藏"); err != nil {
		t.Fatal(err)
	}
	if a.settings.AutoHideOnBlur || !a.panelWin.pinned {
		t.Fatalf("expected AutoHideOnBlur=false and panelWin.pinned=true, got autoHide=%v pinned=%v", a.settings.AutoHideOnBlur, a.panelWin.pinned)
	}
	if err := tt.Click("窗口行为"); err != nil {
		t.Fatal(err)
	}
	tt.Advance(250 * time.Millisecond)

	// 列表与卡片：显示搜索栏
	if !a.settings.PinSearchBox {
		t.Fatal("expected PinSearchBox default true")
	}
	if err := tt.Click("列表与卡片"); err != nil {
		t.Fatal(err)
	}
	tt.Advance(250 * time.Millisecond)
	tt.Wheel(panelWidth/2, panelHeight/2, 0, 200)
	tt.Advance(250 * time.Millisecond)
	if err := tt.Click("切换显示搜索栏"); err != nil {
		t.Fatal(err)
	}
	if a.settings.PinSearchBox || !a.scrollUI.controlsCollapsed {
		t.Fatalf("expected PinSearchBox toggled off and controls collapsed, pin=%v collapsed=%v", a.settings.PinSearchBox, a.scrollUI.controlsCollapsed)
	}
	if err := tt.Click("切换显示搜索栏"); err != nil {
		t.Fatal(err)
	}
	if !a.settings.PinSearchBox || a.scrollUI.controlsCollapsed {
		t.Fatalf("expected PinSearchBox toggled back on and controls expanded, pin=%v collapsed=%v", a.settings.PinSearchBox, a.scrollUI.controlsCollapsed)
	}
	if err := tt.Click("列表与卡片"); err != nil {
		t.Fatal(err)
	}
	tt.Advance(250 * time.Millisecond)
	tt.Wheel(panelWidth/2, panelHeight/2, 0, -200)
	tt.Advance(250 * time.Millisecond)

	// 快捷键：数字键快捷粘贴
	if err := tt.Click("快捷键"); err != nil {
		t.Fatal(err)
	}
	tt.Advance(250 * time.Millisecond)
	if err := tt.Click("快捷粘贴Alt"); err != nil {
		t.Fatal(err)
	}
	if err := tt.Click("快捷键"); err != nil {
		t.Fatal(err)
	}
	tt.Advance(250 * time.Millisecond)

	// 剪贴板行为：去重、上限、粘贴后删除、粘贴方式
	if err := tt.Click("剪贴板行为"); err != nil {
		t.Fatal(err)
	}
	tt.Advance(250 * time.Millisecond)
	if err := tt.Click("切换自动去重"); err != nil {
		t.Fatal(err)
	}
	if err := tt.Click("上限200"); err != nil {
		t.Fatal(err)
	}
	tt.Wheel(panelWidth/2, panelHeight/2, 0, 320)
	tt.Advance(250 * time.Millisecond)
	if err := tt.Click("切换粘贴后删除"); err != nil {
		t.Fatal(err)
	}
	if err := tt.Click("Ctrl+V"); err != nil {
		t.Fatal(err)
	}
	if err := tt.Click("游戏模式"); err != nil {
		t.Fatal(err)
	}
	if a.settings.Deduplicate || a.settings.MaxHistory != 200 || !a.settings.DeleteAfterPaste ||
		a.settings.PasteMethod != "game_mode" || a.settings.QuickPasteModifier != "alt" {
		t.Fatalf("unexpected clipboard settings: %+v", a.settings)
	}
	tt.Wheel(panelWidth/2, panelHeight/2, 0, -320)
	tt.Advance(250 * time.Millisecond)
	if err := tt.Click("剪贴板行为"); err != nil {
		t.Fatal(err)
	}
	tt.Advance(250 * time.Millisecond)

	// 外观与主题：云母与亚克力主题及 Vibrancy 映射
	tt.SetVibrancy(true)
	if err := tt.Click("外观与主题"); err != nil {
		t.Fatal(err)
	}
	tt.Advance(250 * time.Millisecond)
	tt.Wheel(panelWidth/2, panelHeight/2, 0, 240)
	tt.Advance(250 * time.Millisecond)
	for _, tc := range []struct {
		itemLabel string
		want      string
		vibrancy  mygo.Vibrancy
	}{
		{"选择主题 云母", "mica", mygo.VibrancyMica},
		{"选择主题 亚克力", "acrylic", mygo.VibrancyAcrylic},
	} {
		if err := tt.Click(tc.itemLabel); err != nil {
			t.Fatal(err)
		}
		if a.settings.Theme != tc.want {
			t.Fatalf("expected Theme=%s, got %q", tc.want, a.settings.Theme)
		}
		if loaded, err := a.store.LoadSettings(); err != nil || loaded.Theme != tc.want {
			t.Fatalf("expected persisted Theme=%s, got %q err=%v", tc.want, loaded.Theme, err)
		}
		if a.activePreset().Vibrancy() != tc.vibrancy {
			t.Fatalf("expected vibrancy %v for %s, got %v", tc.vibrancy, tc.want, a.activePreset().Vibrancy())
		}
	}
	if err := tt.Click("选择主题 默认"); err != nil {
		t.Fatal(err)
	}
	if a.activePreset().Vibrancy() != mygo.VibrancyNone {
		t.Fatalf("expected VibrancyNone for default solid theme")
	}
	tt.Wheel(panelWidth/2, panelHeight/2, 0, -180)
	tt.Advance(250 * time.Millisecond)
	if err := tt.Click("外观与主题"); err != nil {
		t.Fatal(err)
	}
	tt.Advance(250 * time.Millisecond)

	// 默认打开程序：恢复默认
	a.settings.OpenAppText = `C:\Windows\System32\notepad.exe`
	if err := tt.Click("默认打开程序"); err != nil {
		t.Fatal(err)
	}
	tt.Advance(250 * time.Millisecond)
	tt.Wheel(panelWidth/2, panelHeight/2, 0, 200)
	tt.Advance(250 * time.Millisecond)
	if err := tt.Click("恢复文本默认打开方式"); err != nil {
		t.Fatal(err)
	}
	if a.settings.OpenAppText != "" {
		t.Fatalf("expected OpenAppText cleared after reset, got %q", a.settings.OpenAppText)
	}

	// 返回主列表：验证开启显示搜索栏时滚动仍自动收起、回到顶部按钮及 Alt+2 快捷粘贴删除
	if err := tt.Click("返回"); err != nil {
		t.Fatal(err)
	}
	tt.Advance(250 * time.Millisecond)
	if a.scrollUI.controlsCollapsed {
		t.Fatalf("expected controls visible by default when PinSearchBox=true")
	}
	tt.Wheel(panelWidth/2, panelHeight/2, 0, 200)
	tt.Advance(250 * time.Millisecond)
	if !a.scrollUI.controlsCollapsed {
		t.Fatalf("expected controls auto-collapsed on downward scroll even when PinSearchBox=true")
	}
	tt.Wheel(panelWidth/2, panelHeight/2, 0, 260)
	tt.Advance(250 * time.Millisecond)
	if !tt.HasText("回到顶部") {
		t.Fatalf("expected scroll-top button visible after scrolling down")
	}
	if err := tt.Click("回到顶部"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if a.listUI.scroll.Y != 0 || !a.scrollUI.atTop || a.scrollUI.controlsCollapsed {
		t.Fatalf("expected scrolled back to top with controls expanded, scrollY=%v atTop=%v collapsed=%v", a.listUI.scroll.Y, a.scrollUI.atTop, a.scrollUI.controlsCollapsed)
	}

	// 未置顶记录不受 Alt+1~9 数字键快捷粘贴影响（全局快捷粘贴仅针对置顶项）
	secondText := a.items[1].Text
	tt.Key(ui.Alt, ui.Key2)
	if !tt.HasText(secondText) {
		t.Fatalf("expected unpinned item %q untouched by Alt+2", secondText)
	}
}

func TestHotkeyRecorder(t *testing.T) {
	st, err := store.OpenStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()

	a := newClipApp(st, nil)
	a.reload()
	tt := ui.NewTester(a.view, panelWidth, panelHeight)

	if err := tt.Click("设置"); err != nil {
		t.Fatal(err)
	}
	tt.Advance(250 * time.Millisecond)
	if err := tt.Click("快捷键"); err != nil {
		t.Fatal(err)
	}
	tt.Advance(250 * time.Millisecond)

	if err := tt.Click("录制呼出快捷键"); err != nil {
		t.Fatal(err)
	}
	if !a.hotkeyRec.recording || !tt.HasText("请按下快捷键...") {
		t.Fatalf("expected recording state active, recording=%v texts=%q", a.hotkeyRec.recording, tt.Texts())
	}

	// 无修饰键普通按键应被拒绝
	defaultHotkey := defaultGlobalShortcutsForOS(currentOS)[0]
	tt.Key(0, ui.KeyA)
	if !a.hotkeyRec.recording || a.settings.Hotkey != defaultHotkey || !tt.HasText(hotkeyNeedModMessage()) {
		t.Fatalf("expected plain key A rejected with toast, recording=%v hotkey=%q", a.hotkeyRec.recording, a.settings.Hotkey)
	}

	tt.Key(0, ui.KeyEscape)
	if a.hotkeyRec.recording {
		t.Fatal("expected Esc to cancel recording")
	}

	// 录制组合键 Ctrl+Shift+K 与功能键 F8，随后恢复默认
	if err := tt.Click("录制呼出快捷键"); err != nil {
		t.Fatal(err)
	}
	tt.Key(ui.Ctrl|ui.Shift, ui.KeyK)
	if a.hotkeyRec.recording || a.settings.Hotkey != "Ctrl+Shift+K" || a.hotkeys.toggle != "Ctrl+Shift+K" {
		t.Fatalf("expected recorded Ctrl+Shift+K, hotkey=%q shortcut=%q", a.settings.Hotkey, a.hotkeys.toggle)
	}
	if err := tt.Click("录制呼出快捷键"); err != nil {
		t.Fatal(err)
	}
	tt.Key(0, ui.KeyF8)
	if a.hotkeyRec.recording || a.settings.Hotkey != "F8" {
		t.Fatalf("expected recorded F8, hotkey=%q", a.settings.Hotkey)
	}
	if err := tt.Click("恢复默认快捷键"); err != nil {
		t.Fatal(err)
	}
	if a.settings.Hotkey != defaultHotkey || a.hotkeys.toggle != defaultHotkey {
		t.Fatalf("expected hotkey reset to %s, hotkey=%q shortcut=%q", defaultHotkey, a.settings.Hotkey, a.hotkeys.toggle)
	}
}

func TestSettingsFollowMouseAnchorUI(t *testing.T) {
	st, err := store.OpenStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()

	a := newClipApp(st, nil)
	a.settingsPage.open, a.expanded.window = true, true
	tt := ui.NewTester(a.view, panelWidth, panelHeight)
	tt.SetLocale("zh-Hans")

	for _, step := range []struct {
		click  string
		follow bool
		anchor string
	}{
		{"鼠标两侧", true, "side_center"},
		{"鼠标上下", true, "vertical_center"},
		{"关闭", false, "vertical_center"},
		{"默认", true, "top_left"},
	} {
		if err := tt.Click(step.click); err != nil {
			t.Fatal(err)
		}
		if a.settings.FollowMouse != step.follow || a.settings.FollowMouseAnchor != step.anchor {
			t.Fatalf("after %q: got follow=%v anchor=%q", step.click, a.settings.FollowMouse, a.settings.FollowMouseAnchor)
		}
	}
}

func TestResetSettingsModalConfirm(t *testing.T) {
	st, err := store.OpenStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()

	cfg := store.DefaultSettings()
	cfg.CompactMode = true
	cfg.FollowMouse = false
	if err := st.SaveSettings(cfg); err != nil {
		t.Fatal(err)
	}
	if _, err := st.UpsertText("keep history"); err != nil {
		t.Fatal(err)
	}

	a := newClipApp(st, nil)
	a.reload()
	a.settingsPage.open = true
	tt := ui.NewTester(a.view, panelWidth, panelHeight)
	tt.SetLocale("zh-Hans")
	tt.Wheel(panelWidth/2, panelHeight/2, 0, 160)
	tt.Advance(250 * time.Millisecond)

	if err := tt.Click("恢复初始设置"); err != nil {
		t.Fatal(err)
	}
	if !a.confirm.resetSettings || !a.settings.CompactMode || a.settings.FollowMouse {
		t.Fatalf("expected reset modal open without resetting yet, open=%v cfg=%+v", a.confirm.resetSettings, a.settings)
	}
	if !tt.HasText("恢复初始设置？") {
		t.Fatalf("expected reset modal title, got %q", tt.Texts())
	}

	// Escape should dismiss only the global modal and keep settings open.
	tt.Key(0, ui.KeyEscape)
	if a.confirm.resetSettings || !a.settingsPage.open || !a.settings.CompactMode {
		t.Fatalf("expected Escape to dismiss modal while keeping settings open and unchanged, open=%v showSettings=%v compact=%v",
			a.confirm.resetSettings, a.settingsPage.open, a.settings.CompactMode)
	}

	if err := tt.Click("恢复初始设置"); err != nil {
		t.Fatal(err)
	}
	// Destructive button must not take default focus; Enter cancels safely.
	tt.Key(0, ui.KeyEnter)
	if a.confirm.resetSettings || !a.settings.CompactMode {
		t.Fatalf("expected Enter to cancel destructive reset modal, open=%v compact=%v", a.confirm.resetSettings, a.settings.CompactMode)
	}

	if err := tt.Click("恢复初始设置"); err != nil {
		t.Fatal(err)
	}
	if err := tt.Click("取消"); err != nil {
		t.Fatal(err)
	}
	if a.confirm.resetSettings || !a.settings.CompactMode {
		t.Fatalf("expected modal closed and settings preserved on cancel, open=%v compact=%v", a.confirm.resetSettings, a.settings.CompactMode)
	}

	if err := tt.Click("恢复初始设置"); err != nil {
		t.Fatal(err)
	}
	if err := tt.Click("确认恢复"); err != nil {
		t.Fatal(err)
	}
	if a.confirm.resetSettings || a.settings.CompactMode || !a.settings.FollowMouse {
		t.Fatalf("expected settings reset to defaults after confirm, open=%v cfg=%+v", a.confirm.resetSettings, a.settings)
	}
	if len(a.items) != 1 {
		t.Fatalf("expected clipboard history preserved after reset, len=%d", len(a.items))
	}
}

func TestPrivacyProtectionUI(t *testing.T) {
	st, err := store.OpenStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()

	a := newClipApp(st, nil)
	it, err := a.saveTextWithPrivacy("13800138000", store.SaveOptions{Deduplicate: true})
	if err != nil || !store.HasSensitiveTag(it.Tags) {
		t.Fatalf("expected sensitive tag on phone item, got %+v err=%v", it.Tags, err)
	}

	a.reload()
	tt := ui.NewTester(a.view, panelWidth, panelHeight)
	if tt.HasText("13800138000") || !tt.HasText("138••••••000") {
		t.Fatalf("expected masked text '138••••••000', texts=%q", tt.Texts())
	}
	if err := tt.Click("显示敏感内容"); err != nil {
		t.Fatal(err)
	}
	if !tt.HasText("13800138000") {
		t.Fatalf("expected revealed text after clicking eye button, texts=%q", tt.Texts())
	}
	if err := tt.Click("隐藏窗口"); err != nil {
		t.Fatal(err)
	}
	if tt.HasText("13800138000") {
		t.Fatalf("expected sensitive item re-masked after hidePanel, texts=%q", tt.Texts())
	}

	if err := tt.Click("设置"); err != nil {
		t.Fatal(err)
	}
	tt.Advance(250 * time.Millisecond)
	if err := tt.Click("隐私与规则"); err != nil {
		t.Fatal(err)
	}
	tt.Advance(250 * time.Millisecond)
	if !tt.HasText("保护种类") || !tt.HasText("自定义规则") || !tt.HasText("脱敏预览设置") || tt.HasText("密钥/Token") {
		t.Fatalf("expected collapsed privacy subgroups, texts=%q", tt.Texts())
	}
	tt.Wheel(panelWidth/2, panelHeight/2, 0, 200)
	tt.Advance(250 * time.Millisecond)
	if err := tt.Click("保护种类"); err != nil {
		t.Fatal(err)
	}
	tt.Advance(250 * time.Millisecond)
	if !tt.HasText("密钥/Token") {
		t.Fatalf("expected privacyKinds expanded after click, texts=%q", tt.Texts())
	}
}

func TestMicaPresets(t *testing.T) {
	mica := theme.ByID("mica").Backdrop
	if mica == nil || !mica.IsMica || mica.Vibrancy != mygo.VibrancyMica {
		t.Fatalf("unexpected mica preset: %+v", mica)
	}
	acrylic := theme.ByID("acrylic").Backdrop
	if acrylic == nil || acrylic.IsMica || acrylic.Vibrancy != mygo.VibrancyAcrylic {
		t.Fatalf("unexpected acrylic preset: %+v", acrylic)
	}
	if def := theme.ByID("default"); def.Backdrop != nil || def.Vibrancy() != mygo.VibrancyNone {
		t.Fatalf("expected default theme to be solid, got %+v", def.Backdrop)
	}

	// WinUI 3 标准：Mica 根背景透明由 DWM 原生绘制；Acrylic 叠加冷灰/纯白半透明面纱。
	if mica.RootOverlayDark != 0 || mica.RootOverlayLight != 0 {
		t.Fatalf("expected mica transparent root overlays, got mica=(%.2f,%.2f)",
			mica.RootOverlayDark, mica.RootOverlayLight)
	}
	if acrylic.RootOverlayLight <= 0 || acrylic.RootOverlayDark <= 0 {
		t.Fatalf("expected acrylic positive root overlay tint, got light=%.2f dark=%.2f",
			acrylic.RootOverlayLight, acrylic.RootOverlayDark)
	}
}


func TestAccentColorSettings(t *testing.T) {
	if got := store.NormalizeHexColor(" #8B5CF6 "); got != "#8b5cf6" {
		t.Fatalf("expected normalized #8b5cf6, got %q", got)
	}
	if got := store.NormalizeHexColor("invalid"); got != "" {
		t.Fatalf("expected empty for invalid hex, got %q", got)
	}

	light := *myTiezLightTheme
	applyAccentColor(&light, ui.Hex("#fde047"), false)
	if light.Accent != ui.Hex("#fde047") || light.AccentText != ui.Hex("#182235") {
		t.Fatalf("expected bright yellow accent preserved with dark AccentText, got accent=%+v text=%+v", light.Accent, light.AccentText)
	}

	st, err := store.OpenStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	a := newClipApp(st, nil)
	a.reload()
	tt := ui.NewTester(a.view, panelWidth, panelHeight)
	if err := tt.Click("设置"); err != nil {
		t.Fatal(err)
	}
	if err := tt.Click("外观与主题"); err != nil {
		t.Fatal(err)
	}
	tt.Advance(250 * time.Millisecond)
	tt.Wheel(panelWidth/2, panelHeight/2, 0, 480)
	tt.Advance(250 * time.Millisecond)

	if err := tt.Click("选择强调色 #8b5cf6"); err != nil {
		t.Fatal(err)
	}
	if a.settings.AccentColor != "#8b5cf6" {
		t.Fatalf("expected AccentColor=#8b5cf6, got %q", a.settings.AccentColor)
	}
	if loaded, err := a.store.LoadSettings(); err != nil || loaded.AccentColor != "#8b5cf6" {
		t.Fatalf("expected persisted AccentColor=#8b5cf6, got %q err=%v", loaded.AccentColor, err)
	}

	if err := tt.Click("取色盘"); err != nil {
		t.Fatal(err)
	}
	tt.Advance(250 * time.Millisecond)
	if !a.expanded.accentPicker {
		t.Fatalf("expected accentPicker expanded after clicking 取色盘")
	}

	if err := tt.Click("恢复默认"); err != nil {
		t.Fatal(err)
	}
	if a.settings.AccentColor != "" {
		t.Fatalf("expected AccentColor cleared after reset, got %q", a.settings.AccentColor)
	}
	if loaded, err := a.store.LoadSettings(); err != nil || loaded.AccentColor != "" {
		t.Fatalf("expected persisted AccentColor empty after reset, got %q err=%v", loaded.AccentColor, err)
	}
}

func TestOverrideWinVSetting(t *testing.T) {
	withCurrentOS(t, "windows")
	st, err := store.OpenStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	a := newClipApp(st, nil)
	a.reload()
	tt := ui.NewTester(a.view, panelWidth, panelHeight)

	if err := tt.Click("设置"); err != nil {
		t.Fatal(err)
	}
	if err := tt.Click("快捷键"); err != nil {
		t.Fatal(err)
	}
	tt.Advance(250 * time.Millisecond)

	if !tt.HasText("呼出快捷键") {
		t.Fatalf("expected custom hotkey row visible when OverrideWinV=false")
	}
	if err := tt.Click("切换使用 Win+V 呼出"); err != nil {
		t.Fatal(err)
	}
	if !a.settings.OverrideWinV {
		t.Fatalf("expected OverrideWinV=true after toggle")
	}
	if loaded, err := a.store.LoadSettings(); err != nil || !loaded.OverrideWinV {
		t.Fatalf("expected persisted OverrideWinV=true, got %+v err=%v", loaded, err)
	}
	if !tt.HasText("呼出快捷键") {
		t.Fatalf("expected custom hotkey row always visible")
	}

	if err := tt.Click("切换使用 Win+V 呼出"); err != nil {
		t.Fatal(err)
	}
	if a.settings.OverrideWinV {
		t.Fatalf("expected OverrideWinV=false after second toggle")
	}
	if !tt.HasText("呼出快捷键") {
		t.Fatalf("expected custom hotkey row visible when OverrideWinV=false")
	}
}

func TestFontPickerLazyAndPersistence(t *testing.T) {
	st, err := store.OpenStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	a := newClipApp(st, nil)
	a.reload()
	tt := ui.NewTester(a.view, panelWidth, panelHeight)

	if a.fontPicker.loaded {
		t.Fatalf("expected fontPicker.loaded=false on startup (lazy load)")
	}
	if err := tt.Click("设置"); err != nil {
		t.Fatal(err)
	}
	if err := tt.Click("外观与主题"); err != nil {
		t.Fatal(err)
	}
	tt.Advance(250 * time.Millisecond)
	tt.Wheel(panelWidth/2, panelHeight/2, 0, 680)
	tt.Advance(250 * time.Millisecond)
	if a.fontPicker.loaded {
		t.Fatalf("expected fontPicker.loaded=false before opening font picker")
	}

	// 预先注入测试字体列表或直接触发点击展开验证懒加载触发
	if err := tt.Click("选择界面字体"); err != nil {
		t.Fatal(err)
	}
	if !a.fontPicker.loaded {
		t.Fatalf("expected fontPicker.loaded=true after opening font picker")
	}
	// 注入确定字体集合用于测试选择与搜索
	a.fontPicker.fonts = []ui.FontFamily{
		{Name: "HarmonyOS Sans SC"},
		{Name: "Consolas", Monospaced: true},
	}
	tt.Advance(20 * time.Millisecond)
	tt.Wheel(panelWidth/2, panelHeight/2, 0, 260)
	tt.Advance(250 * time.Millisecond)

	if err := tt.Click("HarmonyOS Sans SC"); err != nil {
		t.Fatal(err)
	}
	if a.settings.FontFamily != "HarmonyOS Sans SC" {
		t.Fatalf("expected FontFamily=HarmonyOS Sans SC, got %q", a.settings.FontFamily)
	}
	if loaded, err := a.store.LoadSettings(); err != nil || loaded.FontFamily != "HarmonyOS Sans SC" {
		t.Fatalf("expected persisted FontFamily=HarmonyOS Sans SC, got %q err=%v", loaded.FontFamily, err)
	}

	tt.Wheel(panelWidth/2, panelHeight/2, 0, -180)
	tt.Advance(200 * time.Millisecond)
	if err := tt.Click("恢复默认"); err != nil {
		t.Fatal(err)
	}
	if a.settings.FontFamily != "" {
		t.Fatalf("expected FontFamily cleared after reset, got %q", a.settings.FontFamily)
	}

	// 关闭设置页后应立即收起下拉/子面板，同时保留大分组展开状态
	if err := tt.Click("返回"); err != nil {
		t.Fatal(err)
	}
	if a.settingsPage.open || !a.expanded.appearance || a.expanded.fontPicker || a.expanded.accentPicker || a.fontPicker.query != "" || a.settingsPage.scroll != (ui.ScrollState{}) {
		t.Fatalf("expected sub-pickers settled and appearance preserved on close: show=%v expanded=%+v query=%q scroll=%+v",
			a.settingsPage.open, a.expanded, a.fontPicker.query, a.settingsPage.scroll)
	}
}

func TestColorModeSyncsThemeSource(t *testing.T) {
	if themeSourceFor("dark") != mygo.ThemeDark || themeSourceFor("light") != mygo.ThemeLight || themeSourceFor("system") != mygo.ThemeSystem || themeSourceFor("") != mygo.ThemeSystem {
		t.Fatalf("unexpected themeSourceFor mapping")
	}

	var got mygo.ThemeSource
	orig := applyThemeSourceFn
	applyThemeSourceFn = func(s mygo.ThemeSource) { got = s }
	t.Cleanup(func() { applyThemeSourceFn = orig })

	_, a := newTestAppWithStore(t)
	a.setColorMode("dark")
	if got != mygo.ThemeDark {
		t.Fatalf("expected ThemeDark, got %q", got)
	}
	a.setColorMode("light")
	if got != mygo.ThemeLight {
		t.Fatalf("expected ThemeLight, got %q", got)
	}
	a.resetSettings()
	if a.settings.ColorMode != "system" || got != mygo.ThemeSystem {
		t.Fatalf("expected system after reset, mode=%q got=%q", a.settings.ColorMode, got)
	}
}

func TestSettingsSearchAndEscape(t *testing.T) {
	_, a := newTestAppWithStore(t)
	a.settingsPage.open = true
	a.expanded.general = true
	tt := ui.NewTester(a.view, panelWidth, panelHeight)
	tt.SetLocale("zh-Hans")

	// 0. Floating search bar is hidden by default until clicking header search button.
	if a.settingsSearch.open {
		t.Fatalf("expected floating search closed by default")
	}
	if err := tt.Click("搜索设置"); err != nil {
		t.Fatalf("click header search button: %v", err)
	}
	tt.Frame()
	if !a.settingsSearch.open {
		t.Fatalf("expected floating search open after clicking header search button")
	}

	// Clicking header search button again closes it cleanly (no blur-then-reopen flicker).
	if err := tt.Click("搜索设置"); err != nil {
		t.Fatalf("click header search button to close: %v", err)
	}
	if a.settingsSearch.open {
		t.Fatalf("expected floating search closed after second click on header search button")
	}

	// Re-open, let input gain focus, then clicking another group blurs & collapses search without eating the click.
	if err := tt.Click("搜索设置"); err != nil {
		t.Fatalf("re-open floating search: %v", err)
	}
	tt.Frame()
	if err := tt.Click("快捷键"); err != nil {
		t.Fatalf("click group while empty floating search is open: %v", err)
	}
	tt.Advance(250 * time.Millisecond)
	if a.settingsSearch.open || !a.expanded.shortcuts {
		t.Fatalf("expected empty floating search auto-closed on blur and clicked group expanded, searchOpen=%v shortcuts=%v",
			a.settingsSearch.open, a.expanded.shortcuts)
	}

	// Re-open for search filtering tests.
	if err := tt.Click("搜索设置"); err != nil {
		t.Fatalf("open floating search for filtering: %v", err)
	}
	tt.Frame()

	// 1. Pinyin initials search locates matching setting across collapsed groups without mutating a.expanded.
	a.settingsSearch.query = "ysbh" // 隐私保护
	tt.Frame()
	if !tt.HasText("隐私与规则") || !tt.HasText("隐私保护") || tt.HasText("外观与主题") {
		t.Fatalf("expected pinyin search to match privacy protection only, texts=%q", tt.Texts())
	}
	if a.expanded.privacy {
		t.Fatalf("expected search expansion not to mutate persisted expanded.privacy")
	}

	// 2. Keyword search for English option name matches theme style (Mica).
	a.settingsSearch.query = "Mica"
	tt.Frame()
	if !tt.HasText("外观与主题") || !tt.HasText("主题风格") || !tt.HasText("云母") || tt.HasText("快捷键") {
		t.Fatalf("expected Mica search to match theme setting, texts=%q", tt.Texts())
	}

	// 3. Unmatched query shows empty state.
	a.settingsSearch.query = "nonexistent-setting-xyz"
	tt.Frame()
	if !tt.HasText("未找到匹配的设置项") {
		t.Fatalf("expected empty search state, texts=%q", tt.Texts())
	}

	// 4. First Escape clears query; second closes floating search; third closes settings.
	tt.Key(0, ui.KeyEscape)
	if a.settingsSearch.query != "" || !a.settingsSearch.open || !a.settingsPage.open || !a.expanded.general {
		t.Fatalf("expected first Escape to clear query while keeping floating search open, query=%q searchOpen=%v show=%v general=%v",
			a.settingsSearch.query, a.settingsSearch.open, a.settingsPage.open, a.expanded.general)
	}
	tt.Key(0, ui.KeyEscape)
	if a.settingsSearch.open || !a.settingsPage.open {
		t.Fatalf("expected second Escape to close floating search while staying in settings, searchOpen=%v show=%v",
			a.settingsSearch.open, a.settingsPage.open)
	}
	tt.Key(0, ui.KeyEscape)
	if a.settingsPage.open {
		t.Fatalf("expected third Escape to close settings")
	}
}

func TestSettingsSearchClearAndEscapeAfterBlur(t *testing.T) {
	msgs := locales.In("zh-Hans")
	_, a := newTestAppWithStore(t)
	a.settingsPage.open = true
	tt := ui.NewTester(a.view, panelWidth, panelHeight)
	tt.SetLocale("zh-Hans")

	// Open search and let input become focused.
	if err := tt.Click(msgs.SettingsSearchLabel()); err != nil {
		t.Fatalf("open search: %v", err)
	}
	tt.Frame()

	// Filter to a switch and click it so focus leaves the search box.
	a.settingsSearch.query = msgs.SettingsCompactMode()
	tt.Frame()
	if err := tt.Click(msgs.SettingsSwitchA11y(msgs.SettingsCompactMode())); err != nil {
		t.Fatalf("click matched switch: %v", err)
	}
	tt.Frame()
	if !a.settings.CompactMode || !a.settingsSearch.open {
		t.Fatalf("expected switch toggled and search bar kept open, compact=%v open=%v", a.settings.CompactMode, a.settingsSearch.open)
	}

	// First Escape must clear the query and refocus the search box rather than closing it.
	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	if a.settingsSearch.query != "" || !a.settingsSearch.open {
		t.Fatalf("expected first Escape after blur to clear query and keep search open, query=%q open=%v", a.settingsSearch.query, a.settingsSearch.open)
	}

	// Empty state clear button also clears and keeps search open.
	a.settingsSearch.query = "nonexistent-setting-xyz"
	tt.Frame()
	if err := tt.Click(msgs.SettingsSearchClear()); err != nil {
		t.Fatalf("click empty state clear button: %v", err)
	}
	tt.Frame()
	if a.settingsSearch.query != "" || !a.settingsSearch.open {
		t.Fatalf("expected clear button to reset query and keep search open, query=%q open=%v", a.settingsSearch.query, a.settingsSearch.open)
	}
}

func TestSettingsHotkeyRecordingCancelsWhenHiddenBySearchOrCollapse(t *testing.T) {
	_, a := newTestAppWithStore(t)
	a.settingsPage.open = true
	tt := ui.NewTester(a.view, panelWidth, panelHeight)
	tt.SetLocale("zh-Hans")

	// Start recording hotkey from search results.
	if err := tt.Click("搜索设置"); err != nil {
		t.Fatalf("open search: %v", err)
	}
	tt.Frame()
	a.settingsSearch.query = "呼出快捷键"
	tt.Frame()
	if err := tt.Click("录制呼出快捷键"); err != nil {
		t.Fatalf("start hotkey recording in search results: %v", err)
	}
	tt.Frame()
	if !a.hotkeyRec.recording {
		t.Fatalf("expected hotkeyRec.recording active")
	}

	// Filtering out the hotkey group cancels recording automatically instead of leaking state.
	a.settingsSearch.query = "外观"
	tt.Frame()
	if a.hotkeyRec.recording {
		t.Fatalf("expected hotkeyRec.recording canceled when recorder is filtered out by search")
	}

	// Starting recording in normal group then collapsing the group also cancels recording.
	a.closeSettingsSearch()
	a.expanded.shortcuts = true
	tt.Advance(250 * time.Millisecond)
	if err := tt.Click("录制呼出快捷键"); err != nil {
		t.Fatalf("start hotkey recording in expanded group: %v", err)
	}
	tt.Frame()
	if !a.hotkeyRec.recording {
		t.Fatalf("expected hotkeyRec.recording active in group")
	}
	if err := tt.Click("快捷键"); err != nil {
		t.Fatalf("collapse shortcuts group: %v", err)
	}
	tt.Advance(250 * time.Millisecond)
	if a.hotkeyRec.recording {
		t.Fatalf("expected hotkeyRec.recording canceled when shortcuts group collapsed")
	}
}

func TestSettingsSearchExpandsPrivacyAndCopyRuleSubgroups(t *testing.T) {
	withCurrentOS(t, "windows")
	msgs := locales.In("zh-Hans")
	_, a := newTestAppWithStore(t)
	a.settingsPage.open = true
	a.settings.PrivacyProtection = true
	a.settings.CopyRulesEnabled = true
	tt := ui.NewTester(a.view, panelWidth, panelHeight)
	tt.SetLocale("zh-Hans")

	// Searching masking/URL keywords surfaces privacy subgroup controls without mutating a.expanded.
	a.settingsSearch.open = true
	a.settingsSearch.query = "掩码"
	tt.Frame()
	if !tt.HasText(msgs.SettingsMaskPrefix()) || !tt.HasText(msgs.SettingsPrivacyKinds()) {
		t.Fatalf("expected privacy subgroups expanded in search mode, texts=%q", tt.Texts())
	}
	if a.expanded.privacy || a.expanded.privacyMasking || a.expanded.privacyKinds {
		t.Fatalf("expected search expansion not to mutate a.expanded: %+v", a.expanded)
	}

	// Searching password manager surfaces copy rules subgroup controls without mutating a.expanded.
	a.settingsSearch.query = "密码管理器"
	tt.Frame()
	if !tt.HasText(msgs.SettingsCopyAppPresetPwdMgr()) {
		t.Fatalf("expected copy rules subgroup expanded in search mode, texts=%q", tt.Texts())
	}
	if a.expanded.copyRulesApps || a.expanded.copyRulesCleanup {
		t.Fatalf("expected copy rules search not to mutate a.expanded: %+v", a.expanded)
	}

	// Searching terminal matches Shift+Insert paste method description.
	a.settingsSearch.query = "终端"
	tt.Frame()
	if !tt.HasText(msgs.SettingsPasteMethod()) {
		t.Fatalf("expected terminal keyword to match paste method, texts=%q", tt.Texts())
	}
}

func TestThemePresetsResolveAndOverrideAccent(t *testing.T) {
	_, a := newTestAppWithStore(t)
	var resolved *ui.Theme
	tt := ui.NewTester(func(c *ui.Context) {
		resolved = a.resolveTheme(c)
	}, 200, 200)

	if len(theme.All) != 10 {
		t.Fatalf("expected 10 builtin theme presets, got %d", len(theme.All))
	}

	for _, preset := range theme.All {
		a.setTheme(preset.ID)
		a.setAccentColor("")
		for _, tc := range []struct {
			mode string
			want *ui.Theme
		}{
			{"light", preset.Light},
			{"dark", preset.Dark},
		} {
			a.setColorMode(tc.mode)
			tt.Frame()
			if tc.want == nil {
				t.Fatalf("preset %q mode %q has nil theme", preset.ID, tc.mode)
			}
			if resolved == nil || resolved.Background != tc.want.Background || resolved.Surface != tc.want.Surface || resolved.Accent != tc.want.Accent || resolved.ScrollbarStyle != tc.want.ScrollbarStyle {
				t.Fatalf("preset %q mode %q mismatch: resolved=%+v want=%+v", preset.ID, tc.mode, resolved, tc.want)
			}
			switch preset.ID {
			case "default":
				expected := myTiezLightTheme
				if tc.mode == "dark" {
					expected = myTiezDarkTheme
				}
				if resolved != expected {
					t.Fatalf("expected default theme %q to resolve directly to %+v", tc.mode, expected)
				}
			case "mica":
				// Mica shares default solid colors when vibrancy is inactive on the test context, with its own radius.
			default:
				if resolved.Background == myTiezLightTheme.Background || resolved.Background == myTiezDarkTheme.Background {
					t.Fatalf("expected theme %q mode %q to have distinct background, got %+v", preset.ID, tc.mode, resolved.Background)
				}
			}
		}
	}

	// Switching themes updates Metrics, Motion, and list.MoveAnimation dynamically.
	mainTT := ui.NewTester(a.view, panelWidth, panelHeight)
	a.setTheme("matcha")
	mainTT.Frame()
	if a.themeMetrics().RadiusCard != theme.ByID("matcha").Metrics.RadiusCard || !a.themeMetrics().PillControls {
		t.Fatalf("expected matcha metrics active, got %+v", a.themeMetrics())
	}
	if a.themeMotion().CardHoverLift != theme.ByID("matcha").Motion.CardHoverLift || a.listUI.list.MoveAnimation != theme.ByID("matcha").Motion.ListMove {
		t.Fatalf("expected matcha motion & MoveAnimation active, got motion=%+v listMove=%+v", a.themeMotion(), a.listUI.list.MoveAnimation)
	}
	if !a.themeCardActions().Pill {
		t.Fatalf("expected matcha pill card actions, got %+v", a.themeCardActions())
	}
	a.setTheme("terminal")
	mainTT.Frame()
	tt.Frame()
	if a.themeMetrics().RadiusCard != theme.ByID("terminal").Metrics.RadiusCard || a.themeMotion().CardHoverLift != 0 {
		t.Fatalf("expected terminal sharp metrics & zero hover lift, got metrics=%+v motion=%+v", a.themeMetrics(), a.themeMotion())
	}
	if a.listUI.list.MoveAnimation != theme.ByID("terminal").Motion.ListMove {
		t.Fatalf("expected terminal MoveAnimation active")
	}
	if a.themeCardActions().Pill || !resolved.ScrollbarStyle.Square || !resolved.ScrollbarStyle.Flush {
		t.Fatalf("expected terminal square card actions and square/flush scrollbar, got ca=%+v sb=%+v", a.themeCardActions(), resolved.ScrollbarStyle)
	}

	// Custom AccentColor overrides the active preset's accent, and clearing restores it.
	a.setTheme("sakura")
	a.setColorMode("light")
	a.setAccentColor("#10b981")
	tt.Frame()
	if resolved.Accent != ui.Hex("#10b981") {
		t.Fatalf("expected custom accent #10b981, got %+v", resolved.Accent)
	}
	sakuraLight := theme.ByID("sakura").ThemeFor(false)
	if resolved.Background != sakuraLight.Background {
		t.Fatalf("expected custom accent to preserve sakura background, got %+v", resolved.Background)
	}
	a.setAccentColor("")
	tt.Frame()
	if resolved.Accent != sakuraLight.Accent {
		t.Fatalf("expected clearing accent to restore sakura accent %+v, got %+v", sakuraLight.Accent, resolved.Accent)
	}

	// Theme-level BackgroundColor / SurfaceColor / SurfaceOpacity / BorderColor / TextColor / CardRadius overrides resolve and persist.
	a.settings.BackgroundColor = "#fef9c3"
	a.settings.SurfaceColor = "#fef2f2"
	a.settings.SurfaceOpacity = 0.75
	a.settings.BorderColor = "#fca5a5"
	a.settings.TextColor = "#450a0a"
	a.settings.CardRadius = 10
	a.settings.DisableEffects = true
	a.persistSettings()
	tt.Frame()
	if resolved.Background != ui.Hex("#fef9c3") || resolved.Border != ui.Hex("#fca5a5") || resolved.Text != ui.Hex("#450a0a") {
		t.Fatalf("expected resolved theme to apply bg/border/text overrides, got bg=%+v border=%+v text=%+v",
			resolved.Background, resolved.Border, resolved.Text)
	}
	if resolved.Surface.R != 0xfe || resolved.Surface.G != 0xf2 || resolved.Surface.B != 0xf2 || resolved.Surface.A >= 255 {
		t.Fatalf("expected translucent surface #fef2f2, got %+v", resolved.Surface)
	}
	if a.themeMetrics().RadiusCard != 10 {
		t.Fatalf("expected CardRadius=10, got %v", a.themeMetrics().RadiusCard)
	}
	loaded, err := a.store.LoadSettings()
	if err != nil {
		t.Fatalf("LoadSettings: %v", err)
	}
	if loaded.BackgroundColor != "#fef9c3" || loaded.SurfaceColor != "#fef2f2" || loaded.SurfaceOpacity != 0.75 || loaded.BorderColor != "#fca5a5" || loaded.TextColor != "#450a0a" || loaded.CardRadius != 10 || !loaded.DisableEffects {
		t.Fatalf("expected persisted theme overrides, got %+v", loaded)
	}
}

func TestThemePickerUIAndSearch(t *testing.T) {
	_, a := newTestAppWithStore(t)
	a.settingsPage.open = true
	tt := ui.NewTester(a.view, panelWidth, panelHeight)
	tt.SetLocale("zh-Hans")

	if err := tt.Click("外观与主题"); err != nil {
		t.Fatalf("expand appearance: %v", err)
	}
	tt.Advance(250 * time.Millisecond)
	tt.Wheel(panelWidth/2, panelHeight/2, 0, 260)
	tt.Advance(250 * time.Millisecond)

	if err := tt.Click("选择主题 樱花"); err != nil {
		t.Fatalf("click sakura theme card: %v", err)
	}
	if a.settings.Theme != "sakura" {
		t.Fatalf("expected Theme=sakura after click, got %q", a.settings.Theme)
	}
	if loaded, err := a.store.LoadSettings(); err != nil || loaded.Theme != "sakura" {
		t.Fatalf("expected persisted Theme=sakura, got %q err=%v", loaded.Theme, err)
	}

	// Searching "极光" surfaces the Aurora theme card.
	a.settingsSearch.open = true
	a.settingsSearch.query = "极光"
	tt.Frame()
	if !tt.HasText("极光") {
		t.Fatalf("expected Aurora theme card in search results, texts=%q", tt.Texts())
	}

	// Resetting all settings restores Theme to "default".
	a.resetSettings()
	if a.settings.Theme != "default" {
		t.Fatalf("expected Theme=default after resetSettings, got %q", a.settings.Theme)
	}
}

func TestUIScaleSettingAndZoom(t *testing.T) {
	_, a := newTestAppWithStore(t)
	a.settingsPage.open = true
	var gotZoom, gotContentW float32
	tt := ui.NewTester(func(c *ui.Context) {
		a.view(c)
		gotZoom = c.Zoom()
		gotContentW, _ = c.Size()
	}, panelWidth, panelHeight)
	tt.SetLocale("zh-Hans")

	if gotZoom != 1.0 {
		t.Fatalf("expected initial zoom 1.0, got %v", gotZoom)
	}
	if err := tt.Click("外观与主题"); err != nil {
		t.Fatalf("expand appearance: %v", err)
	}
	tt.Advance(250 * time.Millisecond)
	tt.Wheel(panelWidth/2, panelHeight/2, 0, 620)
	tt.Advance(250 * time.Millisecond)

	// 拖动界面缩放滑条到最左侧附近（75%~85% 区间）并验证松手后提交
	titleRect, ok := tt.Find("界面缩放")
	if !ok {
		t.Fatalf("expected UI scale title in settings")
	}
	r100, ok := tt.Find("100%")
	if !ok {
		t.Fatalf("expected 100%% scale reset mark in settings")
	}
	startX := r100.X + r100.W/2
	endX := titleRect.X + 8
	y := (titleRect.Y + titleRect.H + r100.Y) / 2
	tt.Press(startX, y)
	tt.Move(endX, y)
	if !a.uiScale.dragging {
		t.Fatalf("expected dragging=true while pointer is held on slider")
	}
	if tt.HasText("自动 ·") {
		t.Fatalf("did not expect auto badge prefix while actively dragging slider, texts=%q", tt.Texts())
	}
	if gotZoom != 1.0 {
		t.Fatalf("expected zoom to stay 1.0 mid-drag to prevent jitter, got %v", gotZoom)
	}
	tt.Release(endX, y)
	tt.Frame()
	if a.uiScale.dragging {
		t.Fatalf("expected dragging=false after release")
	}
	if a.settings.UIScale < 0.70 || a.settings.UIScale >= 0.90 {
		t.Fatalf("expected dragged UIScale in [0.70, 0.90), got %v", a.settings.UIScale)
	}
	if loaded, err := a.store.LoadSettings(); err != nil || loaded.UIScale != a.settings.UIScale {
		t.Fatalf("expected persisted UIScale=%v, got %v err=%v", a.settings.UIScale, loaded.UIScale, err)
	}
	if gotZoom != a.settings.UIScale || gotContentW <= float32(panelWidth) {
		t.Fatalf("expected zoom=%v and zoomed contentW > %d, got zoom=%v contentW=%v", a.settings.UIScale, panelWidth, gotZoom, gotContentW)
	}

	// 拖拽中隐藏面板必须清除 dragging，避免下次显示时误提交草稿
	a.uiScale.dragging = true
	a.uiScale.draft = 125
	a.hidePanel()
	if a.uiScale.dragging {
		t.Fatalf("expected hidePanel to clear uiScale.dragging")
	}

	// 点击 100% 与 自动 按钮可准确切回
	if err := tt.Click("100%"); err != nil {
		t.Fatalf("click 100%% button: %v", err)
	}
	tt.Frame()
	if a.settings.UIScale != 1.0 || gotZoom != 1.0 {
		t.Fatalf("expected UIScale=1.0 and zoom=1.0, got scale=%v zoom=%v", a.settings.UIScale, gotZoom)
	}

	tt.Wheel(panelWidth/2, panelHeight/2, 0, 320)
	tt.Advance(250 * time.Millisecond)
	if err := tt.Click("自动"); err != nil {
		t.Fatalf("click 自动 button: %v", err)
	}
	tt.Frame()
	if a.settings.UIScale != 0 || gotZoom != 1.0 {
		t.Fatalf("expected UIScale=0 and zoom=1.0 after 自动, got scale=%v zoom=%v", a.settings.UIScale, gotZoom)
	}
}

func TestAppearanceLayoutAndThemeExchange(t *testing.T) {
	_, a := newTestAppWithStore(t)
	a.settingsPage.open = true
	a.expanded.general = true
	a.expanded.appearance = true
	tt := ui.NewTester(a.view, panelWidth, panelHeight)
	tt.SetLocale("zh-Hans")
	tt.Frame()

	// 1. 语言位于「常规与启动」分组下。
	if !tt.HasText("语言") || !tt.HasText("简体") {
		t.Fatalf("expected language option under general group, texts=%q", tt.Texts())
	}

	// 2. 「外观与主题」包含两段小节以及标题行右侧的导入/导出按钮。
	if err := tt.Click("常规与启动"); err != nil {
		t.Fatalf("collapse general group: %v", err)
	}
	tt.Advance(250 * time.Millisecond)
	if tt.HasText("语言") {
		t.Fatalf("did not expect language option inside appearance group, texts=%q", tt.Texts())
	}
	if !tt.HasText("主题与配色") || !tt.HasText("导入") || !tt.HasText("导出") {
		t.Fatalf("expected Theme & Colors section and import/export buttons, texts=%q", tt.Texts())
	}
	if _, ok := tt.Find("导入主题"); !ok {
		t.Fatalf("expected accessible label 导入主题 on import button")
	}
	if _, ok := tt.Find("导出当前主题"); !ok {
		t.Fatalf("expected accessible label 导出当前主题 on export button")
	}

	tt.Wheel(panelWidth/2, panelHeight/2, 0, 480)
	tt.Advance(250 * time.Millisecond)
	if !tt.HasText("显示与排版") {
		t.Fatalf("expected Display & Typography section inside appearance group, texts=%q", tt.Texts())
	}

	// 3. 导出当前主题为统一 theme.json，并导入 MixMusic 风格主题生成独立卡片后再删除。
	msgs := locales.In("zh-Hans")
	a.settings.Theme = "sakura"
	raw, defaultName, err := a.exportCurrentThemeJSON(msgs)
	if err != nil {
		t.Fatalf("exportCurrentThemeJSON: %v", err)
	}
	if defaultName != "sakura.theme.json" {
		t.Fatalf("unexpected default export name %q", defaultName)
	}
	exported, err := theme.ParseThemeManifest(raw)
	if err != nil {
		t.Fatalf("ParseThemeManifest(exported): %v", err)
	}
	if exported.ID != "sakura" || exported.Light["bg"] != "#fff5f7" || exported.Dark["bg"] != "#1c1218" || exported.Radius != "22px" {
		t.Fatalf("unexpected exported sakura manifest: %+v", exported)
	}

	imported, err := theme.ParseThemeManifest([]byte(`{
		"id": "paper-mint",
		"name": "Paper Mint",
		"author": "MixMusic",
		"scheme": "light",
		"colors": {
			"bg": "#f3f7f5",
			"surface": "#ffffff",
			"surface-2": "#e8f0ec",
			"surface-3": "#d7e4dd",
			"border": "rgba(30, 50, 42, 0.12)",
			"text": "#1d2a25",
			"text-muted": "#55665e",
			"accent": "#0c7a5d",
			"danger": "#c4383e"
		},
		"radius": "12px"
	}`))
	if err != nil {
		t.Fatalf("ParseThemeManifest(paper-mint): %v", err)
	}
	if err := a.applyImportedManifest(imported, msgs); err != nil {
		t.Fatalf("applyImportedManifest: %v", err)
	}
	tt.Wheel(panelWidth/2, panelHeight/2, 0, -60)
	tt.Advance(250 * time.Millisecond)

	if a.settings.Theme != "paper-mint" {
		t.Fatalf("expected active Theme=paper-mint, got %q", a.settings.Theme)
	}
	if loaded, err := a.store.LoadSettings(); err != nil || loaded.Theme != "paper-mint" {
		t.Fatalf("expected custom Theme=paper-mint preserved by LoadSettings, got %+v err=%v", loaded, err)
	}
	if !tt.HasText("Paper Mint") || !tt.HasText(`已导入主题「Paper Mint」`) {
		t.Fatalf("expected Paper Mint card and toast visible, texts=%q", tt.Texts())
	}
	if _, visible := tt.Find("删除自定义主题 Paper Mint"); visible {
		t.Fatalf("expected custom theme delete button hidden while card is not hovered")
	}

	cardRect, ok := tt.Find("选择主题 Paper Mint")
	if !ok {
		t.Fatalf("expected Paper Mint card rect")
	}
	tt.Move(cardRect.X+cardRect.W/2, cardRect.Y+cardRect.H/2)
	tt.Frame()
	delRect, ok := tt.Find("删除自定义主题 Paper Mint")
	if !ok {
		t.Fatalf("expected delete button visible on hover, texts=%q", tt.Texts())
	}
	checkRect, ok := tt.Find("✓")
	if !ok {
		t.Fatalf("expected active checkmark visible on Paper Mint card")
	}
	if delRect.X+delRect.W > checkRect.X {
		t.Fatalf("expected trash button to the left of top-right checkmark: del=%+v check=%+v", delRect, checkRect)
	}

	if err := tt.Click("删除自定义主题 Paper Mint"); err != nil {
		t.Fatalf("click delete custom theme: %v", err)
	}
	tt.Frame()
	if _, cardExists := tt.Find("选择主题 Paper Mint"); a.settings.Theme != "default" || cardExists || !tt.HasText(`已删除主题「Paper Mint」`) {
		t.Fatalf("expected fallback to default and Paper Mint card removed, theme=%q cardExists=%v texts=%q", a.settings.Theme, cardExists, tt.Texts())
	}
}

func TestCustomCardStyleRendersInMainListCleanly(t *testing.T) {
	st, a := newTestAppWithStore(t)
	if _, err := st.SaveText("First styled card", store.SaveOptions{}); err != nil {
		t.Fatalf("SaveText 1: %v", err)
	}
	if _, err := st.SaveText("Second styled card", store.SaveOptions{}); err != nil {
		t.Fatalf("SaveText 2: %v", err)
	}
	a.reload()

	m, err := theme.ParseThemeManifest([]byte(`{
		"id": "card-pro",
		"name": "Card Pro",
		"scheme": "dark",
		"colors": {
			"bg": "#080b16",
			"surface": "#11172a",
			"surface-hover": "#1a2340",
			"surface-pressed": "#222e52",
			"border": "#2a3b68",
			"text": "#f1f5f9",
			"text-muted": "#94a3b8",
			"accent": "#38bdf8"
		},
		"radius": "14px",
		"pill_controls": true,
		"chrome": {
			"rest_bg_mix": 0.05,
			"rest_border_alpha": 0.85,
			"hover_bg_accent_mix": 0.16,
			"hover_border_mix": 0.65,
			"border_gradient": { "from": "accent", "to": "#f43f8e", "alpha": 0.65, "angle": 90 },
			"inset_shadow": { "x": 0, "y": 1, "blur": 0, "color": "#ffffff", "alpha": 0.12 },
			"active_glow": { "x": 0, "y": 0, "blur": 10, "color": "accent", "alpha": 0.36 }
		},
		"card": {
			"gradient": { "from": "surface", "to": "surface-hover", "angle": 140 },
			"border_widths": [1, 1, 1, 3],
			"border_gradient": { "from": "accent", "to": "#f43f8e", "alpha": 0.70, "angle": 90 },
			"shadow": { "x": 0, "y": 4, "blur": 14, "color": "accent", "alpha": 0.14, "hover_alpha": 0.30 },
			"inset_shadow": { "x": 0, "y": 1, "blur": 0, "color": "#ffffff", "alpha": 0.12 },
			"hover_lift": -3
		},
		"card_actions": {
			"ghost_rest": true,
			"hover_bg_accent_mix": 0.22,
			"hover_border_mix": 0.75
		},
		"effects": {
			"layers": [
				{ "type": "radial", "anchor": "top-right", "x": "14%", "y": "10%", "radius": 260, "from": "accent", "to": "transparent", "alpha": 0.16 },
				{ "type": "radial", "anchor": "bottom-left", "x": "18%", "y": "14%", "radius": 240, "from": "#f43f8e", "to": "transparent", "alpha": 0.14 },
				{ "type": "sparkle", "anchor": "top-right", "x": 36, "y": 124, "radius": 7, "rotate": 20, "color": "accent", "alpha": 0.20 }
			]
		}
	}`))
	if err != nil {
		t.Fatalf("ParseThemeManifest(card-pro): %v", err)
	}
	if err := a.applyImportedManifest(m, locales.In("zh-Hans")); err != nil {
		t.Fatalf("applyImportedManifest: %v", err)
	}
	if a.themeMotion().CardHoverLift != -3 {
		t.Fatalf("expected CardHoverLift=-3, got %v", a.themeMotion().CardHoverLift)
	}

	tt := ui.NewTester(a.view, panelWidth, panelHeight)
	tt.Frame()
	if !tt.HasText("First styled card") || !tt.HasText("Second styled card") {
		t.Fatalf("expected clipboard cards rendered with custom CardStyle, texts=%q", tt.Texts())
	}
	styledImg := tt.Image()
	if styledImg == nil || styledImg.Bounds().Dx() != panelWidth || styledImg.Bounds().Dy() != panelHeight {
		t.Fatalf("unexpected headless image bounds: %v", styledImg)
	}
	textRect, ok := tt.Find("Second styled card")
	if !ok {
		t.Fatalf("expected Second styled card bounds")
	}
	// Verify card left/right border gradient pixels render visibly along the card edges.
	foundLeftCyan, foundRightMagenta := false, false
	yMid := int(textRect.Y + textRect.H/2)
	for x := max(0, int(textRect.X)); x <= min(panelWidth-1, int(textRect.X)+4); x++ {
		px := styledImg.RGBAAt(x, yMid)
		if px.A > 0 && int(px.B) > int(px.R)+20 && px.B >= 100 {
			foundLeftCyan = true
			break
		}
	}
	for x := max(0, int(textRect.X+textRect.W)-4); x <= min(panelWidth-1, int(textRect.X+textRect.W)); x++ {
		px := styledImg.RGBAAt(x, yMid)
		if px.A > 0 && int(px.R) > int(px.G)+20 && px.R >= 100 {
			foundRightMagenta = true
			break
		}
	}
	if !foundLeftCyan || !foundRightMagenta {
		t.Fatalf("expected left cyan (%v) and right magenta (%v) border gradient pixels at card edges (rect=%+v)", foundLeftCyan, foundRightMagenta, textRect)
	}

	// Exercise hover & selected transitions on styled cards.
	a.selected = 0
	tt.Move(panelWidth/2, 220)
	tt.Frame()
	tt.Advance(200 * time.Millisecond)
	if afterImg := tt.Image(); afterImg == nil || afterImg.Bounds() != styledImg.Bounds() {
		t.Fatalf("expected valid headless image after hover/select transition")
	}
}

func TestPreviewFadeSettingDefaultAndToggle(t *testing.T) {
	st, err := store.OpenStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()

	threeItem, err := st.SaveText("Three 1\nThree 2\nThree 3", store.SaveOptions{})
	if err != nil {
		t.Fatal(err)
	}
	sevenItem, err := st.SaveText("Line 1\nLine 2\nLine 3\nLine 4\nLine 5\nLine 6\nLine 7", store.SaveOptions{})
	if err != nil {
		t.Fatal(err)
	}

	a := newClipApp(st, nil)
	a.reload()
	if a.settings.PreviewFade {
		t.Fatalf("expected PreviewFade disabled by default")
	}

	// With PreviewFade disabled, overflowing previews skip overflow measurement cache
	// and clamp cleanly to 3 full lines (matching a 3-line card height with no half-line clip).
	mainTT := ui.NewTester(a.view, panelWidth, panelHeight)
	mainTT.Frame()
	if len(a.renderCache.overflow) != 0 {
		t.Fatalf("expected overflow measurement skipped when PreviewFade=false, got %d entries", len(a.renderCache.overflow))
	}
	threeRect, okThree := mainTT.Find(threeItem.Preview)
	sevenRect, okSeven := mainTT.Find(sevenItem.Preview)
	if !okThree || !okSeven {
		t.Fatalf("expected both 3-line and 7-line previews visible, okThree=%v okSeven=%v", okThree, okSeven)
	}
	if sevenRect.H != threeRect.H {
		t.Fatalf("expected PreviewFade=false to keep 3 lines cleanly without partial 4th line: threeH=%v sevenH=%v", threeRect.H, sevenRect.H)
	}

	// Toggle PreviewFade via Settings UI search and verify persistence + overflow measurement.
	a.settingsPage.open = true
	a.settingsSearch.open = true
	msgs := locales.In("zh-Hans")
	a.settingsSearch.query = msgs.SettingsPreviewFade()
	settingsTT := ui.NewTester(a.view, panelWidth, panelHeight)
	settingsTT.Frame()
	if err := settingsTT.Click(msgs.SettingsSwitchA11y(msgs.SettingsPreviewFade())); err != nil {
		t.Fatalf("click PreviewFade switch: %v", err)
	}
	settingsTT.Frame()
	a.flushPendingSettingsPersist()
	if !a.settings.PreviewFade {
		t.Fatalf("expected PreviewFade enabled after clicking switch")
	}
	loaded, err := st.LoadSettings()
	if err != nil || !loaded.PreviewFade {
		t.Fatalf("expected PreviewFade=true persisted, got %v (err=%v)", loaded.PreviewFade, err)
	}

	a.settingsPage.open = false
	mainTT.Frame()
	if len(a.renderCache.overflow) == 0 {
		t.Fatalf("expected overflow measurement populated when PreviewFade=true")
	}
	threeFadeRect, okThreeFade := mainTT.Find(threeItem.Preview)
	sevenFadeRect, okSevenFade := mainTT.Find(sevenItem.Preview)
	if !okThreeFade || !okSevenFade || sevenFadeRect.H <= threeFadeRect.H {
		t.Fatalf("expected PreviewFade=true to show ~3.55 lines taller than 3 lines: ok=(%v,%v) threeH=%v sevenH=%v", okThreeFade, okSevenFade, threeFadeRect.H, sevenFadeRect.H)
	}
}





