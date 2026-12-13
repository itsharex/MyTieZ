package app

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"image"
	"image/draw"
	"image/png"
	"log"
	"math"
	"os"
	"slices"
	"strings"
	"time"

	"mytiez/internal/store"
	"mytiez/internal/theme"
	"mytiez/locales"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/transfer"
	"github.com/egoist/mygo/ui"
)

const (
	stickerMinSide      = 64
	stickerMinZoom      = 0.10
	stickerMaxZoom      = 8.00
	stickerMinOpacity   = 0.15
	stickerMaxOpacity   = 1.00
	stickerZoomStep     = 1.10
	stickerOpacityStep  = 0.05
	stickerCascadeStep     = 24
	stickerHUDDuration     = 900 * time.Millisecond
	stickerToolbarFullW    = 220
	stickerToolbarCompactW = 120
)

var (
	newStickerWindowFn  = mygo.NewWindow
	stickerDisplayFn    = defaultStickerDisplay
	writeStickerPNGFn   = writeStickerPNGToClipboard
)

func displayAtPoint(pt mygo.Point) (mygo.Rectangle, float64) {
	if !mygo.App.IsReady() {
		return mygo.Rectangle{X: 0, Y: 0, Width: 1920, Height: 1080}, 1
	}
	d := mygo.Screen.DisplayNearestPoint(pt)
	scale := d.ScaleFactor
	if scale <= 0 {
		scale = 1
	}
	wa := d.WorkArea
	if wa.Width <= 0 || wa.Height <= 0 {
		wa = mygo.Rectangle{X: 0, Y: 0, Width: 1920, Height: 1080}
	}
	return wa, scale
}

func defaultStickerDisplay() (mygo.Rectangle, float64) {
	if !mygo.App.IsReady() {
		return mygo.Rectangle{X: 0, Y: 0, Width: 1920, Height: 1080}, 1
	}
	return displayAtPoint(mygo.Screen.CursorScreenPoint())
}

func writeStickerPNGToClipboard(pngBytes []byte) error {
	if !mygo.App.IsReady() {
		return nil
	}
	return mygo.Clipboard.Write(transfer.New(transfer.NewItem(
		transfer.Bytes(transfer.PNG, pngBytes),
	)))
}

type stickerWindow struct {
	app          *clipApp
	id           uint64
	item         store.ClipItem
	win          *mygo.Window
	pngBytes     []byte
	origW, origH int
	scaleFactor  float64
	workArea     mygo.Rectangle
	zoom         float64
	baseZoom     float64
	angle        int // 0, 90, 180, 270 (clockwise before flipH)
	flipH        bool
	opacity        float64
	bmp            *ui.Bitmap
	pixelsReleased bool
	hudText        string
	hudTimer     *time.Timer
	hudSeq              uint64
	pendingToast        string
	pendingToastTimeout time.Duration
	saving              bool
	closed       bool
	bounds       mygo.Rectangle
}

type stickerManagerState struct {
	windows []*stickerWindow
	nextID  uint64
}

