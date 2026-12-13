package app

import (
	"fmt"
	"image"
	"image/color"
	"strings"
	"testing"
	"time"

	"mytiez/internal/store"

	"github.com/egoist/mygo/ui"
)

func BenchmarkDownscaleBilinearNRGBA(b *testing.B) {
	src := image.NewNRGBA(image.Rect(0, 0, 1920, 1080))
	for i := 0; i < len(src.Pix); i += 4 {
		src.Pix[i] = 180
		src.Pix[i+1] = 120
		src.Pix[i+2] = 90
		src.Pix[i+3] = 240
	}
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		_ = downscaleBilinear(src, 444, 250)
	}
}

func BenchmarkDownscaleBilinearRGBA(b *testing.B) {
	src := image.NewRGBA(image.Rect(0, 0, 1920, 1080))
	for i := 0; i < len(src.Pix); i += 4 {
		src.Pix[i] = 180
		src.Pix[i+1] = 120
		src.Pix[i+2] = 90
		src.Pix[i+3] = 255
	}
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		_ = downscaleBilinear(src, 444, 250)
	}
}

func BenchmarkDownscaleBilinearYCbCr(b *testing.B) {
	src := image.NewYCbCr(image.Rect(0, 0, 1920, 1080), image.YCbCrSubsampleRatio420)
	for i := range src.Y {
		src.Y[i] = 160
	}
	for i := range src.Cb {
		src.Cb[i] = 110
		src.Cr[i] = 140
	}
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		_ = downscaleBilinear(src, 444, 250)
	}
}

func BenchmarkParseHTMLPreviewSpans(b *testing.B) {
	rawHTML := `Version:0.9
StartHTML:00000097
EndHTML:00001000
StartFragment:00000131
EndFragment:00000900
<html><body><!--StartFragment-->` +
		strings.Repeat(`<p style="color:#1e293b; background-color: rgb(255, 255, 255); font-weight: 600">Hello <span style="color:#ef4444; text-decoration:underline">world</span> <code>fmt.Println("hi")</code> <a href="https://example.com">docs</a></p>`, 8) +
		`<!--EndFragment--></body></html>`
	t := myTiezLightTheme
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		spans := parseHTMLPreviewSpans(rawHTML, t)
		if len(spans) == 0 {
			b.Fatal("expected spans")
		}
	}
}

func newBenchmarkClipApp(themeID string) *clipApp {
	a := newClipApp(nil, nil)
	a.settings.Theme = themeID
	now := time.Now()
	items := make([]store.ClipItem, 80)
	for i := range items {
		items[i] = store.ClipItem{
			ID:        int64(i + 1),
			Kind:      store.KindText,
			Preview:   fmt.Sprintf("Line 1 of clipboard item #%d with enough text to test layout and overflow measurement.\nLine 2 of clipboard item #%d\nLine 3 more details here\nLine 4 extra overflow line", i, i),
			SourceApp: "Code.exe",
			Tags:      []string{"work", "snippet", "go"},
			UpdatedAt: now.Add(-time.Duration(i) * time.Minute),
		}
		if i%5 == 0 {
			items[i].Kind = store.KindRichText
			items[i].HTML = `<p><b>Bold</b> and <span style="color:#2563eb">styled</span> rich text item ` + fmt.Sprintf("%d", i) + `</p>`
		}
	}
	a.items = items
	return a
}

func BenchmarkMainViewFrame(b *testing.B) {
	a := newBenchmarkClipApp("cyberpunk")
	a.settings.AccentColor = "#ff4da6"
	tt := ui.NewTester(a.view, panelWidth, panelHeight)
	tt.Frame() // warmup

	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		tt.Frame()
	}
}

func BenchmarkMainViewFrameByTheme(b *testing.B) {
	themes := []string{"default", "aurora", "matcha", "cyberpunk", "gold", "sakura", "terminal"}
	for _, id := range themes {
		b.Run(id, func(b *testing.B) {
			a := newBenchmarkClipApp(id)
			tt := ui.NewTester(a.view, panelWidth, panelHeight)
			tt.Frame() // warmup

			b.ReportAllocs()
			b.ResetTimer()
			for i := 0; i < b.N; i++ {
				tt.Frame()
			}
		})
	}
}

func BenchmarkMainViewScrollByTheme(b *testing.B) {
	themes := []string{"default", "aurora", "matcha", "cyberpunk", "gold", "sakura", "terminal"}
	for _, id := range themes {
		b.Run(id, func(b *testing.B) {
			a := newBenchmarkClipApp(id)
			tt := ui.NewTester(a.view, panelWidth, panelHeight)
			tt.Frame()
			// Scroll slightly down once so list is active, then alternate small wheel steps to force repaint + raster.
			tt.Scroll(panelWidth/2, panelHeight/2, 0, -60)
			tt.Frame()

			b.ReportAllocs()
			b.ResetTimer()
			for i := 0; i < b.N; i++ {
				dy := float32(-24)
				if i%2 == 1 {
					dy = 24
				}
				tt.Scroll(panelWidth/2, panelHeight/2, 0, dy)
			}
		})
	}
}

func BenchmarkMainViewHoverByTheme(b *testing.B) {
	themes := []string{"default", "aurora", "matcha", "cyberpunk", "gold", "sakura", "terminal"}
	for _, id := range themes {
		b.Run(id, func(b *testing.B) {
			a := newBenchmarkClipApp(id)
			tt := ui.NewTester(a.view, panelWidth, panelHeight)
			tt.Frame()

			b.ReportAllocs()
			b.ResetTimer()
			for i := 0; i < b.N; i++ {
				y := float32(180)
				if i%2 == 1 {
					y = 300
				}
				tt.Move(panelWidth/2, y)
			}
		})
	}
}

var _ = color.RGBA{}
