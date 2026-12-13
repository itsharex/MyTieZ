package app

import (
	"bufio"
	"bytes"
	"fmt"
	"image"
	"image/color"
	_ "image/gif"
	_ "image/jpeg"
	"image/png"
	"io"
	"os"
	"path/filepath"
	"sync"
	"sync/atomic"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
)

const (
	bitmapFetchTimeout = 5 * time.Second
	saveAsyncTimeout   = 10 * time.Second
	pasteTimeout       = 3 * time.Second
)

func runWithTimeout(timeout time.Duration, fn func() error) error {
	done := make(chan error, 1)
	go func() {
		done <- fn()
	}()
	timer := time.NewTimer(timeout)
	defer timer.Stop()
	select {
	case err := <-done:
		return err
	case <-timer.C:
		return fmt.Errorf("timeout after %v", timeout)
	}
}

type bitmapCache struct {
	items      map[string]*ui.Bitmap
	order      []string
	failed     map[string]bool
	loadingMu  sync.Mutex
	loading    map[string]bool
	sem        chan struct{}
	maxBytes   int64
	totalBytes int64
	activeMu   sync.RWMutex
	activeKeys map[string]struct{}
	gen        atomic.Uint64
	mutGen     atomic.Uint64
}

func newBitmapCache() *bitmapCache {
	return newBitmapCacheWithConcurrency(0)
}

func newBitmapCacheWithConcurrency(maxConc int) *bitmapCache {
	return newBitmapCacheWithBudget(maxConc, 0)
}

func newBitmapCacheWithBudget(maxConc int, maxBytes int64) *bitmapCache {
	var sem chan struct{}
	if maxConc > 0 {
		sem = make(chan struct{}, maxConc)
	}
	return &bitmapCache{
		items:    make(map[string]*ui.Bitmap),
		failed:   make(map[string]bool),
		loading:  make(map[string]bool),
		sem:      sem,
		maxBytes: maxBytes,
	}
}

func bitmapByteSize(bmp *ui.Bitmap) int64 {
	if bmp == nil {
		return 0
	}
	w, h := bmp.Size()
	if w <= 0 || h <= 0 {
		return 0
	}
	return int64(w) * int64(h) * 4
}

func (bc *bitmapCache) clear() {
	bc.gen.Add(1)
	bc.mutGen.Add(1)
	bc.items = make(map[string]*ui.Bitmap)
	bc.order = nil
	bc.totalBytes = 0
	bc.setActiveKeys(nil)
	if len(bc.failed) > 128 {
		bc.failed = make(map[string]bool)
	}
}

func (bc *bitmapCache) setActiveKeys(keys map[string]struct{}) {
	if bc == nil {
		return
	}
	bc.activeMu.Lock()
	bc.activeKeys = keys
	bc.activeMu.Unlock()
}

func (bc *bitmapCache) markActive(key string) {
	if bc == nil || key == "" {
		return
	}
	bc.activeMu.Lock()
	if bc.activeKeys != nil {
		bc.activeKeys[key] = struct{}{}
	}
	bc.activeMu.Unlock()
}

func (bc *bitmapCache) isActive(key string) bool {
	if bc == nil {
		return false
	}
	bc.activeMu.RLock()
	defer bc.activeMu.RUnlock()
	if bc.activeKeys == nil {
		return true
	}
	_, ok := bc.activeKeys[key]
	return ok
}

func (bc *bitmapCache) len() int {
	if bc == nil {
		return 0
	}
	return len(bc.items)
}

func (bc *bitmapCache) recomputeBytes() int64 {
	var total int64
	for _, bmp := range bc.items {
		total += bitmapByteSize(bmp)
	}
	bc.totalBytes = total
	return total
}

func (bc *bitmapCache) bytes() int64 {
	if bc == nil {
		return 0
	}
	return bc.totalBytes
}