func (a *clipApp) openImageSticker(item store.ClipItem) *stickerWindow {
	if item.Kind != store.KindImage || item.ImagePath == "" {
		a.setStatus(locales.StatusImgMissing())
		return nil
	}
	pngBytes, err := os.ReadFile(item.ImagePath)
	if err != nil {
		if os.IsNotExist(err) {
			a.setStatus(locales.StatusImgMissing())
		} else {
			a.setStatus(locales.StatusStickerOpenErr(err.Error()))
		}
		return nil
	}
	bmp, err := ui.DecodeBitmap(pngBytes)
	if err != nil {
		a.setStatus(locales.StatusStickerOpenErr(err.Error()))
		return nil
	}
	origW, origH := bmp.Size()
	if origW <= 0 || origH <= 0 {
		a.setStatus(locales.StatusImgMissing())
		return nil
	}

	workArea, scale := stickerDisplayFn()
	if scale <= 0 {
		scale = 1
	}
	a.stickers.nextID++
	st := &stickerWindow{
		app:         a,
		id:          a.stickers.nextID,
		item:        item,
		pngBytes:    pngBytes,
		origW:       origW,
		origH:       origH,
		scaleFactor: scale,
		workArea:    workArea,
		opacity:     1.0,
		bmp:         bmp,
	}
	st.baseZoom = st.computeInitialZoom()
	st.zoom = st.baseZoom

	initW, initH := st.targetWindowSize()
	initX, initY := computeStickerInitialPos(initW, initH, workArea, len(a.stickers.windows))
	st.bounds = mygo.Rectangle{X: initX, Y: initY, Width: initW, Height: initH}

	a.stickers.windows = append(a.stickers.windows, st)
	if mygo.App.IsReady() && newStickerWindowFn != nil {
		st.win = newStickerWindowFn(mygo.WindowOptions{
			Title:             locales.StickerWindowTitle(),
			Frameless:         true,
			AlwaysOnTop:       true,
			SkipTaskbar:       true,
			Transparent:       true,
			BackgroundColor:   "transparent",
			DisableResize:     true,
			DisableMinimize:   true,
			DisableMaximize:   true,
			DisableFullScreen: true,
			Opacity:           st.opacity,
			X:                 initX,
			Y:                 initY,
			Width:             initW,
			Height:            initH,
			Content:           ui.View(st.view),
		})
		if st.win != nil {
			st.win.OnMove(st.syncDisplay)
			st.win.OnClosed(func() {
				a.onStickerClosed(st)
			})
		}
	}
	a.recordMemDebugEvent("sticker_open")
	return st
}

func (a *clipApp) onStickerClosed(st *stickerWindow) {
	if st == nil {
		return
	}
	hadWindow := st.win != nil
	st.closed = true
	st.stopHUDTimer()
	st.bmp = nil
	st.pixelsReleased = false
	st.pngBytes = nil
	st.win = nil
	a.stickers.windows = slices.DeleteFunc(a.stickers.windows, func(cur *stickerWindow) bool {
		return cur == st
	})
	a.recordMemDebugEvent("sticker_close")
	if hadWindow && !a.quitting {
		a.releaseImagePasteMemory()
	}
}

func (a *clipApp) closeAllStickers() {
	list := slices.Clone(a.stickers.windows)
	for _, st := range list {
		st.close()
	}
	a.stickers.windows = nil
}

func (a *clipApp) invalidateStickers() {
	for _, st := range a.stickers.windows {
		if st != nil && st.win != nil && !st.closed {
			st.win.Invalidate()
		}
	}
}

func computeStickerInitialPos(w, h int, wa mygo.Rectangle, existingCount int) (int, int) {
	offset := (existingCount % 6) * stickerCascadeStep
	x := wa.X + (wa.Width-w)/2 + offset
	y := wa.Y + (wa.Height-h)/2 + offset
	if wa.Width > w {
		x = max(wa.X, min(x, wa.X+wa.Width-w))
	} else {
		x = wa.X
	}
	if wa.Height > h {
		y = max(wa.Y, min(y, wa.Y+wa.Height-h))
	} else {
		y = wa.Y
	}
	return x, y
}

func (st *stickerWindow) naturalDIPSize() (float64, float64) {
	scale := st.scaleFactor
	if scale <= 0 {
		scale = 1
	}
	w := float64(st.origW) / scale
	h := float64(st.origH) / scale
	if st.angle == 90 || st.angle == 270 {
		w, h = h, w
	}
	return max(w, 1), max(h, 1)
}

func (st *stickerWindow) computeInitialZoom() float64 {
	natW, natH := st.naturalDIPSize()
	maxW := max(float64(st.workArea.Width)*0.85, float64(stickerMinSide))
	maxH := max(float64(st.workArea.Height)*0.85, float64(stickerMinSide))
	z := 1.0
	if natW > maxW {
		z = min(z, maxW/natW)
	}
	if natH > maxH {
		z = min(z, maxH/natH)
	}
	return clampFloat(z, stickerMinZoom, stickerMaxZoom)
}

func (st *stickerWindow) isNativeZoom() bool {
	return math.Abs(st.zoom-1.0) < 1e-6
}

func (st *stickerWindow) effectiveScale() float64 {
	if st.scaleFactor > 0 {
		return st.scaleFactor
	}
	return 1
}

