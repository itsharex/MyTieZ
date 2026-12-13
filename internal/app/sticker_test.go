package app

import (
	"bytes"
	"errors"
	"image"
	"image/color"
	"image/png"
	"os"
	"path/filepath"
	"testing"
	"time"

	"mytiez/internal/store"
	"mytiez/locales"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
)

func saveAsymmetricTestImage(t *testing.T, st *store.Store, w, h int) store.ClipItem {
	t.Helper()
	img := image.NewNRGBA(image.Rect(0, 0, w, h))
	// Mark corners with distinct colors so rotation/flip transforms can be verified pixel-by-pixel.
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			img.SetNRGBA(x, y, color.NRGBA{R: 120, G: 120, B: 120, A: 255})
		}
	}
	img.SetNRGBA(0, 0, color.NRGBA{R: 255, G: 0, B: 0, A: 255})         // top-left: red
	img.SetNRGBA(w-1, 0, color.NRGBA{R: 0, G: 255, B: 0, A: 255})       // top-right: green
	img.SetNRGBA(0, h-1, color.NRGBA{R: 0, G: 0, B: 255, A: 255})       // bottom-left: blue
	img.SetNRGBA(w-1, h-1, color.NRGBA{R: 255, G: 255, B: 0, A: 255})   // bottom-right: yellow

	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatal(err)
	}
	it, err := st.SaveImage(buf.Bytes(), store.SaveOptions{})
	if err != nil {
		t.Fatal(err)
	}
	return it
}

func stubStickerClipboard(t *testing.T) *[][]byte {
	t.Helper()
	var writes [][]byte
	orig := writeStickerPNGFn
	writeStickerPNGFn = func(b []byte) error {
		writes = append(writes, bytes.Clone(b))
		return nil
	}
	t.Cleanup(func() { writeStickerPNGFn = orig })
	return &writes
}

func stubStickerDisplay(t *testing.T, wa mygo.Rectangle, scale float64) {
	t.Helper()
	orig := stickerDisplayFn
	stickerDisplayFn = func() (mygo.Rectangle, float64) { return wa, scale }
	t.Cleanup(func() { stickerDisplayFn = orig })
}

func TestTransformStickerImagePixels(t *testing.T) {
	// 3x2 asymmetric image:
	// (0,0)=R  (1,0)=W  (2,0)=G
	// (0,1)=B  (1,1)=K  (2,1)=Y
	src := image.NewNRGBA(image.Rect(0, 0, 3, 2))
	red := color.NRGBA{255, 0, 0, 255}
	white := color.NRGBA{255, 255, 255, 255}
	green := color.NRGBA{0, 255, 0, 255}
	blue := color.NRGBA{0, 0, 255, 255}
	black := color.NRGBA{0, 0, 0, 255}
	yellow := color.NRGBA{255, 255, 0, 255}
	src.SetNRGBA(0, 0, red)
	src.SetNRGBA(1, 0, white)
	src.SetNRGBA(2, 0, green)
	src.SetNRGBA(0, 1, blue)
	src.SetNRGBA(1, 1, black)
	src.SetNRGBA(2, 1, yellow)

	rot90 := transformStickerImage(src, 90, false)
	if rot90.Bounds().Dx() != 2 || rot90.Bounds().Dy() != 3 {
		t.Fatalf("expected 2x3 after 90° CW, got %dx%d", rot90.Bounds().Dx(), rot90.Bounds().Dy())
	}
	// After 90° CW:
	// (0,0)=B  (1,0)=R
	// (0,1)=K  (1,1)=W
	// (0,2)=Y  (1,2)=G
	if got := rot90.NRGBAAt(0, 0); got != blue {
		t.Fatalf("rot90 (0,0) = %v, want blue", got)
	}
	if got := rot90.NRGBAAt(1, 0); got != red {
		t.Fatalf("rot90 (1,0) = %v, want red", got)
	}
	if got := rot90.NRGBAAt(1, 2); got != green {
		t.Fatalf("rot90 (1,2) = %v, want green", got)
	}

	flipped := transformStickerImage(src, 0, true)
	if got := flipped.NRGBAAt(0, 0); got != green {
		t.Fatalf("flipH (0,0) = %v, want green", got)
	}
	if got := flipped.NRGBAAt(2, 0); got != red {
		t.Fatalf("flipH (2,0) = %v, want red", got)
	}
}

