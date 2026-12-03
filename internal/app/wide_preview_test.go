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