func (st *stickerWindow) targetWindowSize() (int, int) {
	natW, natH := st.naturalDIPSize()
	var w, h int
	if st.isNativeZoom() {
		// Use ceil at 100% zoom so fractional HiDPI sizes (e.g. 1000px @ 1.5x = 666.67 DIP)
		// never truncate below the bitmap's native pixel dimensions.
		w = int(math.Ceil(natW - 1e-6))
		h = int(math.Ceil(natH - 1e-6))
	} else {
		w = int(math.Round(natW * st.zoom))
		h = int(math.Round(natH * st.zoom))
	}
	maxW := max(st.workArea.Width*3, 4096)
	maxH := max(st.workArea.Height*3, 4096)
	if w < stickerMinSide || h < stickerMinSide {
		ratio := max(float64(stickerMinSide)/max(float64(w), 1), float64(stickerMinSide)/max(float64(h), 1))
		w = max(stickerMinSide, int(math.Round(float64(w)*ratio)))
		h = max(stickerMinSide, int(math.Round(float64(h)*ratio)))
	}
	if w > maxW || h > maxH {
		ratio := min(float64(maxW)/max(float64(w), 1), float64(maxH)/max(float64(h), 1))
		w = max(stickerMinSide, int(math.Round(float64(w)*ratio)))
		h = max(stickerMinSide, int(math.Round(float64(h)*ratio)))
	}
	return w, h
}

func (st *stickerWindow) currentBounds() mygo.Rectangle {
	if st.win != nil && !st.closed {
		if r := st.win.Bounds(); r.Width > 0 && r.Height > 0 {
			st.bounds = r
			return r
		}
	}
	return st.bounds
}

func (st *stickerWindow) applyBounds(r mygo.Rectangle) {
	st.bounds = r
	if st.win != nil && !st.closed {
		st.win.SetBounds(r)
	}
}

func (st *stickerWindow) applyOpacity(op float64) {
	st.opacity = clampFloat(math.Round(op*100)/100, stickerMinOpacity, stickerMaxOpacity)
	if st.win != nil && !st.closed {
		st.win.SetOpacity(st.opacity)
	}
}

func (st *stickerWindow) syncDisplay() {
	if st.closed || st.win == nil || !mygo.App.IsReady() {
		return
	}
	r := st.currentBounds()
	if r.Width <= 0 || r.Height <= 0 {
		return
	}
	wa, scale := displayAtPoint(mygo.Point{X: r.X + r.Width/2, Y: r.Y + r.Height/2})
	if math.Abs(scale-st.scaleFactor) < 1e-6 && wa == st.workArea {
		return
	}
	st.scaleFactor = scale
	st.workArea = wa
	st.baseZoom = st.computeInitialZoom()
	st.win.Invalidate()
}

func (st *stickerWindow) stopHUDTimer() {
	st.hudSeq++
	if st.hudTimer != nil {
		st.hudTimer.Stop()
		st.hudTimer = nil
	}
}

func (st *stickerWindow) showHUD(text string) {
	st.hudText = text
	st.stopHUDTimer()
	win := st.win
	if win == nil || st.closed {
		return
	}
	seq := st.hudSeq
	st.hudTimer = time.AfterFunc(stickerHUDDuration, func() {
		win.Update(func() {
			if st.closed || st.hudSeq != seq {
				return
			}
			st.hudText = ""
			st.hudTimer = nil
		})
	})
}

func (st *stickerWindow) resizeAnchored(newW, newH int, anchorX, anchorY float32) {
	cur := st.currentBounds()
	if cur.Width <= 0 || cur.Height <= 0 {
		st.applyBounds(mygo.Rectangle{X: cur.X, Y: cur.Y, Width: newW, Height: newH})
		return
	}
	rx, ry := 0.5, 0.5
	if anchorX >= 0 && anchorY >= 0 {
		rx = clampFloat(float64(anchorX)/float64(cur.Width), 0, 1)
		ry = clampFloat(float64(anchorY)/float64(cur.Height), 0, 1)
	}
	newX := cur.X + int(math.Round(rx*float64(cur.Width-newW)))
	newY := cur.Y + int(math.Round(ry*float64(cur.Height-newH)))
	st.applyBounds(mygo.Rectangle{X: newX, Y: newY, Width: newW, Height: newH})
}

