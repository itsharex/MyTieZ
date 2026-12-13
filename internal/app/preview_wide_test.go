package app

import (
	"image"
	"image/color"
	"image/png"
	"os"
	"path/filepath"
	"testing"
	"time"

	"mytiez/internal/store"

	"github.com/egoist/mygo/ui"
)

func TestWidePreviewLayoutThresholdAndHover(t *testing.T) {
	a := newClipApp(nil, nil)
	now := time.Date(2026, 12, 2, 14, 17, 0, 0, time.Local)
	a.items = []store.ClipItem{
		{
			ID:        101,
			Kind:      store.KindText,
			Preview:   "第一条卡片摘要",
			Text:      "第一条完整正文内容，用于在右侧宽屏预览区展示",
			SourceApp: "Antigravity.exe",
			UpdatedAt: now,
		},
		{
			ID:        102,
			Kind:      store.KindText,
			Preview:   "第二条卡片摘要",
			Text:      "第二条完整正文内容，悬停第二张卡片时右侧立即切换",
			SourceApp: "Code.exe",
			UpdatedAt: now.Add(-time.Hour),
		},
	}

	// 1. 低于 550 阈值（549px）不启用宽屏预览
	tt := ui.NewTester(a.view, 549, panelHeight)
	if tt.HasText("第一条完整正文内容，用于在右侧宽屏预览区展示") {
		t.Fatalf("narrow layout (549px) should not render wide preview content")
	}

	// 2. 达到 550 阈值自动切换为双栏并默认预览第一条
	tt.SetSize(550, panelHeight)
	if !tt.HasText("第一条完整正文内容，用于在右侧宽屏预览区展示") {
		t.Fatalf("wide layout (550px) should render first item full text in preview pane, got texts: %q", tt.Texts())
	}
	if a.widePreview.activeID != 101 {
		t.Fatalf("expected activeID=101, got %d", a.widePreview.activeID)
	}

	// 2b. 宽屏下卡片右上角小按钮应保持隐藏（即使关闭 HideCardActions 且有 2 张卡片，置顶/删除按钮仅存在于右侧预览底栏各 1 个）
	a.settings.HideCardActions = false
	tt.SetSize(840, panelHeight)
	pinCount, delCount := 0, 0
	for _, info := range tt.AccessAll() {
		switch info.Name {
		case "置顶":
			pinCount++
		case "删除":
			delCount++
		}
	}
	if pinCount != 1 || delCount != 1 {
		t.Fatalf("expected card action buttons hidden in wide mode (only 1 pin & 1 delete in preview toolbar), got pin=%d delete=%d", pinCount, delCount)
	}

	// 3. 悬停左侧第二张卡片，右侧预览应切换为第二条
	rect, ok := tt.Find("第二条卡片摘要")
	if !ok {
		t.Fatalf("expected second card in left list, got texts: %q", tt.Texts())
	}
	tt.Move(rect.X+rect.W/2, rect.Y+rect.H/2)
	if a.widePreview.activeID != 102 {
		t.Fatalf("expected hovering second card to set activeID=102, got %d", a.widePreview.activeID)
	}
	if !tt.HasText("第二条完整正文内容，悬停第二张卡片时右侧立即切换") {
		t.Fatalf("expected wide preview pane to show second item full text after hover, got texts: %q", tt.Texts())
	}

	// 4. 鼠标移到右侧预览区时，保持当前预览项不回退
	tt.Move(680, 300)
	if a.widePreview.activeID != 102 {
		t.Fatalf("expected activeID to remain 102 when pointer moves into preview pane, got %d", a.widePreview.activeID)
	}

	// 5. 键盘方向键导航联动右侧预览
	tt.Key(0, ui.KeyDown)
	if a.selected != 0 || a.widePreview.activeID != 101 {
		t.Fatalf("expected KeyDown to select index 0 and preview 101, got selected=%d activeID=%d", a.selected, a.widePreview.activeID)
	}
	tt.Key(0, ui.KeyDown)
	if a.selected != 1 || a.widePreview.activeID != 102 {
		t.Fatalf("expected second KeyDown to select index 1 and preview 102, got selected=%d activeID=%d", a.selected, a.widePreview.activeID)
	}

	// 6. 缩回窄屏后恢复单栏
	tt.SetSize(panelWidth, panelHeight)
	if tt.HasText("第二条完整正文内容，悬停第二张卡片时右侧立即切换") {
		t.Fatalf("shrinking below threshold should hide wide preview pane")
	}
}