func (bc *bitmapCache) put(key string, bmp *ui.Bitmap) {
	bc.mutGen.Add(1)
	if prev, ok := bc.items[key]; ok {
		bc.totalBytes -= bitmapByteSize(prev)
	}
	bc.items[key] = bmp
	bc.totalBytes += bitmapByteSize(bmp)
	if bc.totalBytes < 0 {
		bc.recomputeBytes()
	}
	bc.touch(key)
}

func (bc *bitmapCache) startLoading(key string) bool {
	bc.loadingMu.Lock()
	defer bc.loadingMu.Unlock()
	if bc.loading[key] {
		return false
	}
	bc.loading[key] = true
	bc.mutGen.Add(1)
	return true
}

func (bc *bitmapCache) finishLoading(key string) {
	bc.loadingMu.Lock()
	delete(bc.loading, key)
	bc.loadingMu.Unlock()
	bc.mutGen.Add(1)
}

func (bc *bitmapCache) activeStats(keys map[string]struct{}) (cachedCount int, cachedBytes int64, loadingCount int) {
	if bc == nil || len(keys) == 0 {
		return 0, 0, 0
	}
	for k := range keys {
		if bmp, ok := bc.items[k]; ok {
			cachedCount++
			cachedBytes += bitmapByteSize(bmp)
		}
	}
	bc.loadingMu.Lock()
	if len(bc.loading) <= len(keys) {
		for k := range bc.loading {
			if _, active := keys[k]; active {
				if _, cached := bc.items[k]; !cached {
					loadingCount++
				}
			}
		}
	} else {
		for k := range keys {
			if bc.loading[k] {
				if _, cached := bc.items[k]; !cached {
					loadingCount++
				}
			}
		}
	}
	bc.loadingMu.Unlock()
	return cachedCount, cachedBytes, loadingCount
}

func (bc *bitmapCache) hasOrPending(key string) bool {
	if bc == nil || key == "" {
		return false
	}
	if _, ok := bc.items[key]; ok {
		return true
	}
	if bc.failed[key] {
		return true
	}
	bc.loadingMu.Lock()
	pending := bc.loading[key]
	bc.loadingMu.Unlock()
	return pending
}

func (bc *bitmapCache) touch(key string) {
	n := len(bc.order)
	if n > 0 && bc.order[n-1] == key {
		return
	}
	for i, k := range bc.order {
		if k == key {
			copy(bc.order[i:], bc.order[i+1:])
			bc.order[n-1] = key
			return
		}
	}
	bc.order = append(bc.order, key)
}

func (bc *bitmapCache) touchIfPresent(key string) bool {
	if bc == nil || key == "" {
		return false
	}
	if _, ok := bc.items[key]; !ok {
		return false
	}
	bc.touch(key)
	return true
}

func (bc *bitmapCache) evict(key string) bool {
	if bc == nil || key == "" {
		return false
	}
	bmp, ok := bc.items[key]
	if !ok {
		return false
	}
	delete(bc.items, key)
	bc.mutGen.Add(1)
	bc.totalBytes -= bitmapByteSize(bmp)
	if bc.totalBytes < 0 {
		bc.recomputeBytes()
	}
	for i, k := range bc.order {
		if k == key {
			copy(bc.order[i:], bc.order[i+1:])
			bc.order = bc.order[:len(bc.order)-1]
			break
		}
	}
	return true
}

// pruneTo keeps up to the keep most recently accessed entries and drops older ones.
func (bc *bitmapCache) pruneTo(keep int) bool {
	if bc == nil || len(bc.items) <= keep {
		return false
	}
	if keep <= 0 {
		bc.clear()
		return true
	}
	// If items were populated directly without touch (e.g. in tests), rebuild order.
	if len(bc.order) < len(bc.items) {
		for k := range bc.items {
			bc.touch(k)
		}
	}
	evict := len(bc.order) - keep
	if evict <= 0 {
		return false
	}
	for _, k := range bc.order[:evict] {
		if bmp, ok := bc.items[k]; ok {
			bc.totalBytes -= bitmapByteSize(bmp)
			delete(bc.items, k)
		}
	}
	if bc.totalBytes < 0 {
		bc.recomputeBytes()
	}
	copy(bc.order, bc.order[evict:])
	clear(bc.order[keep:])
	bc.order = bc.order[:keep]
	bc.mutGen.Add(1)
	return true
}