func (st *stickerWindow) setZoom(next float64, anchorX, anchorY float32) {
	if st.closed {
		return
	}
	st.zoom = clampFloat(next, stickerMinZoom, stickerMaxZoom)
	newW, newH := st.targetWindowSize()
	st.resizeAnchored(newW, newH, anchorX, anchorY)
	st.showHUD(locales.StickerZoomHUD(int(math.Round(st.zoom * 100))))
}

func (st *stickerWindow) zoomBy(factor float64, anchorX, anchorY float32) {
	if factor <= 0 || st.closed {
		return
	}
	st.setZoom(st.zoom*factor, anchorX, anchorY)
}

func (st *stickerWindow) adjustOpacity(delta float64) {
	if st.closed {
		return
	}
	st.applyOpacity(st.opacity + delta)
	st.showHUD(locales.StickerOpacityHUD(int(math.Round(st.opacity * 100))))
}

// rotateCW rotates the currently displayed image 90 degrees clockwise.
// Since flipH is applied after rotation, rotating a flipped view 90° CW
// corresponds to rotating the source 270° before applying flipH (D4 group identity).
func (st *stickerWindow) rotateCW() {
	if st.closed {
		return
	}
	if st.flipH {
		st.angle = (st.angle + 270) % 360
	} else {
		st.angle = (st.angle + 90) % 360
	}
	st.rebuildBitmap()
	newW, newH := st.targetWindowSize()
	st.resizeAnchored(newW, newH, -1, -1)
}

func (st *stickerWindow) toggleFlipH() {
	if st.closed {
		return
	}
	st.flipH = !st.flipH
	st.rebuildBitmap()
}

func (st *stickerWindow) resetView() {
	if st.closed {
		return
	}
	needRebuild := st.angle != 0 || st.flipH
	st.angle = 0
	st.flipH = false
	st.zoom = st.baseZoom
	if needRebuild {
		st.rebuildBitmap()
	}
	st.applyOpacity(1.0)
	newW, newH := st.targetWindowSize()
	st.resizeAnchored(newW, newH, -1, -1)
	st.showHUD(locales.StickerZoomHUD(int(math.Round(st.zoom * 100))))
}

func (st *stickerWindow) close() {
	if st.closed {
		return
	}
	win := st.win
	if win != nil {
		st.closed = true
		st.stopHUDTimer()
		win.Close()
		return
	}
	if st.app != nil {
		st.app.onStickerClosed(st)
	} else {
		st.closed = true
		st.stopHUDTimer()
	}
}

func (st *stickerWindow) rebuildBitmap() {
	if len(st.pngBytes) == 0 {
		return
	}
	if st.angle == 0 && !st.flipH {
		if bmp, err := ui.DecodeBitmap(st.pngBytes); err == nil {
			st.bmp = bmp
			st.pixelsReleased = false
		}
		return
	}
	img, _, err := image.Decode(bytes.NewReader(st.pngBytes))
	if err != nil {
		log.Printf("decode sticker image: %v", err)
		return
	}
	st.bmp = ui.NewBitmap(transformStickerImage(img, st.angle, st.flipH))
	st.pixelsReleased = false
}

// schedulePixelRelease drops CPU-side RGBA pixels after the first frame uploads
// the bitmap to the GPU. Only unmodified bitmaps decoded via ui.DecodeBitmap
// have a compressed-PNG remake path (reusing st.pngBytes without extra copies);
// rotated/flipped bitmaps created via ui.NewBitmap keep their own buffer so
// ReleasePixels does not pin the temporary transformed image.
func (st *stickerWindow) schedulePixelRelease() {
	if st.closed || st.pixelsReleased || st.bmp == nil || st.win == nil || st.angle != 0 || st.flipH {
		return
	}
	st.pixelsReleased = true
	win := st.win
	bmp := st.bmp
	win.Update(func() {
		if st.closed || st.bmp != bmp {
			return
		}
		bmp.ReleasePixels()
	})
}