func TestWidePreviewImageMetadataAndStickerAction(t *testing.T) {
	dir := t.TempDir()
	imgPath := filepath.Join(dir, "sample.png")
	img := image.NewRGBA(image.Rect(0, 0, 385, 336))
	img.Set(0, 0, color.RGBA{R: 120, G: 160, B: 200, A: 255})
	f, err := os.Create(imgPath)
	if err != nil {
		t.Fatalf("create image: %v", err)
	}
	if err := png.Encode(f, img); err != nil {
		_ = f.Close()
		t.Fatalf("encode image: %v", err)
	}
	_ = f.Close()

	a := newClipApp(nil, nil)
	a.items = []store.ClipItem{
		{
			ID:        201,
			Kind:      store.KindImage,
			ImagePath: imgPath,
			SourceApp: "SnowAir-Lite.exe",
			UpdatedAt: time.Date(2026, 12, 2, 18, 20, 0, 0, time.Local),
		},
	}

	tt := ui.NewTester(a.view, 860, panelHeight)
	w, h := a.previewImageDimensions(imgPath, nil)
	if w != 385 || h != 336 {
		t.Fatalf("expected image dimensions 385x336, got %dx%d", w, h)
	}
	if a.widePreview.activeID != 201 {
		t.Fatalf("expected activeID=201, got %d", a.widePreview.activeID)
	}
	if !tt.HasText("385 × 336") {
		t.Fatalf("expected image dimensions metadata in preview pane, got texts: %q", tt.Texts())
	}

	// 长图仅按宽度缩放，不做限高
	tw, th := fitImageWidth(300, 900, nil, 460)
	if tw != 300 || th != 900 {
		t.Fatalf("expected tall image <= maxW to keep natural height 300x900, got %.0fx%.0f", tw, th)
	}
	sw, sh := fitImageWidth(800, 1600, nil, 400)
	if sw != 400 || sh != 800 {
		t.Fatalf("expected wide tall image to scale by width only (400x800), got %.0fx%.0f", sw, sh)
	}
}

func TestSettingsWideSplitLayout(t *testing.T) {
	a := newClipApp(nil, nil)
	a.settingsPage.open = true

	// 1. 窄屏下使用单栏折叠分组，不显示侧栏「重置与关于」导航项
	tt := ui.NewTester(a.view, 549, panelHeight)
	if tt.HasText("重置与关于") {
		t.Fatalf("narrow settings should not render wide sidebar about nav")
	}

	// 2. 达到 550 阈值后自动切换为双栏，默认选中常规与启动并直接展开内容
	tt.SetSize(720, panelHeight)
	if !tt.HasText("重置与关于") {
		t.Fatalf("wide settings should render sidebar about nav, got texts: %q", tt.Texts())
	}
	if a.settingsWide.activeKey != "general" {
		t.Fatalf("expected default activeKey=general, got %q", a.settingsWide.activeKey)
	}
	if !tt.HasText("开机自启动") {
		t.Fatalf("expected wide settings right pane to show general entries directly, got texts: %q", tt.Texts())
	}

	// 3. 点击左侧「外观与主题」切换右侧内容并重置滚动
	a.settingsPage.scroll.Y = 120
	if err := tt.Click("外观与主题"); err != nil {
		t.Fatalf("click appearance nav: %v", err)
	}
	if a.settingsWide.activeKey != "appearance" {
		t.Fatalf("expected activeKey=appearance, got %q", a.settingsWide.activeKey)
	}
	if a.settingsPage.scroll.Y != 0 {
		t.Fatalf("expected content scroll to reset on section switch, got %v", a.settingsPage.scroll.Y)
	}

	// 4. 点击左侧「重置与关于」展示重置按钮与版本信息
	if err := tt.Click("重置与关于"); err != nil {
		t.Fatalf("click about nav: %v", err)
	}
	if a.settingsWide.activeKey != settingsAboutKey {
		t.Fatalf("expected activeKey=%q, got %q", settingsAboutKey, a.settingsWide.activeKey)
	}
	if !tt.HasText("恢复初始设置") {
		t.Fatalf("expected reset button in about pane, got texts: %q", tt.Texts())
	}

	// 5. 输入搜索词时展示全局搜索结果，清空后恢复双栏
	a.settingsSearch.open = true
	a.settingsSearch.query = "开机自启动"
	tt.Frame()
	if !tt.HasText("开机自启动") {
		t.Fatalf("expected global search to find general setting while on about tab")
	}
	a.settingsSearch.query = ""
	tt.Frame()
	if !tt.HasText("重置与关于") {
		t.Fatalf("clearing search should restore wide sidebar layout")
	}
}