func TestStickerOpenFromCardMenuAndActionBar(t *testing.T) {
	msgs := locales.In("zh-Hans")
	stubStickerDisplay(t, mygo.Rectangle{X: 0, Y: 0, Width: 1920, Height: 1080}, 1)
	st, a := newTestAppWithStore(t)
	imgItem := saveAsymmetricTestImage(t, st, 240, 160)
	a.reload()

	tt := ui.NewTester(a.view, panelWidth, panelHeight)
	imgLabel := imgItem.SourceApp
	if imgLabel == "" {
		imgLabel = "Unknown"
	}
	rect, ok := tt.Find(imgLabel)
	if !ok {
		t.Fatalf("expected image card in view")
	}

	// 1. Open from right-click context menu.
	tt.RightClickAt(rect.X+16, rect.Y+28)
	pinInfo, ok := tt.AccessByRole(ui.RoleMenuItem, msgs.CardActionPinSticker())
	if !ok {
		t.Fatalf("expected Pin Sticker menu item, got %q", tt.Menu())
	}
	clickCenter(tt, pinInfo.Bounds)
	if len(a.stickers.windows) != 1 {
		t.Fatalf("expected 1 sticker opened from context menu, got %d", len(a.stickers.windows))
	}

	// 2. Open a second sticker from the card action bar button (multiple stickers supported).
	tt.Move(rect.X+20, rect.Y+20)
	btnInfo, ok := tt.AccessByRole(ui.RoleButton, msgs.CardActionPinSticker())
	if !ok {
		t.Fatalf("expected Pin Sticker action button on hovered image card")
	}
	clickCenter(tt, btnInfo.Bounds)
	if len(a.stickers.windows) != 2 {
		t.Fatalf("expected 2 stickers opened concurrently, got %d", len(a.stickers.windows))
	}
	if a.stickers.windows[0].bounds.X == a.stickers.windows[1].bounds.X && a.stickers.windows[0].bounds.Y == a.stickers.windows[1].bounds.Y {
		t.Fatalf("expected second sticker position cascaded, both at (%d,%d)", a.stickers.windows[0].bounds.X, a.stickers.windows[0].bounds.Y)
	}

	// 3. Close all stickers cleanly releases state.
	a.closeAllStickers()
	if len(a.stickers.windows) != 0 {
		t.Fatalf("expected 0 stickers after closeAllStickers, got %d", len(a.stickers.windows))
	}

	// 4. Missing image file shows toast and opens no sticker.
	_ = os.Remove(imgItem.ImagePath)
	if got := a.openImageSticker(imgItem); got != nil {
		t.Fatalf("expected nil sticker when image file is missing")
	}
	if a.toast.message != locales.StatusImgMissing() {
		t.Fatalf("expected missing image toast %q, got %q", locales.StatusImgMissing(), a.toast.message)
	}
}