func encodeStickerPNG(pngBytes []byte, angle int, flipH bool) ([]byte, error) {
	if angle == 0 && !flipH {
		return pngBytes, nil
	}
	img, _, err := image.Decode(bytes.NewReader(pngBytes))
	if err != nil {
		return nil, err
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, transformStickerImage(img, angle, flipH)); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

func (st *stickerWindow) currentPNGBytes() ([]byte, error) {
	return encodeStickerPNG(st.pngBytes, st.angle, st.flipH)
}

func (st *stickerWindow) copyImage() {
	if st.closed || len(st.pngBytes) == 0 {
		return
	}
	data, err := st.currentPNGBytes()
	if err != nil {
		log.Printf("encode sticker copy: %v", err)
		return
	}
	var prevHash string
	var prevUntil time.Time
	if st.app != nil {
		prevHash = st.app.clipWatch.ignoreHash
		prevUntil = st.app.clipWatch.ignoreUntil
		if st.angle == 0 && !st.flipH && st.item.Hash != "" {
			st.app.clipWatch.markSelfCopyHash(st.item.Hash)
		} else {
			sum := sha256.Sum256(data)
			st.app.clipWatch.markSelfCopyHash(hex.EncodeToString(sum[:]))
		}
	}
	if err := writeStickerPNGFn(data); err != nil {
		if st.app != nil {
			st.app.clipWatch.ignoreHash = prevHash
			st.app.clipWatch.ignoreUntil = prevUntil
		}
		log.Printf("copy sticker image: %v", err)
		return
	}
	if st.app != nil {
		st.app.clipWatch.captureIgnoreSeq()
	}
	st.setQuickToast(locales.StatusCopied())
}

func (st *stickerWindow) saveImage() {
	if st.closed || st.saving || len(st.pngBytes) == 0 {
		return
	}
	pngBytes := st.pngBytes
	angle := st.angle
	flipH := st.flipH
	opts := mygo.SaveDialogOptions{
		Parent:      st.win,
		Title:       locales.CardMenuSaveImageTitle(),
		DefaultPath: defaultSavedImageName(st.item),
		Filters: []mygo.FileFilter{
			{Name: locales.CardMenuSaveImageFilterPNG(), Extensions: []string{"png"}},
		},
	}
	st.saving = true
	if st.win == nil {
		defer func() { st.saving = false }()
		dstPath, err := saveImageDialogFn(opts)
		if err != nil {
			st.setErrorToast(locales.StatusSaveImageErr(err.Error()))
			return
		}
		if strings.TrimSpace(dstPath) == "" {
			return
		}
		data, err := encodeStickerPNG(pngBytes, angle, flipH)
		if err != nil {
			st.setErrorToast(locales.StatusSaveImageErr(err.Error()))
			return
		}
		if err := os.WriteFile(dstPath, data, 0o644); err != nil {
			st.setErrorToast(locales.StatusSaveImageErr(err.Error()))
			return
		}
		st.setQuickToast(locales.StatusImageSaved())
		return
	}
	win := st.win
	go func() {
		dstPath, err := saveImageDialogFn(opts)
		if err != nil {
			win.Update(func() {
				st.saving = false
				if !st.closed {
					st.setErrorToast(locales.StatusSaveImageErr(err.Error()))
				}
			})
			return
		}
		if strings.TrimSpace(dstPath) == "" {
			win.Update(func() { st.saving = false })
			return
		}
		data, writeErr := encodeStickerPNG(pngBytes, angle, flipH)
		if writeErr == nil {
			writeErr = os.WriteFile(dstPath, data, 0o644)
		}
		win.Update(func() {
			st.saving = false
			if st.closed {
				return
			}
			if writeErr != nil {
				st.setErrorToast(locales.StatusSaveImageErr(writeErr.Error()))
				return
			}
			st.setQuickToast(locales.StatusImageSaved())
		})
	}()
}

// transformStickerImage rotates src clockwise by angle (0/90/180/270) and then
// applies horizontal mirroring when flipH is true.
func transformStickerImage(src image.Image, angle int, flipH bool) *image.NRGBA {
	b := src.Bounds()
	sw, sh := b.Dx(), b.Dy()
	nrgba := image.NewNRGBA(image.Rect(0, 0, sw, sh))
	draw.Draw(nrgba, nrgba.Bounds(), src, b.Min, draw.Src)

	angle = ((angle % 360) + 360) % 360
	dw, dh := sw, sh
	if angle == 90 || angle == 270 {
		dw, dh = sh, sw
	}
	dst := image.NewNRGBA(image.Rect(0, 0, dw, dh))
	for sy := 0; sy < sh; sy++ {
		for sx := 0; sx < sw; sx++ {
			var dx, dy int
			switch angle {
			case 90:
				dx = sh - 1 - sy
				dy = sx
			case 180:
				dx = sw - 1 - sx
				dy = sh - 1 - sy
			case 270:
				dx = sy
				dy = sw - 1 - sx
			default:
				dx = sx
				dy = sy
			}
			if flipH {
				dx = dw - 1 - dx
			}
			si := sy*nrgba.Stride + sx*4
			di := dy*dst.Stride + dx*4
			copy(dst.Pix[di:di+4], nrgba.Pix[si:si+4])
		}
	}
	return dst
}

func (st *stickerWindow) handleRootScroll(ev ui.InputEvent) bool {
	switch ev.Kind {
	case ui.InputScroll:
		if ev.DY == 0 {
			return false
		}
		up := ev.DY < 0
		if ev.Mods&ui.Ctrl != 0 {
			if up {
				st.adjustOpacity(stickerOpacityStep)
			} else {
				st.adjustOpacity(-stickerOpacityStep)
			}
			return true
		}
		if up {
			st.zoomBy(stickerZoomStep, ev.X, ev.Y)
		} else {
			st.zoomBy(1/stickerZoomStep, ev.X, ev.Y)
		}
		return true
	case ui.InputZoom:
		if ev.Scale <= 0 || ev.Scale == 1 {
			return false
		}
		if ev.Mods&ui.Ctrl != 0 {
			if ev.Scale > 1 {
				st.adjustOpacity(stickerOpacityStep)
			} else {
				st.adjustOpacity(-stickerOpacityStep)
			}
			return true
		}
		st.zoomBy(float64(ev.Scale), ev.X, ev.Y)
		return true
	default:
		return false
	}
}

func (st *stickerWindow) handleCanvasInput(ev ui.InputEvent) bool {
	if ev.Kind == ui.InputPointerDown && ev.Button == 0 && ev.Clicks >= 2 {
		st.close()
		return true
	}
	return false
}

func (st *stickerWindow) buildContextMenu(c *ui.Context, m *ui.Menu) {
	msgs := locales.In(c.Locale())
	if m.Item(msgs.StickerCopyImage()).ID("sticker:copy").Chosen() {
		st.copyImage()
	}
	if m.Item(msgs.StickerSaveImage()).ID("sticker:save").Chosen() {
		st.saveImage()
	}
	m.Separator()
	if m.Item(msgs.StickerRotateCW()).ID("sticker:rotate").Chosen() {
		st.rotateCW()
	}
	if m.Item(msgs.StickerFlipH()).ID("sticker:flip").Chosen() {
		st.toggleFlipH()
	}
	if m.Item(msgs.StickerReset()).ID("sticker:reset").Chosen() {
		st.resetView()
	}
	m.Separator()
	if m.Item(msgs.StickerClose()).ID("sticker:close").Chosen() {
		st.close()
	}
	if st.app != nil && len(st.app.stickers.windows) > 1 {
		if m.Item(msgs.StickerCloseAll()).ID("sticker:close-all").Danger().Chosen() {
			st.app.closeAllStickers()
		}
	}
}

type stickerPalette struct {
	pillBg        ui.Color
	pillBorder    ui.Color
	pillShadow    ui.Color
	toastBg       ui.Color
	fg            ui.Color
	fgHover       ui.Color
	btnHoverBg    ui.Color
	dangerHoverBg ui.Color
	dangerHoverFg ui.Color
	windowBorder  ui.Color
}

func stickerColors(t *ui.Theme) stickerPalette {
	if t != nil && t.Dark {
		return stickerPalette{
			pillBg:        ui.RGBA(28, 28, 32, 0.88),
			pillBorder:    ui.RGBA(255, 255, 255, 0.16),
			pillShadow:    ui.RGBA(0, 0, 0, 0.36),
			toastBg:       ui.RGBA(28, 28, 32, 0.92),
			fg:            t.Text.Alpha(0.90),
			fgHover:       ui.RGB(255, 255, 255),
			btnHoverBg:    ui.RGBA(255, 255, 255, 0.14),
			dangerHoverBg: t.Danger.Alpha(0.88),
			dangerHoverFg: ui.RGB(255, 255, 255),
			windowBorder:  ui.RGBA(255, 255, 255, 0.22),
		}
	}
	text := myTiezLightTheme.Text
	danger := myTiezLightTheme.Danger
	if t != nil {
		text = t.Text
		danger = t.Danger
	}
	return stickerPalette{
		pillBg:        ui.RGBA(255, 255, 255, 0.92),
		pillBorder:    ui.RGBA(24, 34, 53, 0.14),
		pillShadow:    ui.RGBA(0, 0, 0, 0.12),
		toastBg:       ui.RGBA(255, 255, 255, 0.95),
		fg:            text.Alpha(0.86),
		fgHover:       text,
		btnHoverBg:    text.Alpha(0.09),
		dangerHoverBg: danger.Alpha(0.90),
		dangerHoverFg: ui.RGB(255, 255, 255),
		windowBorder:  ui.RGBA(0, 0, 0, 0.24),
	}
}

func (st *stickerWindow) renderToolbarBtn(c *ui.Context, pal stickerPalette, key string, icon *ui.SVG, label string, danger bool, onClick func()) {
	btn := ui.ButtonBase(c.Key(key)).
		Size(28, 28).Center().Radius(14).
		Label(label)
	if st.app != nil {
		st.app.attachTooltip(c, btn, label)
	} else {
		btn.Tooltip(label)
	}
	bg := ui.Transparent
	fg := pal.fg
	if btn.Hovered() {
		if danger {
			bg = pal.dangerHoverBg
			fg = pal.dangerHoverFg
		} else {
			bg = pal.btnHoverBg
			fg = pal.fgHover
		}
	}
	trans := theme.ByID("default").Motion.Color
	if st.app != nil {
		trans = st.app.themeMotion().Color
	}
	btn.Background(bg).Transition(trans).
		OnClick(onClick).
		Children(func() {
			ui.Icon(c, icon).FontSize(15).TextColor(fg)
		})
}

func (st *stickerWindow) view(c *ui.Context) {
	if st.closed {
		return
	}
	if st.app != nil {
		c.SetTheme(st.app.resolveTheme(c))
	}
	t := c.Theme()
	pal := stickerColors(t)
	msgs := locales.In(c.Locale())
	c.Root().Background(ui.Transparent)

	if c.Shortcut(0, ui.KeyEscape) {
		st.close()
		return
	}
	if c.Shortcut(0, ui.KeySpace) {
		st.resetView()
	}
	if c.Shortcut(0, ui.KeyR) {
		st.rotateCW()
	}
	if c.Shortcut(0, ui.KeyH) {
		st.toggleFlipH()
	}
	if c.Shortcut(ui.Ctrl, ui.KeyC) {
		st.copyImage()
	}
	if c.Shortcut(ui.Ctrl, ui.KeyS) {
		st.saveImage()
	}
	if c.Shortcut(0, ui.KeyEqual) || c.Shortcut(ui.Shift, ui.KeyEqual) {
		st.zoomBy(stickerZoomStep, -1, -1)
	}
	if c.Shortcut(0, ui.KeyMinus) {
		st.zoomBy(1/stickerZoomStep, -1, -1)
	}
	if c.Shortcut(0, ui.Key1) {
		st.setZoom(1.0, -1, -1)
	}

	root := ui.Box(c.Key("sticker-root")).Fill()
	hovered := root.Hovered()
	borderColor := pal.windowBorder
	if hovered {
		borderColor = t.Accent.Alpha(0.72)
	}

	root.Background(ui.Transparent).
		HandleInput(st.handleRootScroll).
		ContextMenu(func(m *ui.Menu) {
			st.buildContextMenu(c, m)
		}).
		Children(func() {
			ui.Box(c.Key("sticker-canvas")).Fill().
				DragWindow().
				HandleInput(st.handleCanvasInput).
				Children(func() {
					if st.bmp != nil {
						bw, bh := st.bmp.Size()
						scale := st.effectiveScale()
						exactW := float32(float64(bw) / scale)
						exactH := float32(float64(bh) / scale)
						cw, ch := c.Size()
						if st.isNativeZoom() && bw > 0 && bh > 0 &&
							exactW <= cw+0.01 && exactH <= ch+0.01 &&
							cw-exactW < 1.0 && ch-exactH < 1.0 {
							ui.Image(c, st.bmp).Width(exactW).Height(exactH).Fit(ui.FillBox)
						} else {
							ui.Image(c, st.bmp).Fill().Fit(ui.Contain)
						}
						st.schedulePixelRelease()
					}
				})

			// Render border as an overlay so it never steals 2 DIP from the image canvas
			// and forces sub-pixel resampling at 100% native zoom.
			ui.Box(c.Key("sticker-border")).
				Absolute().Top(0).Left(0).Right(0).Bottom(0).ZIndex(5).
				Border(1, borderColor).
				IgnoreInput(true)

			if hovered {
				w := st.currentBounds().Width
				ui.Row(c.Key("sticker-toolbar")).
					Absolute().Top(8).Right(8).ZIndex(10).
					Padding(4, 6).Gap(4).Radius(999).AlignItems(ui.Center).
					Background(pal.pillBg).
					Border(1, pal.pillBorder).
					Shadow(0, 2, 8, 0, pal.pillShadow).
					Children(func() {
						if w >= stickerToolbarCompactW {
							st.renderToolbarBtn(c, pal, "sticker-btn-rotate", iconRotateCw, msgs.StickerRotateCW(), false, st.rotateCW)
							st.renderToolbarBtn(c, pal, "sticker-btn-flip", iconFlipHorizontal, msgs.StickerFlipH(), false, st.toggleFlipH)
						}
						if w >= stickerToolbarFullW {
							st.renderToolbarBtn(c, pal, "sticker-btn-reset", iconRotateCcw, msgs.StickerReset(), false, st.resetView)
							st.renderToolbarBtn(c, pal, "sticker-btn-copy", iconCopy, msgs.StickerCopyImage(), false, st.copyImage)
							st.renderToolbarBtn(c, pal, "sticker-btn-save", iconDownload, msgs.StickerSaveImage(), false, st.saveImage)
						}
						st.renderToolbarBtn(c, pal, "sticker-btn-close", iconClear, msgs.StickerClose(), true, st.close)
					})
			}

			if st.hudText != "" {
				ui.Row(c.Key("sticker-hud")).
					Absolute().Bottom(10).Left(0).Right(0).ZIndex(9).
					Justify(ui.Center).
					IgnoreInput(true).
					Children(func() {
						ui.Box(c).Padding(6, 14).Radius(999).
							Background(pal.pillBg).
							Border(1, pal.pillBorder).
							Shadow(0, 2, 8, 0, pal.pillShadow).
							Children(func() {
								ui.Text(c, st.hudText).FontSize(13).FontWeight(500).
									TextColor(pal.fgHover).SingleLine()
							})
					})
			}
		})

	st.flushToast(c, pal)
}

func (st *stickerWindow) setQuickToast(msg string) {
	st.pendingToast = msg
	st.pendingToastTimeout = quickToastDuration
}

func (st *stickerWindow) setErrorToast(msg string) {
	st.pendingToast = msg
	st.pendingToastTimeout = statusToastDuration
}

func (st *stickerWindow) flushToast(c *ui.Context, pal stickerPalette) {
	if st.pendingToast != "" {
		timeout := st.pendingToastTimeout
		if timeout <= 0 {
			timeout = statusToastDuration
		}
		c.AddToast(ui.Toast{
			ID:      st.pendingToast,
			Title:   st.pendingToast,
			Timeout: timeout,
		})
		st.pendingToast = ""
		st.pendingToastTimeout = 0
	}
	ui.ToastViewportBase(c, func(viewport ui.Element, toasts []ui.Toast) {
		viewport.Bottom(12).Justify(ui.End).AlignItems(ui.Center).Gap(4).ZIndex(30)
		for _, ts := range toasts {
			p := ui.ToastBase(c, ts)
			op := p.Root.Animate("sticker-toast-opacity", 1, 120*time.Millisecond)
			p.Root.Row().Justify(ui.Center).AlignItems(ui.Center).
				Padding(8, 16).Radius(999).
				Background(pal.toastBg).
				Border(1, pal.pillBorder).
				Shadow(0, 3, 10, 0, pal.pillShadow).
				Opacity(op).
				Children(func() {
					ui.Text(c, ts.Title).FontSize(13).FontWeight(500).
						TextColor(pal.fgHover).SingleLine()
				})
		}
	})
}

func clampFloat(v, lo, hi float64) float64 {
	if v < lo {
		return lo
	}
	if v > hi {
		return hi
	}
	return v
}