func TestWidePreviewTextSelectableAndEditBoundary(t *testing.T) {
	st, err := store.OpenStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()

	// 1. 构造一条超过摘要截断长度的文本，使左侧摘要与右侧完整正文唯一区分
	longBody := "preview-head-line "
	for i := 0; i < 30; i++ {
		longBody += "selectable-token "
	}
	longBody += "hello-selectable-tail"
	first, err := st.SaveText(longBody, store.SaveOptions{SourceApp: "Code.exe"})
	if err != nil {
		t.Fatal(err)
	}
	second, err := st.SaveText("second card entry", store.SaveOptions{SourceApp: "Code.exe"})
	if err != nil {
		t.Fatal(err)
	}

	a := newClipApp(st, nil)
	a.reload()

	tt := ui.NewTester(a.view, 860, panelHeight)
	// 默认预览最新一条（second），悬停第一条切换到 first
	rectFirst, ok := tt.Find(first.Preview)
	if !ok {
		t.Fatalf("expected first card preview in list, got texts: %q", tt.Texts())
	}
	tt.Move(rectFirst.X+rectFirst.W/2, rectFirst.Y+rectFirst.H/2)
	if a.widePreview.activeID != first.ID {
		t.Fatalf("expected activeID=%d, got %d", first.ID, a.widePreview.activeID)
	}

	// 在右侧预览文本上精确拖选并 Ctrl+C，验证可自由选中复制
	previewRect, ok := tt.Find(longBody)
	if !ok {
		t.Fatalf("expected full preview text in right pane, got texts: %q", tt.Texts())
	}
	cy := previewRect.Y + 12
	tt.Press(previewRect.X+4, cy)
	tt.Move(previewRect.X+previewRect.W-4, cy)
	tt.Release(previewRect.X+previewRect.W-4, cy)
	tt.Key(ui.Cmd, ui.KeyC)
	selectedSnippet := tt.Clipboard()
	if selectedSnippet == "" {
		t.Fatalf("expected selectable preview text to copy via Ctrl+C, clipboard is empty (rect=%+v)", previewRect)
	}
	if selectedSnippet == longBody {
		t.Fatalf("expected partial line selection rather than full body")
	}

	// 1b. 选中状态时主按钮切为「粘贴选中」，点击后仅粘贴选中片段且不误删原记录
	var pasted store.ClipItem
	origWrite := writeClipItemFn
	writeClipItemFn = func(item store.ClipItem, plainText bool) error {
		pasted = item
		return nil
	}
	defer func() { writeClipItemFn = origWrite }()

	a.settings.DeleteAfterPaste = true
	tt.Frame()
	if !tt.HasText("粘贴选中") {
		t.Fatalf("expected primary button label to switch to '粘贴选中' when text selected, got texts: %q", tt.Texts())
	}

	// 点击右侧预览文本下方的空白区域应取消选区，主按钮回退为「粘贴」
	tt.ClickAt(previewRect.X+previewRect.W/2, previewRect.Y+previewRect.H+40)
	if tt.HasText("粘贴选中") || !tt.HasText("粘贴") || a.widePreview.selectedText != "" {
		t.Fatalf("expected clicking blank preview area to revert button to '粘贴', selected=%q texts=%q", a.widePreview.selectedText, tt.Texts())
	}

	// 重新选中后再点击「粘贴选中」，应仅粘贴选中片段且不误删原记录
	tt.Press(previewRect.X+4, cy)
	tt.Move(previewRect.X+previewRect.W-4, cy)
	tt.Release(previewRect.X+previewRect.W-4, cy)
	tt.Frame()
	if !tt.HasText("粘贴选中") {
		t.Fatalf("expected primary button label to switch to '粘贴选中' on re-selection, got texts: %q", tt.Texts())
	}
	if err := tt.Click("粘贴选中"); err != nil {
		t.Fatalf("click paste selection button: %v", err)
	}
	if pasted.Text != selectedSnippet {
		t.Fatalf("expected pasted text to match selected snippet %q, got %q", selectedSnippet, pasted.Text)
	}
	if _, err := st.GetByID(first.ID); err != nil {
		t.Fatalf("pasting a selected snippet must not delete the original item: %v", err)
	}
	a.settings.DeleteAfterPaste = false

	// 2. 点击底部「编辑内容」直接在右侧内联编辑（而非弹窗），期间悬停左侧另一张卡片不应切走 activeID
	if err := tt.Click("编辑内容"); err != nil {
		t.Fatalf("click edit button in wide preview toolbar: %v", err)
	}
	if !a.textEditor.open || a.textEditor.itemID != first.ID {
		t.Fatalf("expected text editor open for item %d, got open=%v id=%d", first.ID, a.textEditor.open, a.textEditor.itemID)
	}
	// 内联编辑框应位于右侧预览区（X > 300）
	if saveRect, ok := tt.Find("保存"); !ok || saveRect.X < 300 {
		t.Fatalf("expected inline save button in right preview toolbar (X>=300), ok=%v rect=%+v", ok, saveRect)
	}
	if rectSecond, ok := tt.Find("second card entry"); ok {
		tt.Move(rectSecond.X+rectSecond.W/2, rectSecond.Y+rectSecond.H/2)
	}
	if a.widePreview.activeID != first.ID {
		t.Fatalf("expected activeID to stay locked on %d while editing, got %d (second=%d)", first.ID, a.widePreview.activeID, second.ID)
	}

	// 3. 点击右侧「保存」按钮后，右侧预览缓存应立即失效并展示新文本
	a.textEditor.content = "updated preview content after edit"
	if err := tt.Click("保存"); err != nil {
		t.Fatalf("click inline save button: %v", err)
	}
	if !tt.HasText("updated preview content after edit") {
		t.Fatalf("expected wide preview pane to immediately reflect saved edit, got texts: %q", tt.Texts())
	}

	// 4. 点击底部「标签」按钮，标签编辑器应渲染在右侧预览区（X >= 300），而非挤在左侧卡片里
	if err := tt.Click("标签"); err != nil {
		t.Fatalf("click tag button in wide preview toolbar: %v", err)
	}
	if a.tags.editingID != first.ID {
		t.Fatalf("expected tag editor open for item %d, got %d", first.ID, a.tags.editingID)
	}
	if addRect, ok := tt.Find("添加"); !ok || addRect.X < 300 {
		t.Fatalf("expected tag editor in right preview pane (X>=300), ok=%v rect=%+v", ok, addRect)
	}
}