func TestStickerInteractionsZoomOpacityTransformCopySaveClose(t *testing.T) {
	stubStickerDisplay(t, mygo.Rectangle{X: 0, Y: 0, Width: 1920, Height: 1080}, 1)
	writes := stubStickerClipboard(t)
	st, a := newTestAppWithStore(t)
	imgItem := saveAsymmetricTestImage(t, st, 240, 120)

	sw := a.openImageSticker(imgItem)
	if sw == nil {
		t.Fatalf("expected sticker opened")
	}
	if sw.bounds.Width != 240 || sw.bounds.Height != 120 {
		t.Fatalf("expected initial 240x120 bounds, got %+v", sw.bounds)
	}

	tt := ui.NewTester(sw.view, sw.bounds.Width, sw.bounds.Height)

	// Wheel up zooms in.
	tt.Wheel(120, 60, 0, -40)
	if sw.zoom <= 1.0 || sw.bounds.Width <= 240 {
		t.Fatalf("expected wheel up to zoom in, zoom=%.2f bounds=%+v", sw.zoom, sw.bounds)
	}

	// Ctrl+wheel down reduces opacity.
	sw.handleRootScroll(ui.InputEvent{Kind: ui.InputScroll, DY: 40, Mods: ui.Ctrl, X: 60, Y: 40})
	if sw.opacity >= 1.0 || sw.opacity < stickerMinOpacity {
		t.Fatalf("expected Ctrl+wheel down to reduce opacity, got %.2f", sw.opacity)
	}

	// Keyboard R rotates 90° CW and swaps width/height.
	prevW, prevH := sw.bounds.Width, sw.bounds.Height
	tt.Key(0, ui.KeyR)
	if sw.angle != 90 {
		t.Fatalf("expected angle 90 after R, got %d", sw.angle)
	}
	if sw.bounds.Width != prevH || sw.bounds.Height != prevW {
		t.Fatalf("expected swapped bounds %dx%d after rotate, got %dx%d", prevH, prevW, sw.bounds.Width, sw.bounds.Height)
	}

	// Keyboard H flips horizontally; rotating CW again must follow visible D4 order.
	tt.Key(0, ui.KeyH)
	if !sw.flipH {
		t.Fatalf("expected flipH true after H")
	}
	// Verify Ctrl+C exports the transformed PNG and sets ignoreHash.
	tt.Key(ui.Ctrl, ui.KeyC)
	if len(*writes) != 1 {
		t.Fatalf("expected 1 clipboard PNG write, got %d", len(*writes))
	}
	copiedImg, err := png.Decode(bytes.NewReader((*writes)[0]))
	if err != nil {
		t.Fatalf("copied PNG decode failed: %v", err)
	}
	if copiedImg.Bounds().Dx() != 120 || copiedImg.Bounds().Dy() != 240 {
		t.Fatalf("expected rotated copied PNG 120x240, got %dx%d", copiedImg.Bounds().Dx(), copiedImg.Bounds().Dy())
	}
	if a.clipWatch.ignoreHash == "" {
		t.Fatalf("expected ignoreHash populated after sticker copy")
	}

	// Ctrl+S saves transformed PNG via native save dialog.
	dst := filepath.Join(t.TempDir(), "sticker-out.png")
	stubSaveImageDialog(t, func(opts mygo.SaveDialogOptions) (string, error) {
		return dst, nil
	})
	tt.Key(ui.Ctrl, ui.KeyS)
	savedBytes, err := os.ReadFile(dst)
	if err != nil {
		t.Fatalf("expected saved sticker PNG: %v", err)
	}
	if !bytes.Equal(savedBytes, (*writes)[0]) {
		t.Fatalf("saved PNG bytes should match copied transformed PNG bytes")
	}

	// Space resets view (zoom, angle, flipH, opacity).
	tt.Key(0, ui.KeySpace)
	if sw.angle != 0 || sw.flipH || sw.opacity != 1.0 || sw.zoom != sw.baseZoom {
		t.Fatalf("expected view reset after Space, got angle=%d flipH=%v opacity=%.2f zoom=%.2f", sw.angle, sw.flipH, sw.opacity, sw.zoom)
	}
	if sw.bounds.Width != 240 || sw.bounds.Height != 120 {
		t.Fatalf("expected 240x120 bounds after reset, got %+v", sw.bounds)
	}

	// Hover toolbar buttons can be clicked rapidly without triggering canvas double-click close.
	tt.Move(220, 16)
	msgs := locales.In("zh-Hans")
	rotBtn, ok := tt.AccessByRole(ui.RoleButton, msgs.StickerRotateCW())
	if !ok {
		t.Fatalf("expected Rotate button in hover toolbar")
	}
	clickCenter(tt, rotBtn.Bounds)
	// Re-locate after rotation (window width changed from 240 -> 120, switching to compact toolbar).
	rotBtn, ok = tt.AccessByRole(ui.RoleButton, msgs.StickerRotateCW())
	if !ok {
		t.Fatalf("expected Rotate button still present in compact toolbar")
	}
	clickCenter(tt, rotBtn.Bounds)
	if sw.closed {
		t.Fatalf("rapid clicks on toolbar button should not close sticker")
	}
	if sw.angle != 180 {
		t.Fatalf("expected 180° after two rotate button clicks, got %d", sw.angle)
	}

	// Double-click on canvas closes sticker.
	sw.handleCanvasInput(ui.InputEvent{Kind: ui.InputPointerDown, Button: 0, Clicks: 2, X: 20, Y: 80})
	if !sw.closed || len(a.stickers.windows) != 0 {
		t.Fatalf("expected sticker closed after canvas double-click, closed=%v remaining=%d", sw.closed, len(a.stickers.windows))
	}
}

func TestStickerEscapeClosesWindow(t *testing.T) {
	stubStickerDisplay(t, mygo.Rectangle{X: 0, Y: 0, Width: 1920, Height: 1080}, 1)
	st, a := newTestAppWithStore(t)
	imgItem := saveAsymmetricTestImage(t, st, 200, 150)
	sw := a.openImageSticker(imgItem)
	if sw == nil {
		t.Fatalf("expected sticker opened")
	}
	tt := ui.NewTester(sw.view, sw.bounds.Width, sw.bounds.Height)
	tt.Key(0, ui.KeyEscape)
	if !sw.closed || len(a.stickers.windows) != 0 {
		t.Fatalf("expected Esc to close sticker, closed=%v remaining=%d", sw.closed, len(a.stickers.windows))
	}
}