// pruneToBytes evicts the oldest LRU entries until total estimated RGBA bytes
// fit within maxBytes, always preserving at least the most recently used entry.
func (bc *bitmapCache) pruneToBytes(maxBytes int64) bool {
	if bc == nil || maxBytes <= 0 || len(bc.items) <= 1 || bc.totalBytes <= maxBytes {
		return false
	}
	if len(bc.order) < len(bc.items) {
		for k := range bc.items {
			bc.touch(k)
		}
	}
	evicted := 0
	for evicted < len(bc.order)-1 && bc.totalBytes > maxBytes {
		k := bc.order[evicted]
		if bmp, ok := bc.items[k]; ok {
			bc.totalBytes -= bitmapByteSize(bmp)
			delete(bc.items, k)
		}
		evicted++
	}
	if evicted == 0 {
		return false
	}
	if bc.totalBytes < 0 {
		bc.recomputeBytes()
	}
	remain := len(bc.order) - evicted
	copy(bc.order, bc.order[evicted:])
	clear(bc.order[remain:])
	bc.order = bc.order[:remain]
	bc.mutGen.Add(1)
	return true
}

func (bc *bitmapCache) get(win *mygo.Window, key string, maxCount int, fetch func() ([]byte, error)) *ui.Bitmap {
	return bc.getBitmap(win, key, maxCount, func() (*ui.Bitmap, error) {
		data, err := fetch()
		if err != nil || len(data) == 0 {
			return nil, err
		}
		return ui.DecodeBitmap(data)
	})
}

func (bc *bitmapCache) getBitmap(win *mygo.Window, key string, maxCount int, load func() (*ui.Bitmap, error)) *ui.Bitmap {
	if key == "" {
		return nil
	}
	if bmp, ok := bc.items[key]; ok {
		bc.touch(key)
		return bmp
	}
	if bc.failed[key] || win == nil || !bc.startLoading(key) {
		return nil
	}
	gen := bc.gen.Load()
	go func() {
		if bc.sem != nil {
			bc.sem <- struct{}{}
			defer func() { <-bc.sem }()
		}
		if bc.gen.Load() != gen || !bc.isActive(key) {
			bc.finishLoading(key)
			return
		}
		var bmp *ui.Bitmap
		err := runWithTimeout(bitmapFetchTimeout, func() error {
			var loadErr error
			bmp, loadErr = load()
			return loadErr
		})
		win.Update(func() {
			bc.finishLoading(key)
			if gen != bc.gen.Load() {
				return
			}
			if err != nil || bmp == nil {
				if len(bc.failed) >= 128 {
					bc.failed = make(map[string]bool)
				}
				bc.failed[key] = true
				return
			}
			if maxCount > 0 && len(bc.items) >= maxCount {
				bc.pruneTo(maxCount - 1)
			}
			bc.put(key, bmp)
			if bc.maxBytes > 0 {
				bc.pruneToBytes(bc.maxBytes)
			}
		})
	}()
	return nil
}

// preloadBitmap warms the cache asynchronously for keys near the viewport
// without touching existing entries' LRU order.
func (bc *bitmapCache) preloadBitmap(win *mygo.Window, key string, maxCount int, load func() (*ui.Bitmap, error)) {
	if bc == nil || key == "" {
		return
	}
	if _, ok := bc.items[key]; ok {
		return
	}
	_ = bc.getBitmap(win, key, maxCount, load)
}