func TestWidePreviewContextMenuLockAndWheelDismiss(t *testing.T) {
	a := newClipApp(nil, nil)
	now := time.Now()
	a.items = []store.ClipItem{
		{
			ID:        301,
			Kind:      store.KindText,
			Preview:   "第一张卡片",
			Text:      "第一张卡片完整内容",
			SourceApp: "Code.exe",
			UpdatedAt: now,
		},
		{
			ID:        302,
			Kind:      store.KindText,
			Preview:   "第二张卡片",
			Text:      "第二张卡片完整内容",
			SourceApp: "Code.exe",
			UpdatedAt: now.Add(-time.Minute),
		},
	}

	tt := ui.NewTester(a.view, 860, panelHeight)
	// 右键打开第一张卡片菜单
	if err := tt.RightClick("第一张卡片"); err != nil {
		t.Fatalf("right click first card: %v", err)
	}
	if len(tt.Menu()) == 0 || a.cardMenu.contextOpenID != 301 {
		t.Fatalf("expected context menu open for item 301, menu=%v openID=%d", tt.Menu(), a.cardMenu.contextOpenID)
	}

	// 菜单打开期间，鼠标移到第二张卡片上，右侧预览应仍锁定在第一张卡片（301）
	rectSecond, ok := tt.Find("第二张卡片")
	if !ok {
		t.Fatalf("expected second card in left list")
	}
	tt.Move(rectSecond.X+rectSecond.W/2, rectSecond.Y+rectSecond.H/2)
	if a.widePreview.activeID != 301 {
		t.Fatalf("expected wide preview to remain locked on 301 while context menu is open, got %d", a.widePreview.activeID)
	}

	// 滚动滚轮时应立刻关闭右键菜单
	tt.Wheel(150, 300, 0, 120)
	if len(tt.Menu()) != 0 || a.cardMenu.contextOpenID != 0 {
		t.Fatalf("expected wheel scroll to immediately dismiss context menu, menu=%v openID=%d", tt.Menu(), a.cardMenu.contextOpenID)
	}

	// 菜单关闭后，悬停第二张卡片恢复正常切换预览
	tt.Move(rectSecond.X+rectSecond.W/2, rectSecond.Y+rectSecond.H/2)
	if a.widePreview.activeID != 302 {
		t.Fatalf("expected hover to switch preview to 302 after context menu dismissed, got %d", a.widePreview.activeID)
	}
}