func TestStickerThemeAdaptsLightAndDark(t *testing.T) {
	lightPal := stickerColors(myTiezLightTheme)
	darkPal := stickerColors(myTiezDarkTheme)

	if lightPal.pillBg.R < 220 || lightPal.pillBg.G < 220 || lightPal.pillBg.B < 220 {
		t.Fatalf("expected bright pill background in light mode, got %+v", lightPal.pillBg)
	}
	if lightPal.fg.R > 80 || lightPal.fg.G > 80 || lightPal.fg.B > 80 {
		t.Fatalf("expected dark foreground in light mode, got %+v", lightPal.fg)
	}
	if darkPal.pillBg.R > 60 || darkPal.pillBg.G > 60 || darkPal.pillBg.B > 60 {
		t.Fatalf("expected dark pill background in dark mode, got %+v", darkPal.pillBg)
	}
	if darkPal.fg.R < 180 || darkPal.fg.G < 180 || darkPal.fg.B < 180 {
		t.Fatalf("expected light foreground in dark mode, got %+v", darkPal.fg)
	}

	stubStickerDisplay(t, mygo.Rectangle{X: 0, Y: 0, Width: 1920, Height: 1080}, 1)
	st, a := newTestAppWithStore(t)
	imgItem := saveAsymmetricTestImage(t, st, 220, 140)
	sw := a.openImageSticker(imgItem)
	if sw == nil {
		t.Fatalf("expected sticker opened")
	}
	tt := ui.NewTester(sw.view, sw.bounds.Width, sw.bounds.Height)
	msgs := locales.In("zh-Hans")

	for _, mode := range []string{"light", "dark"} {
		a.setColorMode(mode)
		sw.hudText = msgs.StickerZoomHUD(100)
		sw.pendingToast = msgs.StatusCopied()
		tt.Move(200, 16)
		if _, ok := tt.AccessByRole(ui.RoleButton, msgs.StickerRotateCW()); !ok {
			t.Fatalf("mode %s: expected Rotate button in hover toolbar", mode)
		}
		if _, ok := tt.Find(sw.hudText); !ok {
			t.Fatalf("mode %s: expected HUD text %q", mode, sw.hudText)
		}
	}
}

func TestStickerRendersPixelExactAt100Percent(t *testing.T) {
	stubStickerDisplay(t, mygo.Rectangle{X: 0, Y: 0, Width: 1920, Height: 1080}, 1)
	st, a := newTestAppWithStore(t)

	// Alternating 1px black/white checkerboard: any unintended resampling (e.g. from border inset)
	// blends pixels into gray instead of preserving crisp 0 / 255 values.
	const w, h = 120, 80
	img := image.NewNRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			if (x+y)%2 == 0 {
				img.SetNRGBA(x, y, color.NRGBA{R: 0, G: 0, B: 0, A: 255})
			} else {
				img.SetNRGBA(x, y, color.NRGBA{R: 255, G: 255, B: 255, A: 255})
			}
		}
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatal(err)
	}
	item, err := st.SaveImage(buf.Bytes(), store.SaveOptions{})
	if err != nil {
		t.Fatal(err)
	}

	sw := a.openImageSticker(item)
	if sw == nil {
		t.Fatalf("expected sticker opened")
	}
	tt := ui.NewTester(sw.view, sw.bounds.Width, sw.bounds.Height)
	rendered := tt.Image()
	// Sample interior pixels (away from the 1px outer overlay border).
	for y := 10; y < 20; y++ {
		for x := 10; x < 20; x++ {
			got := rendered.RGBAAt(x, y)
			want := uint8(0)
			if (x+y)%2 != 0 {
				want = 255
			}
			if got.R != want || got.G != want || got.B != want {
				t.Fatalf("pixel (%d,%d) = %v, want crisp (%d,%d,%d); image was resampled/blurred", x, y, got, want, want, want)
			}
		}
	}
}