// decodeThumbBitmap decodes image bytes and downscales oversized images to fit
// within maxW x maxH so thumbnails do not retain full-resolution RGBA buffers
// or raw compressed bytes in memory.
func decodeThumbBitmap(data []byte, maxW, maxH int) (*ui.Bitmap, error) {
	return decodeThumbBitmapReader(bytes.NewReader(data), maxW, maxH)
}

// decodeThumbBitmapFile streams and decodes an image file directly without
// allocating a full-file byte slice in heap memory.
func decodeThumbBitmapFile(path string, maxW, maxH int) (*ui.Bitmap, error) {
	img, _, err := decodeThumbImageFile(path, maxW, maxH)
	if err != nil {
		return nil, err
	}
	return ui.NewBitmap(img), nil
}

// loadOrCreateThumbBitmap loads a pre-scaled on-disk thumbnail when available,
// avoiding full-resolution PNG decoding on subsequent scrolls. On cache miss it
// streams and downscales imagePath, then persists the scaled thumbnail atomically.
func loadOrCreateThumbBitmap(imagePath, thumbPath string, maxW, maxH int) (*ui.Bitmap, error) {
	if thumbPath != "" {
		if img, _, err := decodeThumbImageFile(thumbPath, maxW, maxH); err == nil {
			return ui.NewBitmap(img), nil
		}
	}
	img, scaled, err := decodeThumbImageFile(imagePath, maxW, maxH)
	if err != nil {
		return nil, err
	}
	if thumbPath != "" && scaled {
		if _, statErr := os.Stat(imagePath); statErr == nil {
			saveThumbCacheFile(thumbPath, img)
		}
	}
	return ui.NewBitmap(img), nil
}

func saveThumbCacheFile(thumbPath string, img image.Image) {
	dir := filepath.Dir(thumbPath)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return
	}
	tmp, err := os.CreateTemp(dir, ".thumb-*.tmp")
	if err != nil {
		return
	}
	tmpPath := tmp.Name()
	enc := png.Encoder{CompressionLevel: png.BestSpeed}
	if err := enc.Encode(tmp, img); err != nil {
		_ = tmp.Close()
		_ = os.Remove(tmpPath)
		return
	}
	if err := tmp.Close(); err != nil {
		_ = os.Remove(tmpPath)
		return
	}
	if err := os.Rename(tmpPath, thumbPath); err != nil {
		_ = os.Remove(tmpPath)
	}
}

func decodeThumbImageFile(path string, maxW, maxH int) (image.Image, bool, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, false, err
	}
	defer f.Close()
	return decodeThumbImageReader(bufio.NewReaderSize(f, 32*1024), maxW, maxH)
}

func decodeThumbBitmapReader(r io.Reader, maxW, maxH int) (*ui.Bitmap, error) {
	img, _, err := decodeThumbImageReader(r, maxW, maxH)
	if err != nil {
		return nil, err
	}
	return ui.NewBitmap(img), nil
}

func decodeThumbImageReader(r io.Reader, maxW, maxH int) (image.Image, bool, error) {
	img, _, err := image.Decode(r)
	if err != nil {
		return nil, false, err
	}
	b := img.Bounds()
	w, h := b.Dx(), b.Dy()
	if w <= 0 || h <= 0 {
		return nil, false, fmt.Errorf("empty image")
	}
	scaled := false
	if w > maxW || h > maxH {
		scale := min(float64(maxW)/float64(w), float64(maxH)/float64(h))
		dstW := max(1, int(float64(w)*scale+0.5))
		dstH := max(1, int(float64(h)*scale+0.5))
		img = downscaleBilinear(img, dstW, dstH)
		scaled = true
	}
	return img, scaled, nil
}

type bilinearSample struct {
	i0 int
	i1 int
	w  uint32 // 11-bit fixed-point weight in [0, 2048]
}

const bilinearShift = 11
const bilinearScale = 1 << bilinearShift // 2048