func TestWidePreviewInlineEditorIsolationAndToolbarMultiFile(t *testing.T) {
	a := newClipApp(nil, nil)
	now := time.Now()
	a.items = []store.ClipItem{
		{
			ID:        401,
			Kind:      store.KindText,
			Preview:   "编辑中的卡片",
			Text:      "编辑中的完整内容",
			SourceApp: "Code.exe",
			UpdatedAt: now,
		},
		{
			ID:        402,
			Kind:      store.KindFile,
			Preview:   "a.txt 等 2 个文件",
			Files:     []string{filepath.Join("tmp", "a.txt"), filepath.Join("tmp", "b.txt")},
			SourceApp: "explorer.exe",
			UpdatedAt: now.Add(-time.Minute),
		},
	}

	var pasted bool
	origWrite := writeClipItemFn
	writeClipItemFn = func(item store.ClipItem, plainText bool) error {
		pasted = true
		return nil
	}
	defer func() { writeClipItemFn = origWrite }()

	tt := ui.NewTester(a.view, 860, panelHeight)
	// 1. 进入宽屏内联编辑
	if err := tt.Click("编辑内容"); err != nil {
		t.Fatalf("click edit content: %v", err)
	}
	if !a.textEditor.open || a.textEditor.itemID != 401 {
		t.Fatalf("expected inline editor open for 401, got open=%v id=%d", a.textEditor.open, a.textEditor.itemID)
	}

	// 2. 内联编辑期间右键另一张卡片，不应切走 activeID 也不应弹出模态编辑框
	if err := tt.RightClick("a.txt"); err != nil {
		t.Fatalf("right click second card: %v", err)
	}
	if a.widePreview.activeID != 401 {
		t.Fatalf("expected activeID to remain 401 on right click while inline editing, got %d", a.widePreview.activeID)
	}
	a.closeFileMenus()
	tt.Frame()

	// 3. 内联编辑期间左键点击左侧卡片，不应误触发粘贴
	if err := tt.Click("a.txt"); err != nil {
		t.Fatalf("click second card: %v", err)
	}
	if pasted {
		t.Fatalf("expected left click on list card to be ignored while inline text editor is open")
	}

	// 4. 点击设置按钮应关闭内联编辑，且设置页 Escape 可正常返回主页
	if err := tt.Click("设置"); err != nil {
		t.Fatalf("click settings button: %v", err)
	}
	if a.textEditor.open {
		t.Fatalf("expected opening settings to close active text editor")
	}
	if !a.settingsPage.open {
		t.Fatalf("expected settings view to open")
	}
	tt.Key(0, ui.KeyEscape)
	if a.settingsPage.open {
		t.Fatalf("expected Escape in settings to return to main view without being blocked by stale textEditor")
	}

	// 5. 悬停多文件卡片时，宽屏工具栏应展示「选择文件打开」多文件菜单按钮
	rectFile, ok := tt.Find("a.txt")
	if !ok {
		t.Fatalf("expected multi-file card in list")
	}
	tt.Move(rectFile.X+rectFile.W/2, rectFile.Y+rectFile.H/2)
	if a.widePreview.activeID != 402 {
		t.Fatalf("expected activeID=402 after hovering multi-file card, got %d", a.widePreview.activeID)
	}
	hasOpenFilesBtn := false
	for _, info := range tt.AccessAll() {
		if info.Name == "选择文件打开" {
			hasOpenFilesBtn = true
			break
		}
	}
	if !hasOpenFilesBtn {
		t.Fatalf("expected multi-file open menu button ('选择文件打开') in wide preview toolbar")
	}
}