func TestStickerSmallImageFillsMinWindowAndCopyErrorRollsBackIgnore(t *testing.T) {
	stubStickerDisplay(t, mygo.Rectangle{X: 0, Y: 0, Width: 1920, Height: 1080}, 1)
	st, a := newTestAppWithStore(t)

	// 24x24 solid red image is smaller than stickerMinSide (64); at 100% zoom
	// it must fill the 64x64 window instead of sitting in the top-left 24x24 corner.
	img := image.NewNRGBA(image.Rect(0, 0, 24, 24))
	for y := 0; y < 24; y++ {
		for x := 0; x < 24; x++ {
			img.SetNRGBA(x, y, color.NRGBA{R: 220, G: 20, B: 20, A: 255})
		}
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatal(err)
	}
	item, err := st.SaveImage(buf.Bytes(), store.SaveOptions{})
	if err != nil {
		t.Fatal(err)
	}
	sw := a.openImageSticker(item)
	if sw == nil {
		t.Fatalf("expected sticker opened")
	}
	if sw.bounds.Width != stickerMinSide || sw.bounds.Height != stickerMinSide {
		t.Fatalf("expected min-side %dx%d window, got %+v", stickerMinSide, stickerMinSide, sw.bounds)
	}
	tt := ui.NewTester(sw.view, sw.bounds.Width, sw.bounds.Height)
	rendered := tt.Image()
	// Bottom-right interior pixel (50, 50) must be red, not transparent empty margin.
	px := rendered.RGBAAt(50, 50)
	if px.R < 200 || px.A < 250 {
		t.Fatalf("expected small image to fill 64x64 window at (50,50), got %v", px)
	}

	// Copy failure must restore previous ignoreHash/ignoreUntil and skip copied toast.
	prevUntil := time.Now().Add(time.Minute)
	a.clipWatch.ignoreHash = "prev-hash"
	a.clipWatch.ignoreUntil = prevUntil
	origWrite := writeStickerPNGFn
	writeStickerPNGFn = func([]byte) error { return errors.New("clipboard busy") }
	t.Cleanup(func() { writeStickerPNGFn = origWrite })

	sw.copyImage()
	if a.clipWatch.ignoreHash != "prev-hash" || !a.clipWatch.ignoreUntil.Equal(prevUntil) {
		t.Fatalf("expected failed copy to restore ignoreHash/ignoreUntil, got hash=%q until=%v", a.clipWatch.ignoreHash, a.clipWatch.ignoreUntil)
	}
	if sw.pendingToast != "" {
		t.Fatalf("expected no copied toast on write failure, got %q", sw.pendingToast)
	}

	// Consecutive showHUD calls advance hudSeq so stale timers cannot clear newer HUD text.
	sw.showHUD("first")
	seq1 := sw.hudSeq
	sw.showHUD("second")
	if sw.hudSeq <= seq1 {
		t.Fatalf("expected hudSeq to increase across showHUD calls (%d -> %d)", seq1, sw.hudSeq)
	}
}

func TestStickerPixelReleaseAndCloseCleanup(t *testing.T) {
	stubStickerDisplay(t, mygo.Rectangle{X: 0, Y: 0, Width: 1920, Height: 1080}, 1)
	st, a := newTestAppWithStore(t)
	item := saveAsymmetricTestImage(t, st, 80, 80)

	sw := a.openImageSticker(item)
	if sw == nil || sw.bmp == nil {
		t.Fatalf("expected sticker opened with decoded bitmap")
	}

	// Releasing CPU pixels on the unmodified DecodeBitmap must still render intact via remake.
	sw.bmp.ReleasePixels()
	tt := ui.NewTester(sw.view, sw.bounds.Width, sw.bounds.Height)
	rendered := tt.Image()
	if got := rendered.RGBAAt(20, 20); got.R < 100 || got.A < 250 {
		t.Fatalf("expected released-pixel sticker to remain renderable, got %v", got)
	}

	// Rotating rebuilds the bitmap and clears pixelsReleased; schedulePixelRelease stays false when rotated or headless.
	sw.pixelsReleased = true
	sw.rotateCW()
	if sw.pixelsReleased {
		t.Fatalf("expected rebuildBitmap after rotateCW to reset pixelsReleased")
	}
	sw.schedulePixelRelease()
	if sw.pixelsReleased {
		t.Fatalf("expected schedulePixelRelease skipped when rotated or without native window")
	}

	sw.close()
	if !sw.closed || sw.bmp != nil || sw.pngBytes != nil || sw.pixelsReleased || len(a.stickers.windows) != 0 {
		t.Fatalf("expected sticker close to release all references, got closed=%v bmp=%v png=%d rel=%v open=%d",
			sw.closed, sw.bmp != nil, len(sw.pngBytes), sw.pixelsReleased, len(a.stickers.windows))
	}
}
