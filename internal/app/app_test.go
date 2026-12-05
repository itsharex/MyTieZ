package app

import (
	"image"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"mytiez/internal/store"
	"mytiez/internal/sys"
	"mytiez/locales"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
)

func TestViewInteractions(t *testing.T) {
	st, err := store.OpenStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()

	if _, err := st.SaveText("alpha snippet", store.SaveOptions{
		Deduplicate: true,
		SourceApp:   "Antigravity.exe",
		SourcePath:  `C:\Program Files\Antigravity\Antigravity.exe`,
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := st.UpsertFiles([]string{filepath.Join("C:\\", "work", "report.pdf")}); err != nil {
		t.Fatal(err)
	}

	a := newClipApp(st, nil)
	a.reload()

	tt := ui.NewTester(a.view, panelWidth, panelHeight)
	if a.selected != -1 {
		t.Fatalf("expected no card selected initially (selected=-1), got %d", a.selected)
	}
	if !tt.HasText("alpha snippet") || !tt.HasText("Antigravity.exe") || !tt.HasText("report.pdf") {
		t.Fatalf("expected initial items and source app in view, got texts: %q", tt.Texts())
	}

	tt.Key(0, ui.KeyDown)
	if a.selected != 0 {
		t.Fatalf("expected selected=0 after KeyDown, got %d", a.selected)
	}
	tt.Key(0, ui.KeyEscape)
	if a.selected != -1 {
		t.Fatalf("expected Escape to clear selection, got %d", a.selected)
	}

	if a.winPinned {
		t.Fatal("expected winPinned to default to false")
	}
	if err := tt.Click("固定窗口"); err != nil {
		t.Fatal(err)
	}
	if !a.winPinned {
		t.Fatal("expected winPinned to toggle to true after click")
	}
}

func TestScrollRevealControls(t *testing.T) {
	st, err := store.OpenStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()

	for i := 0; i < 15; i++ {
		if _, err := st.SaveText(
			string(rune('A'+i))+" clipboard entry line for scroll test",
			store.SaveOptions{Deduplicate: false},
		); err != nil {
			t.Fatal(err)
		}
	}

	cfg := store.DefaultSettings()
	cfg.PinSearchBox = false
	if err := st.SaveSettings(cfg); err != nil {
		t.Fatal(err)
	}

	a := newClipApp(st, nil)
	a.reload()
	tt := ui.NewTester(a.view, panelWidth, panelHeight)

	// 关闭显示搜索栏后默认收起
	if !a.controlsCollapsed || a.listScroll.Y != 0 {
		t.Fatalf("expected controls collapsed by default when PinSearchBox=false, got collapsed=%v scrollY=%v", a.controlsCollapsed, a.listScroll.Y)
	}

	// 在顶部向上滚动：展开搜索栏
	tt.Wheel(panelWidth/2, panelHeight/2, 0, -40)
	tt.Advance(250 * time.Millisecond)
	if a.controlsCollapsed || a.listScroll.Y != 0 {
		t.Fatalf("expected controls expanded after upward scroll at top, got collapsed=%v scrollY=%v", a.controlsCollapsed, a.listScroll.Y)
	}

	// 首次在顶部向下滚动：仅收起搜索栏并拦截本次列表滚动
	tt.Wheel(panelWidth/2, panelHeight/2, 0, 200)
	tt.Advance(250 * time.Millisecond)
	if !a.controlsCollapsed || a.listScroll.Y != 0 {
		t.Fatalf("expected controls collapsed at Y=0, got collapsed=%v scrollY=%v", a.controlsCollapsed, a.listScroll.Y)
	}

	// 继续向下滚动离开顶部
	tt.Wheel(panelWidth/2, panelHeight/2, 0, 200)
	tt.Advance(250 * time.Millisecond)
	if a.atTop || a.listScroll.Y <= hideScrollOffset {
		t.Fatalf("expected list scrolled away from top, got atTop=%v scrollY=%v", a.atTop, a.listScroll.Y)
	}

	// 滑回顶部后进入冷却期不立即展开，再次向上滚动才展开
	tt.Wheel(panelWidth/2, panelHeight/2, 0, -400)
	tt.Advance(250 * time.Millisecond)
	if !a.atTop || !a.controlsCollapsed {
		t.Fatalf("expected atTop=true and controls still collapsed right after reaching top, got atTop=%v collapsed=%v", a.atTop, a.controlsCollapsed)
	}
	tt.Wheel(panelWidth/2, panelHeight/2, 0, -40)
	tt.Advance(250 * time.Millisecond)
	if a.controlsCollapsed || a.listScroll.Y != 0 {
		t.Fatalf("expected controls expanded at Y=0, got collapsed=%v scrollY=%v", a.controlsCollapsed, a.listScroll.Y)
	}

	// 再次下滑收起后，Ctrl+F 可直接展开搜索栏
	tt.Wheel(panelWidth/2, panelHeight/2, 0, 200)
	tt.Advance(250 * time.Millisecond)
	if !a.controlsCollapsed {
		t.Fatalf("expected controls collapsed before Ctrl+F")
	}
	tt.Key(ui.Ctrl, ui.KeyF)
	tt.Advance(250 * time.Millisecond)
	if a.controlsCollapsed {
		t.Fatalf("expected Ctrl+F to expand search controls")
	}
}

func TestNewItemAppearsAtTop(t *testing.T) {
	st, err := store.OpenStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()

	for i := 0; i < 12; i++ {
		if _, err := st.SaveText(
			string(rune('A'+i))+" existing entry",
			store.SaveOptions{Deduplicate: false},
		); err != nil {
			t.Fatal(err)
		}
		time.Sleep(2 * time.Millisecond)
	}

	a := newClipApp(st, nil)
	a.reload()
	tt := ui.NewTester(a.view, panelWidth, panelHeight)

	if _, err := st.SaveText("brand new top entry", store.SaveOptions{Deduplicate: false}); err != nil {
		t.Fatal(err)
	}
	a.reload()
	a.listScroll.Y = 0
	a.list.ScrollTo(0, ui.Start)
	tt.Frame()
	tt.Advance(250 * time.Millisecond)

	if a.listScroll.Y != 0 || !tt.HasText("brand new top entry") {
		t.Fatalf("expected new top entry visible at Y=0, scrollY=%v texts=%q", a.listScroll.Y, tt.Texts())
	}
}

func TestRichTextPreviewAndFilter(t *testing.T) {
	st, err := store.OpenStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()

	if _, err := st.UpsertText("plain only item"); err != nil {
		t.Fatal(err)
	}
	cfHTML := "Version:0.9\r\nStartHTML:000000\r\n<!--StartFragment--><style>.x{color:pink}</style><b>Bold</b> <span style=\"color:#dc2626\">Red</span> <u>Line</u><!--EndFragment-->"
	if _, err := st.SaveText("Bold Red Line", store.SaveOptions{
		Deduplicate: true,
		HTML:        cfHTML,
	}); err != nil {
		t.Fatal(err)
	}

	spans := parseHTMLPreviewSpans(cfHTML, myTiezLightTheme)
	if len(spans) < 3 || spans[0].Weight != 700 || spans[0].Text != "Bold" {
		t.Fatalf("unexpected parsed rich spans: %+v", spans)
	}

	// Verify UTF-16LE clipboard HTML decodes cleanly.
	utf16HTML := `<div class="title"><h1><b>MyGO</b> 标题</h1></div>`
	utf16Bytes := make([]byte, 0, len(utf16HTML)*2)
	for _, r := range utf16HTML {
		utf16Bytes = append(utf16Bytes, byte(r), byte(r>>8))
	}
	if decoded := decodeClipboardHTML(utf16Bytes); decoded != utf16HTML {
		t.Fatalf("expected decoded UTF-16LE HTML %q, got %q", utf16HTML, decoded)
	}
	uSpans := parseHTMLPreviewSpans(string(utf16Bytes), myTiezLightTheme)
	if len(uSpans) != 1 || uSpans[0].Weight != 700 || uSpans[0].Text != "MyGO 标题" {
		t.Fatalf("unexpected UTF-16LE rich spans: %+v", uSpans)
	}

	// Verify leading plain text before an inline tag survives CF_HTML header stripping.
	prefixedHTML := `感源自 <a href="https://github.com/jimuzhe/tiez-clipboard">tiez-clipboard</a>。`
	cfPrefixSpans := parseHTMLPreviewSpans("Version:0.9\r\nStartHTML:000080\r\nEndHTML:000160\r\n"+prefixedHTML, myTiezLightTheme)
	if len(cfPrefixSpans) != 3 || cfPrefixSpans[0].Text != "感源自 " || cfPrefixSpans[1].Text != "tiez-clipboard" || !cfPrefixSpans[1].Underline || cfPrefixSpans[2].Text != "。" {
		t.Fatalf("expected CF_HTML headers stripped without losing leading text, got %+v", cfPrefixSpans)
	}
	if _, err := st.SaveText("感源自 tiez-clipboard。", store.SaveOptions{
		Deduplicate: true,
		HTML:        prefixedHTML,
	}); err != nil {
		t.Fatal(err)
	}

	a := newClipApp(st, nil)
	a.reload()
	tt := ui.NewTester(a.view, panelWidth, panelHeight)

	if err := tt.Click("富文本"); err != nil {
		t.Fatal(err)
	}
	if a.currentKind() != store.KindRichText || tt.HasText("plain only item") || !tt.HasText("Bold") || !tt.HasText("tiez-clipboard") {
		t.Fatalf("expected rich_text filter result, kind=%q texts=%q", a.currentKind(), tt.Texts())
	}
}

func TestCardTagsInteractions(t *testing.T) {
	st, err := store.OpenStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()

	if _, err := st.UpsertText("first tagged entry"); err != nil {
		t.Fatal(err)
	}
	if _, err := st.UpsertText("second plain entry"); err != nil {
		t.Fatal(err)
	}

	a := newClipApp(st, nil)
	a.reload()
	tt := ui.NewTester(a.view, panelWidth, panelHeight)

	if err := tt.Click("标签"); err != nil {
		t.Fatal(err)
	}
	if a.tags.editingID == 0 || !tt.HasText("添加") {
		t.Fatalf("expected inline tag editor visible, editingID=%d texts=%q", a.tags.editingID, tt.Texts())
	}
	if err := tt.Click("标签输入框"); err != nil {
		t.Fatal(err)
	}
	tt.Type("工作")
	tt.Key(0, ui.KeyEnter)
	if len(a.items[0].Tags) != 1 || a.items[0].Tags[0] != "工作" {
		t.Fatalf("expected tag 工作 added on Enter, got %#v", a.items[0].Tags)
	}

	if err := tt.Click("完成标签编辑"); err != nil {
		t.Fatal(err)
	}
	if err := tt.Click("#工作"); err != nil {
		t.Fatal(err)
	}
	if a.query != "#工作" || !tt.HasText("second plain entry") || tt.HasText("first tagged entry") {
		t.Fatalf("expected tag filter #工作, query=%q texts=%q", a.query, tt.Texts())
	}

	// 多标签折叠为 +N 并通过搜索标签浮层筛选
	if err := tt.Click("#工作"); err != nil {
		t.Fatal(err)
	}
	if _, err := st.UpdateTags(a.items[0].ID, []string{"工作", "一个非常非常长的标签名称用于测试预算", "第三个标签", "第四个标签", "第五个标签"}); err != nil {
		t.Fatal(err)
	}
	a.reload()
	tt.Frame()
	if err := tt.Click("展开全部标签"); err != nil {
		t.Fatal(err)
	}
	if a.tags.editingID != a.items[0].ID || !tt.HasText("第五个标签") {
		t.Fatalf("expected clicking +N to open full tag editor, editingID=%d texts=%q", a.tags.editingID, tt.Texts())
	}
	if err := tt.Click("完成标签编辑"); err != nil {
		t.Fatal(err)
	}
	if err := tt.Click("搜索剪贴板"); err != nil {
		t.Fatal(err)
	}
	if err := tt.Click("筛选标签 第五个标签"); err != nil {
		t.Fatal(err)
	}
	if a.query != "#第五个标签" || !tt.HasText("second plain entry") || tt.HasText("first tagged entry") {
		t.Fatalf("expected popover tag filter #第五个标签, query=%q texts=%q", a.query, tt.Texts())
	}
}

func TestFollowMouseTarget(t *testing.T) {
	workArea := mygo.Rectangle{X: 0, Y: 0, Width: 1920, Height: 1040}
	tight := mygo.Rectangle{X: 100, Y: 50, Width: 500, Height: 600}
	tiny := mygo.Rectangle{X: 100, Y: 50, Width: 360, Height: 500}
	w, h := 400, 560

	cases := []struct {
		anchor string
		cursor mygo.Point
		area   mygo.Rectangle
		wantX  int
		wantY  int
	}{
		{"top_left", mygo.Point{X: 960, Y: 200}, workArea, 960, 200},
		{"top_left", mygo.Point{X: 960, Y: 900}, workArea, 960, 900 - h},
		{"top_left", mygo.Point{X: 2, Y: 200}, workArea, 8, 200},
		{"top_left", mygo.Point{X: 1700, Y: 900}, workArea, 1920 - w - 8, 900 - h},
		{"side_center", mygo.Point{X: 960, Y: 500}, workArea, 960, 500 - h/2},
		{"side_center", mygo.Point{X: 1700, Y: 500}, workArea, 1700 - w, 500 - h/2},
		{"side_center", mygo.Point{X: 960, Y: 100}, workArea, 960, 8},
		{"side_center", mygo.Point{X: 350, Y: 350}, tight, 100 + 500 - w - 8, 350 - h/2},
		{"vertical_center", mygo.Point{X: 960, Y: 200}, workArea, 960 - w/2, 200},
		{"vertical_center", mygo.Point{X: 960, Y: 900}, workArea, 960 - w/2, 900 - h},
		{"vertical_center", mygo.Point{X: 100, Y: 200}, workArea, 8, 200},
		{"vertical_center", mygo.Point{X: 250, Y: 250}, tiny, 100, 50},
	}
	for _, tc := range cases {
		if x, y := followMouseTarget(tc.anchor, tc.cursor, w, h, tc.area); x != tc.wantX || y != tc.wantY {
			t.Fatalf("%s at %+v: expected (%d, %d), got (%d, %d)", tc.anchor, tc.cursor, tc.wantX, tc.wantY, x, y)
		}
	}
}

func TestAdaptivePanelSizeAndAutoUIScale(t *testing.T) {
	// Windows 2K 屏幕（WorkArea 高度 1400）保持默认 400x480（不到半屏）与 1.0 缩放
	qhdArea := mygo.Rectangle{X: 0, Y: 0, Width: 2560, Height: 1400}
	if w, h := adaptivePanelSize(panelWidth, panelHeight, qhdArea); w != panelWidth || h != panelHeight {
		t.Fatalf("expected QHD screen default %dx%d, got %dx%d", panelWidth, panelHeight, w, h)
	}
	// Windows 1080p 屏幕（WorkArea 高度 1040）严格限制在半屏以内（<= 46% = 478）
	fhdArea := mygo.Rectangle{X: 0, Y: 0, Width: 1920, Height: 1040}
	if w, h := adaptivePanelSize(panelWidth, panelHeight, fhdArea); w != panelWidth || h != 478 {
		t.Fatalf("expected FHD screen default clamped to 400x478 (<50%%), got %dx%d", w, h)
	}
	if s := autoUIScaleForWorkArea("windows", fhdArea); s != 1.0 {
		t.Fatalf("expected windows standard screen auto scale 1.0, got %v", s)
	}
	if s := autoUIScaleForWorkArea("darwin", fhdArea); s != 0.88 {
		t.Fatalf("expected darwin standard screen auto scale 0.88, got %v", s)
	}

	// 小尺寸或高缩放屏幕（例如 1080p@150% = 1280x680 工作区）自动限制在半屏内并收紧缩放
	compactArea := mygo.Rectangle{X: 0, Y: 0, Width: 1280, Height: 680}
	w, h := adaptivePanelSize(panelWidth, panelHeight, compactArea)
	if w != panelWidth || h != 312 {
		t.Fatalf("expected compact screen clamped height 400x312 (<50%%), got %dx%d", w, h)
	}
	if s := autoUIScaleForWorkArea("windows", compactArea); s != 0.90 {
		t.Fatalf("expected compact windows screen auto scale 0.90, got %v", s)
	}

	// 超大保存尺寸切换到小屏幕时必须回落到工作区内
	cw, ch := adaptivePanelSize(900, 900, mygo.Rectangle{X: 0, Y: 0, Width: 800, Height: 600})
	if cw != 784 || ch != 576 {
		t.Fatalf("expected clamped oversized window (784, 576), got (%d, %d)", cw, ch)
	}
}

func TestI18nLocales(t *testing.T) {
	st, err := store.OpenStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()

	a := newClipApp(st, nil)
	a.reload()
	tt := ui.NewTester(a.view, panelWidth, panelHeight)

	tt.SetLocale("zh-Hans")
	if !tt.HasText("暂无剪贴板记录") || !tt.HasText("富文本") {
		t.Fatalf("expected zh-Hans texts, got %q", tt.Texts())
	}
	tt.SetLocale("zh-Hant")
	if !tt.HasText("暫無剪貼簿紀錄") || !tt.HasText("程式碼") {
		t.Fatalf("expected zh-Hant texts, got %q", tt.Texts())
	}
	tt.SetLocale("en")
	if !tt.HasText("No clipboard history") || !tt.HasText("Rich Text") {
		t.Fatalf("expected en texts, got %q", tt.Texts())
	}
	if err := tt.Click("Settings"); err != nil {
		t.Fatal(err)
	}
	tt.Advance(250 * time.Millisecond)
	if !tt.HasText("General") || !tt.HasText("Appearance") || !tt.HasText("Default Apps") {
		t.Fatalf("expected en settings groups, got %q", tt.Texts())
	}
}

func TestClearUnpinnedModalConfirm(t *testing.T) {
	st, err := store.OpenStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()

	pinned, err := st.UpsertText("pinned keep")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := st.TogglePin(pinned.ID); err != nil {
		t.Fatal(err)
	}
	tagged, err := st.UpsertText("tagged keep")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := st.UpdateTags(tagged.ID, []string{"保留"}); err != nil {
		t.Fatal(err)
	}
	if _, err := st.UpsertText("unpinned drop"); err != nil {
		t.Fatal(err)
	}

	a := newClipApp(st, nil)
	a.reload()
	tt := ui.NewTester(a.view, panelWidth, panelHeight)
	tt.SetLocale("zh-Hans")

	if err := tt.Click("清空记录"); err != nil {
		t.Fatal(err)
	}
	if !a.confirm.clearUnpinned || len(a.items) != 3 {
		t.Fatalf("expected modal open without clearing yet, open=%v len=%d", a.confirm.clearUnpinned, len(a.items))
	}
	// Destructive button must not take default focus; Enter cancels safely.
	tt.Key(0, ui.KeyEnter)
	if a.confirm.clearUnpinned || len(a.items) != 3 {
		t.Fatalf("expected Enter to cancel destructive clear modal without deleting, open=%v len=%d", a.confirm.clearUnpinned, len(a.items))
	}

	if err := tt.Click("清空记录"); err != nil {
		t.Fatal(err)
	}
	if err := tt.Click("取消"); err != nil {
		t.Fatal(err)
	}
	if a.confirm.clearUnpinned || len(a.items) != 3 {
		t.Fatalf("expected modal closed and items preserved, open=%v len=%d", a.confirm.clearUnpinned, len(a.items))
	}

	if err := tt.Click("清空记录"); err != nil {
		t.Fatal(err)
	}
	if err := tt.Click("清空"); err != nil {
		t.Fatal(err)
	}
	if a.confirm.clearUnpinned || len(a.items) != 2 {
		t.Fatalf("expected pinned and tagged items kept after confirm, open=%v items=%+v", a.confirm.clearUnpinned, a.items)
	}
}

func TestClearAllModalConfirm(t *testing.T) {
	st, err := store.OpenStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()

	pinned, err := st.UpsertText("pinned drop")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := st.TogglePin(pinned.ID); err != nil {
		t.Fatal(err)
	}
	tagged, err := st.UpsertText("tagged drop")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := st.UpdateTags(tagged.ID, []string{"保留"}); err != nil {
		t.Fatal(err)
	}
	if _, err := st.UpsertText("unpinned drop"); err != nil {
		t.Fatal(err)
	}

	a := newClipApp(st, nil)
	a.reload()
	tt := ui.NewTester(a.view, panelWidth, panelHeight)
	tt.SetLocale("zh-Hans")

	if err := tt.Click("设置"); err != nil {
		t.Fatal(err)
	}
	tt.Advance(250 * time.Millisecond)
	tt.Wheel(panelWidth/2, panelHeight/2, 0, 120)
	tt.Advance(250 * time.Millisecond)
	if err := tt.Click("数据管理"); err != nil {
		t.Fatal(err)
	}
	tt.Advance(250 * time.Millisecond)
	tt.Wheel(panelWidth/2, panelHeight/2, 0, 240)
	tt.Advance(250 * time.Millisecond)
	if err := tt.Click("清空全部"); err != nil {
		t.Fatal(err)
	}
	if !a.confirm.clearAll || len(a.items) != 3 {
		t.Fatalf("expected clear-all modal open without clearing yet, open=%v len=%d", a.confirm.clearAll, len(a.items))
	}
	if !tt.HasText("清空全部记录？") {
		t.Fatalf("expected clear-all modal title, got %q", tt.Texts())
	}

	// Escape should dismiss only the global modal and keep settings open.
	tt.Key(0, ui.KeyEscape)
	if a.confirm.clearAll || !a.showSettings || len(a.items) != 3 {
		t.Fatalf("expected Escape to dismiss modal while keeping settings open and items intact, open=%v showSettings=%v len=%d",
			a.confirm.clearAll, a.showSettings, len(a.items))
	}

	if err := tt.Click("清空全部"); err != nil {
		t.Fatal(err)
	}
	// Destructive button must not take default focus; Enter cancels safely.
	tt.Key(0, ui.KeyEnter)
	if a.confirm.clearAll || len(a.items) != 3 {
		t.Fatalf("expected Enter to cancel destructive clear-all modal, open=%v len=%d", a.confirm.clearAll, len(a.items))
	}

	if err := tt.Click("清空全部"); err != nil {
		t.Fatal(err)
	}
	if err := tt.Click("取消"); err != nil {
		t.Fatal(err)
	}
	if a.confirm.clearAll || len(a.items) != 3 {
		t.Fatalf("expected modal closed and items preserved on cancel, open=%v len=%d", a.confirm.clearAll, len(a.items))
	}

	if err := tt.Click("清空全部"); err != nil {
		t.Fatal(err)
	}
	if err := tt.Click("确认清空全部"); err != nil {
		t.Fatal(err)
	}
	if a.confirm.clearAll || len(a.items) != 0 {
		t.Fatalf("expected all items including pinned and tagged cleared after confirm, open=%v items=%+v", a.confirm.clearAll, a.items)
	}
}

func TestTabsAndSearchBehavior(t *testing.T) {
	st, err := store.OpenStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()

	tagged, err := st.UpsertText("alpha demo note")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := st.UpdateTags(tagged.ID, []string{"工作"}); err != nil {
		t.Fatal(err)
	}
	if _, err := st.UpsertText("https://example.com/demo"); err != nil {
		t.Fatal(err)
	}
	if _, err := st.UpsertText("const demo = 1; return demo;"); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 10; i++ {
		if _, err := st.SaveText(
			string(rune('A'+i))+" extra plain row",
			store.SaveOptions{Deduplicate: false},
		); err != nil {
			t.Fatal(err)
		}
	}

	a := newClipApp(st, nil)
	a.reload()
	tt := ui.NewTester(a.view, panelWidth, panelHeight)
	tt.SetLocale("zh-Hans")

	if a.filterIdx != 0 || tt.HasText("筛选标签 工作") {
		t.Fatalf("expected initial filterIdx=0 and tag popover closed, filterIdx=%d", a.filterIdx)
	}

	// 选中“文本”再聚焦搜索框弹出标签浮层，输入关键词后跨 Tab 切换即时过滤
	if err := tt.Click("文本"); err != nil {
		t.Fatal(err)
	}
	if err := tt.Click("搜索剪贴板"); err != nil {
		t.Fatal(err)
	}
	if !tt.HasText("筛选标签 工作") {
		t.Fatalf("expected tag popover visible on empty focused search, texts=%q", tt.Texts())
	}
	tt.Type("demo")
	if tt.HasText("筛选标签 工作") || !tt.HasText("alpha demo note") || tt.HasText("https://example.com/demo") {
		t.Fatalf("expected text tab to show text hit and hide popover, texts=%q", tt.Texts())
	}
	if err := tt.Click("链接"); err != nil {
		t.Fatal(err)
	}
	if !tt.HasText("https://example.com/demo") || tt.HasText("alpha demo note") {
		t.Fatalf("expected link tab hit, texts=%q", tt.Texts())
	}
	if err := tt.Click("代码"); err != nil {
		t.Fatal(err)
	}
	if !tt.HasText("const demo = 1; return demo;") || tt.HasText("https://example.com/demo") {
		t.Fatalf("expected code tab hit, texts=%q", tt.Texts())
	}
	// 再次点击“代码”取消选中回到全部
	if err := tt.Click("代码"); err != nil {
		t.Fatal(err)
	}
	if a.filterIdx != 0 || !tt.HasText("alpha demo note") || !tt.HasText("https://example.com/demo") {
		t.Fatalf("expected all search hits after deselecting tab, filterIdx=%d", a.filterIdx)
	}

	// 滚动后点击清除搜索应回到顶部并收起标签浮层
	tt.Wheel(panelWidth/2, panelHeight/2, 0, 120)
	tt.Advance(250 * time.Millisecond)
	if err := tt.Click("清除搜索"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if a.query != "" || a.listScroll.Y != 0 || !a.atTop || a.controlsCollapsed || tt.HasText("筛选标签 工作") {
		t.Fatalf("expected search cleared at top with popover closed, query=%q scrollY=%v atTop=%v collapsed=%v", a.query, a.listScroll.Y, a.atTop, a.controlsCollapsed)
	}
}

func TestNoFocusModeAndRoutedSearch(t *testing.T) {
	st, err := store.OpenStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()

	if _, err := st.UpsertText("微信聊天记录"); err != nil {
		t.Fatal(err)
	}
	if _, err := st.UpsertText("second item"); err != nil {
		t.Fatal(err)
	}

	a := newClipApp(st, nil)
	a.reload()
	tt := ui.NewTester(a.view, panelWidth, panelHeight)

	// 1. 设置页开启不抢焦点并验证输入场景自动恢复激活
	if err := tt.Click("设置"); err != nil {
		t.Fatal(err)
	}
	tt.Advance(250 * time.Millisecond)
	if err := tt.Click("窗口行为"); err != nil {
		t.Fatal(err)
	}
	tt.Advance(250 * time.Millisecond)
	if err := tt.Click("切换不抢焦点 (实验性)"); err != nil {
		t.Fatal(err)
	}
	if !a.settings.NoFocusMode || !a.noActivate.active {
		t.Fatalf("expected NoFocusMode and noActivate.active true")
	}
	if err := tt.Click("返回"); err != nil {
		t.Fatal(err)
	}
	tt.Advance(250 * time.Millisecond)

	// 2. 键盘路由激活时点击搜索框与拼音输入全程保持 no-activate
	a.noActivate.stopKeyRouter = func() {}
	a.onSearchBoxPointerDown()
	if !a.noActivate.active || !a.noActivate.routedSearch {
		t.Fatalf("expected routed search without activating panel")
	}
	a.applyRoutedKey(sys.RoutedKey{VK: 'W', Text: "w"})
	a.applyRoutedKey(sys.RoutedKey{VK: 'X', Text: "x"})
	a.applyRoutedKey(sys.RoutedKey{VK: 'A', Text: "a"})
	a.applyRoutedKey(sys.RoutedKey{VK: vkBack})
	a.stopSearchTimer()
	a.reload()
	if a.query != "wx" || len(a.items) != 1 || a.items[0].Text != "微信聊天记录" {
		t.Fatalf("expected pinyin routed search hit, query=%q items=%+v", a.query, a.items)
	}
	a.applyRoutedKey(sys.RoutedKey{VK: vkDown})
	if a.selected != 0 {
		t.Fatalf("expected selected=0 after vkDown, got %d", a.selected)
	}
	a.applyRoutedKey(sys.RoutedKey{VK: vkEscape})
	if a.query != "" || a.noActivate.routedSearch || !a.noActivate.active {
		t.Fatalf("expected query cleared and no-focus preserved")
	}

	// 3. 无键盘路由时点击搜索框或打开标签编辑应回退为激活窗口
	a.stopKeyRouting()
	a.onSearchBoxPointerDown()
	if a.noActivate.active {
		t.Fatal("expected fallback to activatePanelForInput when key router is inactive")
	}
	a.setPanelNoActivate(true)
	a.toggleTagEditor(a.items[0].ID)
	if a.noActivate.active {
		t.Fatal("expected opening tag editor to clear noActivate.active")
	}
}

func TestEdgeDockingAndImageGeometry(t *testing.T) {
	workArea := mygo.Rectangle{X: 0, Y: 0, Width: 1920, Height: 1040}
	if got := detectEdgeDock(mygo.Rectangle{X: 300, Y: 200, Width: 400, Height: 660}, workArea, edgeDockThreshold); got != dockNone {
		t.Fatalf("expected center window dockNone, got %v", got)
	}

	topWin := mygo.Rectangle{X: 300, Y: 3, Width: 400, Height: 660}
	if got := detectEdgeDock(topWin, workArea, edgeDockThreshold); got != dockTop {
		t.Fatalf("expected dockTop, got %v", got)
	}
	dx, dy := dockedWindowPosition(dockTop, topWin, workArea, edgeDockHideSize)
	dockedTopRect := mygo.Rectangle{X: dx, Y: dy, Width: 400, Height: 660}
	if !isCursorInDockedSliver(dockTop, mygo.Point{X: 450, Y: 2}, dockedTopRect, workArea, edgeDockHoverSliver) {
		t.Fatalf("expected cursor inside top docked sliver")
	}
	if ux, uy := undockedWindowPosition(dockTop, dockedTopRect, workArea); ux != 300 || uy != 0 {
		t.Fatalf("unexpected undocked top pos (%d, %d)", ux, uy)
	}
	if got := detectEdgeDock(mygo.Rectangle{X: 4, Y: 120, Width: 400, Height: 660}, workArea, edgeDockThreshold); got != dockLeft {
		t.Fatalf("expected dockLeft, got %v", got)
	}
	if got := detectEdgeDock(mygo.Rectangle{X: 1516, Y: 120, Width: 400, Height: 660}, workArea, edgeDockThreshold); got != dockRight {
		t.Fatalf("expected dockRight, got %v", got)
	}

	a := newClipApp(nil, nil)
	wideBmp := ui.NewBitmap(image.NewRGBA(image.Rect(0, 0, 1200, 200)))
	for _, winW := range []int{minPanelWidth, panelWidth, 520} {
		a.settings.WindowWidth = winW
		maxW := a.cardContentWidth()
		w, h := fitImageSize(wideBmp, maxW, 100)
		if w > maxW || h <= 0 || h > 100 {
			t.Fatalf("winW=%d: unexpected fitted size (%.1f, %.1f) for maxW=%.1f", winW, w, h, maxW)
		}
	}
}

func TestSaveAsyncSerializesAndDeduplicates(t *testing.T) {
	st, err := store.OpenStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()

	a := newClipApp(st, nil)
	firstStarted := make(chan struct{})
	releaseFirst := make(chan struct{})
	var active atomic.Int32
	var maxActive atomic.Int32
	done := make(chan struct{})

	recordActive := func() func() {
		cur := active.Add(1)
		for {
			prev := maxActive.Load()
			if cur <= prev || maxActive.CompareAndSwap(prev, cur) {
				break
			}
		}
		return func() { active.Add(-1) }
	}

	a.saveAsync(func() (int64, error) {
		defer recordActive()()
		close(firstStarted)
		<-releaseFirst
		it, err := st.SaveText("first-item", store.SaveOptions{Deduplicate: true})
		return it.ID, err
	})
	<-firstStarted

	for i := 0; i < 4; i++ {
		a.saveAsync(func() (int64, error) {
			defer recordActive()()
			it, err := st.SaveText("first-item", store.SaveOptions{Deduplicate: true})
			return it.ID, err
		})
	}
	for i := 0; i < 4; i++ {
		idx := i
		a.saveAsync(func() (int64, error) {
			defer recordActive()()
			it, err := st.SaveText("second-item", store.SaveOptions{Deduplicate: true})
			if idx == 3 {
				close(done)
			}
			return it.ID, err
		})
	}
	close(releaseFirst)

	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("timed out waiting for saveAsync queue to drain")
	}

	if got := maxActive.Load(); got != 1 {
		t.Fatalf("expected saveAsync tasks to execute serially (maxActive=1), got %d", got)
	}

	items, err := st.List("", "", 20)
	if err != nil {
		t.Fatal(err)
	}
	if len(items) != 2 || items[0].Text != "second-item" || items[1].Text != "first-item" {
		t.Fatalf("expected FIFO deduplicated [second-item, first-item], got %+v", items)
	}
}

func TestAppHelpersAndSecurity(t *testing.T) {
	if err := runWithTimeout(50*time.Millisecond, func() error { return nil }); err != nil {
		t.Fatalf("expected nil error on fast task, got %v", err)
	}
	if err := runWithTimeout(20*time.Millisecond, func() error {
		time.Sleep(80 * time.Millisecond)
		return nil
	}); err == nil {
		t.Fatal("expected timeout error on slow task")
	}

	if !isHTTPURL("https://example.com/a?b=1") || !isHTTPURL("http://localhost:8080") {
		t.Fatal("expected http/https URLs recognized")
	}
	if isHTTPURL("ftp://example.com") || isHTTPURL("file:///C:/Windows/System32/cmd.exe") || isBareWWWURL("ms-msdt:/id") {
		t.Fatal("expected non-http URI schemes rejected")
	}
	if !isBareWWWURL("www.example.com/docs") {
		t.Fatal("expected www. prefix recognized")
	}
	if got := openAppDisplayName(locales.In(""), ""); got != "系统默认" {
		t.Fatalf("expected empty app path to display 系统默认, got %q", got)
	}
	if got := openAppDisplayName(locales.In(""), `C:\Program Files\Notepad++\notepad++.exe`); got != "notepad++" {
		t.Fatalf("expected exe suffix stripped, got %q", got)
	}

	rawHTML := `<div onclick="alert(1)"><script>evil()</script><iframe src="https://x.test"></iframe><a href="javascript:alert(2)">bad</a><a href="https://example.com">ok</a></div>`
	clean := sanitizeHTMLForExternalOpen(rawHTML)
	for _, forbidden := range []string{"<script", "<iframe", "onclick", "javascript:"} {
		if strings.Contains(strings.ToLower(clean), forbidden) {
			t.Fatalf("expected %q stripped from sanitized HTML, got %q", forbidden, clean)
		}
	}
	if !strings.Contains(clean, "https://example.com") {
		t.Fatalf("expected safe link preserved, got %q", clean)
	}
	if got := truncateUTF8Bytes("中文测试ABC", 5); got != "中" {
		t.Fatalf("expected UTF-8 safe truncation to %q, got %q", "中", got)
	}

	a := newClipApp(nil, nil)
	p := filepath.Join(t.TempDir(), "MyTieZ_entry_42.txt")
	if err := os.WriteFile(p, []byte("tmp"), 0o600); err != nil {
		t.Fatal(err)
	}
	a.trackTempFile(p)
	a.cleanupTempFiles()
	if _, err := os.Stat(p); !os.IsNotExist(err) {
		t.Fatalf("expected tracked temp file removed on cleanup, err=%v", err)
	}
}

func TestPinnedBadgeRemovedAndDragReorder(t *testing.T) {
	st, a := newTestAppWithStore(t)
	i1, _ := st.SaveText("pinned one", store.SaveOptions{})
	i2, _ := st.SaveText("pinned two", store.SaveOptions{})
	i3, _ := st.SaveText("unpinned three", store.SaveOptions{})
	_, _ = st.TogglePin(i1.ID)
	_, _ = st.TogglePin(i2.ID)
	a.reload()

	tt := ui.NewTester(a.view, panelWidth, panelHeight)
	msgs := locales.In("zh-Hans")
	for _, info := range tt.AccessAll() {
		if info.Role == ui.RoleText && info.Name == msgs.CardPinned() {
			t.Fatalf("expected %q text badge removed from pinned cards, found %+v", msgs.CardPinned(), info)
		}
	}
	if a.list.Reorder != nil {
		t.Fatalf("expected list.Reorder nil so unpinned cards are never draggable")
	}

	if !a.list.KeepOffset {
		t.Fatalf("expected list.KeepOffset=true so pinned reorder keeps scroll position")
	}

	// Pointer-drag on unpinned card starts native drag-out without reordering pinned items.
	unpinnedRect, ok := tt.Find("unpinned three")
	if !ok {
		t.Fatalf("expected unpinned three in view")
	}
	pinnedTwoRect, ok := tt.Find("pinned two")
	if !ok {
		t.Fatalf("expected pinned two in view")
	}
	tt.Press(unpinnedRect.X+20, unpinnedRect.Y+unpinnedRect.H/2)
	tt.Move(pinnedTwoRect.X+20, pinnedTwoRect.Y+2)
	if !a.draggingOut {
		t.Fatalf("expected dragging unpinned card to start native drag-out")
	}
	tt.Key(0, ui.KeyEscape)
	tt.Release(pinnedTwoRect.X+20, pinnedTwoRect.Y+2)
	if a.draggingOut {
		t.Fatalf("expected Escape to cancel native drag-out")
	}
	if a.items[0].ID != i2.ID || a.items[1].ID != i1.ID || a.items[2].ID != i3.ID {
		t.Fatalf("expected dragging unpinned card not to reorder pinned items, got [%d,%d,%d]", a.items[0].ID, a.items[1].ID, a.items[2].ID)
	}

	// Pointer-drag on pinned card also supports native drag-out (coexisting with pinnedCardDrag).
	pinnedOneRect, ok := tt.Find("pinned one")
	if !ok {
		t.Fatalf("expected pinned one in view")
	}
	tt.Press(pinnedTwoRect.X+20, pinnedTwoRect.Y+pinnedTwoRect.H/2)
	tt.Move(pinnedOneRect.X+20, pinnedOneRect.Y+pinnedOneRect.H/2)
	if !a.draggingOut {
		t.Fatalf("expected dragging pinned card to support native drag-out")
	}
	tt.Key(0, ui.KeyEscape)
	tt.Release(pinnedOneRect.X+20, pinnedOneRect.Y+pinnedOneRect.H/2)

	// Reordering pinned row 0 (pinned two) after pinned row 1 (pinned one) -> [i1, i2, i3] and keeps scroll at top.
	a.reorderPinnedRows(a.items, 2, []int{2}, 0) // unpinned source must be ignored
	if a.items[0].ID != i2.ID || a.items[1].ID != i1.ID || a.items[2].ID != i3.ID {
		t.Fatalf("expected unpinned source reorder ignored, got [%d,%d,%d]", a.items[0].ID, a.items[1].ID, a.items[2].ID)
	}
	a.reorderPinnedRows(a.items, 2, []int{0}, 2)
	tt.Frame()
	if len(a.items) != 3 || a.items[0].ID != i1.ID || a.items[1].ID != i2.ID || a.items[2].ID != i3.ID {
		t.Fatalf("expected pinned reorder -> [%d,%d,%d], got [%d,%d,%d]", i1.ID, i2.ID, i3.ID, a.items[0].ID, a.items[1].ID, a.items[2].ID)
	}
	if a.listScroll.Y != 0 {
		t.Fatalf("expected scroll Y to stay at 0 after reordering top pinned item, got %.1f", a.listScroll.Y)
	}

	// Left-clicking both unpinned and pinned cards must trigger paste.
	prevUnpinnedUpdated := a.items[2].UpdatedAt
	time.Sleep(5 * time.Millisecond)
	a.settings.MoveToTopOnPaste = true
	tt.Press(unpinnedRect.X+20, unpinnedRect.Y+unpinnedRect.H/2)
	tt.Release(unpinnedRect.X+20, unpinnedRect.Y+unpinnedRect.H/2)
	tt.Frame()
	if !a.items[2].UpdatedAt.After(prevUnpinnedUpdated) {
		t.Fatalf("expected left-clicking unpinned card to trigger paste (%v <= %v)", a.items[2].UpdatedAt, prevUnpinnedUpdated)
	}

	pinnedRectNow, ok := tt.Find("pinned one")
	if !ok {
		t.Fatalf("expected pinned one in view after reorder")
	}
	prevPinnedUpdated := a.items[0].UpdatedAt
	time.Sleep(5 * time.Millisecond)
	tt.Press(pinnedRectNow.X+20, pinnedRectNow.Y+pinnedRectNow.H/2)
	tt.Release(pinnedRectNow.X+20, pinnedRectNow.Y+pinnedRectNow.H/2)
	tt.Frame()
	if !a.items[0].UpdatedAt.After(prevPinnedUpdated) {
		t.Fatalf("expected left-clicking pinned card to trigger paste (%v <= %v)", a.items[0].UpdatedAt, prevPinnedUpdated)
	}
}

func TestTruncatedTagChipTooltip(t *testing.T) {
	st, err := store.OpenStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()

	item, err := st.UpsertText("tagged card content")
	if err != nil {
		t.Fatal(err)
	}
	longTag := "very-long-clipboard-tag-that-exceeds-chip-max-width"
	shortTag := "ok"
	if _, err := st.UpdateTags(item.ID, []string{longTag, shortTag}); err != nil {
		t.Fatal(err)
	}

	a := newClipApp(st, nil)
	a.reload()
	tt := ui.NewTester(a.view, panelWidth, panelHeight)
	tt.SetLocale("zh-Hans")
	tt.Frame()
	tt.Frame()

	longRect, ok := tt.Find("#" + longTag)
	if !ok {
		t.Fatalf("expected long tag chip in view, got texts %q", tt.Texts())
	}
	tt.Move(longRect.X+longRect.W/2, longRect.Y+longRect.H/2)
	tt.Advance(600 * time.Millisecond)
	countLong := 0
	for _, txt := range tt.Texts() {
		if txt == longTag {
			countLong++
		}
	}
	if countLong != 2 {
		t.Fatalf("expected tooltip with full tag name %q when truncated chip is hovered (want 2 occurrences, got %d in %q)", longTag, countLong, tt.Texts())
	}

	// Move away and hover the short tag chip; no duplicate tooltip should appear.
	shortRect, ok := tt.Find("#" + shortTag)
	if !ok {
		t.Fatalf("expected short tag chip in view")
	}
	tt.Move(shortRect.X+shortRect.W/2, shortRect.Y+shortRect.H/2)
	tt.Advance(600 * time.Millisecond)
	countShort := 0
	for _, txt := range tt.Texts() {
		if txt == shortTag {
			countShort++
		}
	}
	if countShort != 1 {
		t.Fatalf("expected no tooltip for non-truncated short tag (want 1 text occurrence, got %d in %q)", countShort, tt.Texts())
	}
}

func TestRichPreviewSpansInvalidateOnThemeAndAccentChange(t *testing.T) {
	st, err := store.OpenStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()

	a := newClipApp(st, nil)
	item := store.ClipItem{
		ID:   42,
		HTML: `<a href="https://example.com">link</a>`,
	}

	// 1. Default dark theme caches link with default dark accent.
	defDark := a.activeThemeBase(true)
	spans1 := a.getRichPreviewSpans(item, defDark)
	if len(spans1) == 0 || spans1[0].Color != defDark.Accent {
		t.Fatalf("expected link span with default dark accent %+v, got %+v", defDark.Accent, spans1)
	}

	// 2. Switching to sakura in the same dark mode must invalidate cached spans.
	a.setTheme("sakura")
	if a.richSpans != nil {
		t.Fatalf("expected setTheme to clear richSpans cache")
	}
	sakuraDark := a.activeThemeBase(true)
	spans2 := a.getRichPreviewSpans(item, sakuraDark)
	if len(spans2) == 0 || spans2[0].Color != sakuraDark.Accent || spans2[0].Color == defDark.Accent {
		t.Fatalf("expected link span updated to sakura dark accent %+v, got %+v", sakuraDark.Accent, spans2)
	}

	// 3. Changing accent color in the same dark mode without clearing manually also invalidates via theme key.
	customDark := *sakuraDark
	applyAccentColor(&customDark, ui.Hex("#10b981"), true)
	spans3 := a.getRichPreviewSpans(item, &customDark)
	if len(spans3) == 0 || spans3[0].Color != customDark.Accent {
		t.Fatalf("expected link span updated to custom accent %+v, got %+v", customDark.Accent, spans3)
	}

	// 4. setAccentColor and resetSettings proactively drop cached richSpans.
	a.setAccentColor("#10b981")
	if a.richSpans != nil {
		t.Fatalf("expected setAccentColor to clear richSpans cache")
	}
	a.getRichPreviewSpans(item, &customDark)
	a.resetSettings()
	if a.richSpans != nil {
		t.Fatalf("expected resetSettings to clear richSpans cache")
	}
}