func buildBilinearXTable(sw, dstW int, xRatio float64) []bilinearSample {
	tab := make([]bilinearSample, dstW)
	maxX := sw - 1
	for x := 0; x < dstW; x++ {
		sx := (float64(x)+0.5)*xRatio - 0.5
		if sx < 0 {
			sx = 0
		}
		x0 := int(sx)
		if x0 > maxX {
			x0 = maxX
		}
		x1 := min(x0+1, maxX)
		w := uint32((sx-float64(x0))*bilinearScale + 0.5)
		if w > bilinearScale {
			w = bilinearScale
		}
		tab[x] = bilinearSample{i0: x0, i1: x1, w: w}
	}
	return tab
}

func downscaleBilinear(src image.Image, dstW, dstH int) *image.RGBA {
	sb := src.Bounds()
	sw, sh := sb.Dx(), sb.Dy()
	dst := image.NewRGBA(image.Rect(0, 0, dstW, dstH))
	xRatio := float64(sw) / float64(dstW)
	yRatio := float64(sh) / float64(dstH)

	switch m := src.(type) {
	case *image.NRGBA:
		downscalePixBilinear(m.Pix, m.Stride, sb.Min.X-m.Rect.Min.X, sb.Min.Y-m.Rect.Min.Y, sw, sh, dst, dstW, dstH, xRatio, yRatio, true)
		return dst
	case *image.RGBA:
		downscalePixBilinear(m.Pix, m.Stride, sb.Min.X-m.Rect.Min.X, sb.Min.Y-m.Rect.Min.Y, sw, sh, dst, dstW, dstH, xRatio, yRatio, false)
		return dst
	case *image.YCbCr:
		downscaleYCbCrBilinear(m, sb, sw, sh, dst, dstW, dstH, xRatio, yRatio)
		return dst
	}

	xTab := buildBilinearXTable(sw, dstW, xRatio)
	maxY := sh - 1
	for y := 0; y < dstH; y++ {
		sy := (float64(y)+0.5)*yRatio - 0.5
		if sy < 0 {
			sy = 0
		}
		y0 := int(sy)
		if y0 > maxY {
			y0 = maxY
		}
		y1 := min(y0+1, maxY)
		wy := uint32((sy-float64(y0))*bilinearScale + 0.5)
		if wy > bilinearScale {
			wy = bilinearScale
		}
		wy0 := bilinearScale - wy
		drow := dst.Pix[y*dst.Stride : y*dst.Stride+dstW*4]
		for x, xs := range xTab {
			wx := xs.w
			wx0 := bilinearScale - wx
			w00 := wx0 * wy0
			w10 := wx * wy0
			w01 := wx0 * wy
			w11 := wx * wy

			c00 := color.RGBAModel.Convert(src.At(sb.Min.X+xs.i0, sb.Min.Y+y0)).(color.RGBA)
			c10 := color.RGBAModel.Convert(src.At(sb.Min.X+xs.i1, sb.Min.Y+y0)).(color.RGBA)
			c01 := color.RGBAModel.Convert(src.At(sb.Min.X+xs.i0, sb.Min.Y+y1)).(color.RGBA)
			c11 := color.RGBAModel.Convert(src.At(sb.Min.X+xs.i1, sb.Min.Y+y1)).(color.RGBA)

			const half = 1 << (2*bilinearShift - 1)
			const shift = 2 * bilinearShift
			di := x * 4
			drow[di] = uint8((uint32(c00.R)*w00 + uint32(c10.R)*w10 + uint32(c01.R)*w01 + uint32(c11.R)*w11 + half) >> shift)
			drow[di+1] = uint8((uint32(c00.G)*w00 + uint32(c10.G)*w10 + uint32(c01.G)*w01 + uint32(c11.G)*w11 + half) >> shift)
			drow[di+2] = uint8((uint32(c00.B)*w00 + uint32(c10.B)*w10 + uint32(c01.B)*w01 + uint32(c11.B)*w11 + half) >> shift)
			drow[di+3] = uint8((uint32(c00.A)*w00 + uint32(c10.A)*w10 + uint32(c01.A)*w01 + uint32(c11.A)*w11 + half) >> shift)
		}
	}
	return dst
}

