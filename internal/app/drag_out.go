package app

import (
	"image"
	"os"
	"path/filepath"
	"strings"

	"mytiez/internal/store"
	"mytiez/locales"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/transfer"
)

func canDragOutItem(item store.ClipItem) bool {
	switch item.Kind {
	case store.KindImage:
		return item.ImagePath != ""
	case store.KindFile:
		return len(nonEmptyPaths(item.Files)) > 0
	case store.KindText, store.KindCode, store.KindURL, store.KindRichText:
		return item.Preview != "" || item.Text != "" || item.HTML != ""
	default:
		return false
	}
}

// buildCardDragData constructs native mygo transfer.Data for dragging a
// clipboard item out to external desktop applications (WeChat, browsers,
// File Explorer, editors). It runs lazily when a drag gesture starts rather
// than during frame rendering.
func (a *clipApp) buildCardDragData(raw store.ClipItem) (transfer.Data, string) {
	item := a.hydrateItem(raw)
	switch item.Kind {
	case store.KindImage:
		return buildImageDragData(item.ImagePath)
	case store.KindFile:
		return buildFilesDragData(item.Files)
	case store.KindURL:
		rawURL := strings.TrimSpace(item.Text)
		if rawURL == "" {
			return transfer.Data{}, ""
		}
		if d, err := transfer.URLData(rawURL); err == nil {
			return d, ""
		}
		return transfer.TextData(item.Text), ""
	case store.KindRichText:
		if item.HTML != "" && item.Text != "" {
			return transfer.New(transfer.NewItem(
				transfer.Bytes(transfer.HTML, []byte(item.HTML)),
				transfer.Bytes(transfer.Text, []byte(item.Text)),
			)), ""
		}
		if item.HTML != "" {
			return transfer.New(transfer.NewItem(
				transfer.Bytes(transfer.HTML, []byte(item.HTML)),
			)), ""
		}
		if item.Text != "" {
			return transfer.TextData(item.Text), ""
		}
		return transfer.Data{}, ""
	default:
		if item.Text == "" {
			return transfer.Data{}, ""
		}
		return transfer.TextData(item.Text), ""
	}
}

// buildImageDragData exposes an image item simultaneously as a local file
// (CF_HDROP / FileList + URIList, expected by WeChat, browsers, Explorer) and
// as a lazy PNG representation (for image/rich editors).
func buildImageDragData(imgPath string) (transfer.Data, string) {
	if strings.TrimSpace(imgPath) == "" {
		return transfer.Data{}, locales.StatusImgMissing()
	}
	if _, err := os.Stat(imgPath); err != nil {
		return transfer.Data{}, locales.StatusImgMissing()
	}
	absPath, err := filepath.Abs(imgPath)
	if err != nil {
		return transfer.Data{}, locales.StatusImgMissing()
	}
	fileData, err := transfer.FileData(absPath)
	if err != nil {
		return transfer.Data{}, locales.StatusImgMissing()
	}
	fileListBytes, err := fileData.Read(transfer.FileList)
	if err != nil {
		return transfer.Data{}, locales.StatusImgMissing()
	}
	uriListBytes, err := fileData.Read(transfer.URIList)
	if err != nil {
		return transfer.Data{}, locales.StatusImgMissing()
	}
	return transfer.New(transfer.NewItem(
		transfer.Bytes(transfer.FileList, fileListBytes),
		transfer.Bytes(transfer.URIList, uriListBytes),
		transfer.Lazy(transfer.PNG, func() ([]byte, error) {
			return os.ReadFile(absPath)
		}),
	)), ""
}

func buildFilesDragData(rawFiles []string) (transfer.Data, string) {
	paths := nonEmptyPaths(rawFiles)
	existing := make([]string, 0, len(paths))
	for _, p := range paths {
		if _, err := os.Stat(p); err != nil {
			continue
		}
		if abs, err := filepath.Abs(p); err == nil {
			existing = append(existing, abs)
		}
	}
	if len(existing) == 0 {
		return transfer.Data{}, locales.StatusFileMissing()
	}
	d, err := transfer.FileData(existing...)
	if err != nil {
		return transfer.Data{}, locales.StatusFileMissing()
	}
	return d, ""
}

var dragPanelBoundsFn = func(a *clipApp) (mygo.Rectangle, bool) {
	if a.panel == nil {
		return mygo.Rectangle{}, false
	}
	r := a.panel.Bounds()
	return r, r.Width > 0 && r.Height > 0
}

func (a *clipApp) beginCardDrag(item store.ClipItem) transfer.Data {
	a.closeFileMenus()
	data, missingStatus := a.buildCardDragData(item)
	if len(data.Formats()) == 0 {
		if missingStatus != "" {
			a.setStatus(missingStatus)
		}
		return transfer.Data{}
	}
	a.draggingOut = true
	a.stopOutsideClickWatch()
	a.stopKeyRouting()
	return data
}

func (a *clipApp) onCardDragDone(item store.ClipItem, res transfer.Result) {
	wasDragging := a.draggingOut
	a.draggingOut = false
	a.syncOutsideClickWatch()
	a.syncKeyRouter()

	if !wasDragging || res.Err != nil || res.Canceled || res.Operation == transfer.None {
		return
	}
	// Drops released inside the panel (e.g. pinned card reorder or dropping back
	// onto the list) are internal; Done runs before the next frame's ui.Drop.
	if panelRect, ok := dragPanelBoundsFn(a); ok && pointInPanelRect(res.Point, panelRect) {
		return
	}
	if a.settings.MoveToTopOnPaste && a.store != nil {
		if err := a.store.TouchItem(item.ID); err == nil {
			a.reload()
		}
	}
	if !a.winPinned && a.panel != nil && a.panel.IsVisible() && !(a.settings.EdgeDocking && a.isNearDockEdge()) {
		a.saveWindowSize()
		a.hidePanel()
	}
}

func pointInPanelRect(pt image.Point, r mygo.Rectangle) bool {
	if r.Width <= 0 || r.Height <= 0 {
		return false
	}
	return pt.X >= r.X && pt.X < r.X+r.Width && pt.Y >= r.Y && pt.Y < r.Y+r.Height
}