func TestWidePreviewCacheHydrateAndIdleUnload(t *testing.T) {
	a := newClipApp(nil, nil)
	now := time.Now()
	item := store.ClipItem{
		ID:        501,
		Kind:      store.KindText,
		Preview:   "原始摘要",
		Text:      "超长完整内容",
		UpdatedAt: now,
		Pinned:    false,
		Tags:      []string{"work"},
	}

	// 1. hydratedPreviewItem 缓存命中时应同步最新摘要的 Pinned 与 Tags
	_ = a.hydratedPreviewItem(item)
	updatedSummary := item
	updatedSummary.Pinned = true
	updatedSummary.Tags = []string{"work", "important"}
	got := a.hydratedPreviewItem(updatedSummary)
	if !got.Pinned || len(got.Tags) != 2 || got.Tags[1] != "important" {
		t.Fatalf("expected hydrated cache hit to sync latest Pinned/Tags, got pinned=%v tags=%v", got.Pinned, got.Tags)
	}

	// 2. previewImageDimensions 对缺失路径缓存失败结果，且空闲卸载会清空 hydratedItem 与 selectedText
	missing := filepath.Join(t.TempDir(), "missing.png")
	w, h := a.previewImageDimensions(missing, nil)
	if w != 0 || h != 0 {
		t.Fatalf("expected missing image dimensions 0x0, got %dx%d", w, h)
	}
	if _, cached := a.widePreview.imgDims[missing]; !cached {
		t.Fatalf("expected failed image dimension probe to be cached to avoid repeated disk opens")
	}

	a.widePreview.selectedItemID = 501
	a.widePreview.selectedText = "selected snippet"
	a.unloadHiddenIdleState()
	if a.widePreview.hydratedID != 0 || a.widePreview.hydratedItem.Text != "" {
		t.Fatalf("expected unloadHiddenIdleState to clear hydratedItem, got id=%d textLen=%d", a.widePreview.hydratedID, len(a.widePreview.hydratedItem.Text))
	}
	if a.widePreview.selectedText != "" || a.widePreview.selectedItemID != 0 {
		t.Fatalf("expected unloadHiddenIdleState to clear selection, got id=%d text=%q", a.widePreview.selectedItemID, a.widePreview.selectedText)
	}
	if len(a.widePreview.imgDims) != 0 {
		t.Fatalf("expected unloadHiddenIdleState to clear imgDims cache")
	}
}