func downscalePixBilinear(pix []byte, stride, offX, offY, sw, sh int, dst *image.RGBA, dstW, dstH int, xRatio, yRatio float64, premultiply bool) {
	xTab := buildBilinearXTable(sw, dstW, xRatio)
	for i := range xTab {
		xTab[i].i0 = (offX + xTab[i].i0) * 4
		xTab[i].i1 = (offX + xTab[i].i1) * 4
	}
	const half = 1 << (2*bilinearShift - 1)
	const shift = 2 * bilinearShift
	maxY := sh - 1

	for y := 0; y < dstH; y++ {
		sy := (float64(y)+0.5)*yRatio - 0.5
		if sy < 0 {
			sy = 0
		}
		y0 := int(sy)
		if y0 > maxY {
			y0 = maxY
		}
		y1 := min(y0+1, maxY)
		wy := uint32((sy-float64(y0))*bilinearScale + 0.5)
		if wy > bilinearScale {
			wy = bilinearScale
		}
		wy0 := bilinearScale - wy

		srow0 := pix[(offY+y0)*stride:]
		srow1 := pix[(offY+y1)*stride:]
		drow := dst.Pix[y*dst.Stride : y*dst.Stride+dstW*4]

		if !premultiply {
			for x, xs := range xTab {
				wx := xs.w
				wx0 := bilinearScale - wx
				w00 := wx0 * wy0
				w10 := wx * wy0
				w01 := wx0 * wy
				w11 := wx * wy

				i0 := xs.i0
				i1 := xs.i1
				p00 := srow0[i0 : i0+4 : i0+4]
				p10 := srow0[i1 : i1+4 : i1+4]
				p01 := srow1[i0 : i0+4 : i0+4]
				p11 := srow1[i1 : i1+4 : i1+4]

				di := x * 4
				drow[di] = uint8((uint32(p00[0])*w00 + uint32(p10[0])*w10 + uint32(p01[0])*w01 + uint32(p11[0])*w11 + half) >> shift)
				drow[di+1] = uint8((uint32(p00[1])*w00 + uint32(p10[1])*w10 + uint32(p01[1])*w01 + uint32(p11[1])*w11 + half) >> shift)
				drow[di+2] = uint8((uint32(p00[2])*w00 + uint32(p10[2])*w10 + uint32(p01[2])*w01 + uint32(p11[2])*w11 + half) >> shift)
				drow[di+3] = uint8((uint32(p00[3])*w00 + uint32(p10[3])*w10 + uint32(p01[3])*w01 + uint32(p11[3])*w11 + half) >> shift)
			}
			continue
		}

		for x, xs := range xTab {
			wx := xs.w
			wx0 := bilinearScale - wx
			w00 := wx0 * wy0
			w10 := wx * wy0
			w01 := wx0 * wy
			w11 := wx * wy

			i0 := xs.i0
			i1 := xs.i1
			p00 := srow0[i0 : i0+4 : i0+4]
			p10 := srow0[i1 : i1+4 : i1+4]
			p01 := srow1[i0 : i0+4 : i0+4]
			p11 := srow1[i1 : i1+4 : i1+4]

			r := (uint32(p00[0])*w00 + uint32(p10[0])*w10 + uint32(p01[0])*w01 + uint32(p11[0])*w11 + half) >> shift
			g := (uint32(p00[1])*w00 + uint32(p10[1])*w10 + uint32(p01[1])*w01 + uint32(p11[1])*w11 + half) >> shift
			b := (uint32(p00[2])*w00 + uint32(p10[2])*w10 + uint32(p01[2])*w01 + uint32(p11[2])*w11 + half) >> shift
			a := (uint32(p00[3])*w00 + uint32(p10[3])*w10 + uint32(p01[3])*w01 + uint32(p11[3])*w11 + half) >> shift

			di := x * 4
			if a == 255 {
				drow[di] = uint8(r)
				drow[di+1] = uint8(g)
				drow[di+2] = uint8(b)
				drow[di+3] = 255
			} else if a == 0 {
				drow[di], drow[di+1], drow[di+2], drow[di+3] = 0, 0, 0, 0
			} else {
				// Exact rounded division by 255 without integer division.
				pr := r*a + 128
				pg := g*a + 128
				pb := b*a + 128
				drow[di] = uint8((pr + (pr >> 8)) >> 8)
				drow[di+1] = uint8((pg + (pg >> 8)) >> 8)
				drow[di+2] = uint8((pb + (pb >> 8)) >> 8)
				drow[di+3] = uint8(a)
			}
		}
	}
}

func downscaleYCbCrBilinear(m *image.YCbCr, sb image.Rectangle, sw, sh int, dst *image.RGBA, dstW, dstH int, xRatio, yRatio float64) {
	xTab := buildBilinearXTable(sw, dstW, xRatio)
	const half = 1 << (2*bilinearShift - 1)
	const shift = 2 * bilinearShift
	maxY := sh - 1

	for y := 0; y < dstH; y++ {
		sy := (float64(y)+0.5)*yRatio - 0.5
		if sy < 0 {
			sy = 0
		}
		y0 := int(sy)
		if y0 > maxY {
			y0 = maxY
		}
		y1 := min(y0+1, maxY)
		wy := uint32((sy-float64(y0))*bilinearScale + 0.5)
		if wy > bilinearScale {
			wy = bilinearScale
		}
		wy0 := bilinearScale - wy

		sy0 := sb.Min.Y + y0
		sy1 := sb.Min.Y + y1
		drow := dst.Pix[y*dst.Stride : y*dst.Stride+dstW*4]

		for x, xs := range xTab {
			wx := xs.w
			wx0 := bilinearScale - wx
			w00 := wx0 * wy0
			w10 := wx * wy0
			w01 := wx0 * wy
			w11 := wx * wy

			sx0 := sb.Min.X + xs.i0
			sx1 := sb.Min.X + xs.i1

			yi00 := m.YOffset(sx0, sy0)
			ci00 := m.COffset(sx0, sy0)
			r00, g00, b00 := color.YCbCrToRGB(m.Y[yi00], m.Cb[ci00], m.Cr[ci00])

			yi10 := m.YOffset(sx1, sy0)
			ci10 := m.COffset(sx1, sy0)
			r10, g10, b10 := color.YCbCrToRGB(m.Y[yi10], m.Cb[ci10], m.Cr[ci10])

			yi01 := m.YOffset(sx0, sy1)
			ci01 := m.COffset(sx0, sy1)
			r01, g01, b01 := color.YCbCrToRGB(m.Y[yi01], m.Cb[ci01], m.Cr[ci01])

			yi11 := m.YOffset(sx1, sy1)
			ci11 := m.COffset(sx1, sy1)
			r11, g11, b11 := color.YCbCrToRGB(m.Y[yi11], m.Cb[ci11], m.Cr[ci11])

			di := x * 4
			drow[di] = uint8((uint32(r00)*w00 + uint32(r10)*w10 + uint32(r01)*w01 + uint32(r11)*w11 + half) >> shift)
			drow[di+1] = uint8((uint32(g00)*w00 + uint32(g10)*w10 + uint32(g01)*w01 + uint32(g11)*w11 + half) >> shift)
			drow[di+2] = uint8((uint32(b00)*w00 + uint32(b10)*w10 + uint32(b01)*w01 + uint32(b11)*w11 + half) >> shift)
			drow[di+3] = 255
		}
	}
}
