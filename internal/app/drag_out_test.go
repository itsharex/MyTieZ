package app

import (
	"bytes"
	"image"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"mytiez/internal/store"
	"mytiez/locales"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/transfer"
	"github.com/egoist/mygo/ui"
)

func TestBuildCardDragDataAllKinds(t *testing.T) {
	st, a := newTestAppWithStore(t)

	// 1. Long text (hydrated from store, not truncated preview).
	longText := strings.Repeat("hello-drag-world-", 80)
	textItem, err := st.SaveText(longText, store.SaveOptions{})
	if err != nil {
		t.Fatal(err)
	}
	a.reload()
	summaryText := a.items[0]
	td, status := a.buildCardDragData(summaryText)
	if status != "" {
		t.Fatalf("unexpected status for text: %q", status)
	}
	gotText, err := td.Read(transfer.Text)
	if err != nil || string(gotText) != longText {
		t.Fatalf("expected hydrated full text (%d bytes), got %d err=%v", len(longText), len(gotText), err)
	}
	_ = textItem

	// 2. URL offers URIList + Text.
	urlItem, err := st.SaveText("https://example.com/path?a=1", store.SaveOptions{})
	if err != nil {
		t.Fatal(err)
	}
	ud, status := a.buildCardDragData(urlItem)
	if status != "" {
		t.Fatalf("unexpected status for url: %q", status)
	}
	urls, err := ud.URLs()
	if err != nil || !slices.Equal(urls, []string{"https://example.com/path?a=1"}) {
		t.Fatalf("expected URL list, got %v err=%v", urls, err)
	}
	if b, err := ud.Read(transfer.Text); err != nil || string(b) != "https://example.com/path?a=1" {
		t.Fatalf("expected plain text fallback for URL, got %q err=%v", string(b), err)
	}

	// 3. RichText offers both HTML and Text.
	richItem, err := st.SaveText("bold text", store.SaveOptions{HTML: "<p><b>bold</b> text</p>"})
	if err != nil {
		t.Fatal(err)
	}
	rd, status := a.buildCardDragData(richItem)
	if status != "" {
		t.Fatalf("unexpected status for rich text: %q", status)
	}
	if h, err := rd.Read(transfer.HTML); err != nil || string(h) != "<p><b>bold</b> text</p>" {
		t.Fatalf("expected HTML representation, got %q err=%v", string(h), err)
	}
	if txt, err := rd.Read(transfer.Text); err != nil || string(txt) != "bold text" {
		t.Fatalf("expected Text representation, got %q err=%v", string(txt), err)
	}

	// 4. Image offers FileList (CF_HDROP) + URIList + lazy PNG.
	imgItem := saveTestImage(t, st)
	imgData, status := a.buildCardDragData(imgItem)
	if status != "" {
		t.Fatalf("unexpected status for image: %q", status)
	}
	wantFormats := []transfer.Format{transfer.FileList, transfer.URIList, transfer.PNG}
	if got := imgData.Formats(); !slices.Equal(got, wantFormats) {
		t.Fatalf("expected image formats %v, got %v", wantFormats, got)
	}
	imgFiles, err := imgData.Files()
	wantAbsImg, _ := filepath.Abs(imgItem.ImagePath)
	if err != nil || !slices.Equal(imgFiles, []string{wantAbsImg}) {
		t.Fatalf("expected image file path [%q], got %v err=%v", wantAbsImg, imgFiles, err)
	}
	wantPNG, _ := os.ReadFile(imgItem.ImagePath)
	gotPNG, err := imgData.Read(transfer.PNG)
	if err != nil || !bytes.Equal(gotPNG, wantPNG) {
		t.Fatalf("expected lazy PNG bytes match (%d vs %d), err=%v", len(gotPNG), len(wantPNG), err)
	}

	// Missing image returns empty data and missing status.
	_ = os.Remove(imgItem.ImagePath)
	emptyImg, status := a.buildCardDragData(imgItem)
	if len(emptyImg.Formats()) != 0 || status != locales.StatusImgMissing() {
		t.Fatalf("expected empty drag data + missing status, got formats=%v status=%q", emptyImg.Formats(), status)
	}

	// 5. Files filter out missing entries and offer FileList for existing paths.
	dir := t.TempDir()
	f1 := filepath.Join(dir, "doc one.txt")
	f2 := filepath.Join(dir, "missing.txt")
	f3 := filepath.Join(dir, "pic#2.png")
	_ = os.WriteFile(f1, []byte("a"), 0o600)
	_ = os.WriteFile(f3, []byte("b"), 0o600)
	fileItem, err := st.UpsertFiles([]string{f1, f2, f3})
	if err != nil {
		t.Fatal(err)
	}
	fd, status := a.buildCardDragData(fileItem)
	if status != "" {
		t.Fatalf("unexpected status for files: %q", status)
	}
	gotFiles, err := fd.Files()
	if err != nil || !slices.Equal(gotFiles, []string{f1, f3}) {
		t.Fatalf("expected existing files [%q %q], got %v err=%v", f1, f3, gotFiles, err)
	}

	// All files missing returns empty data + StatusFileMissing.
	_ = os.Remove(f1)
	_ = os.Remove(f3)
	emptyFiles, status := a.buildCardDragData(fileItem)
	if len(emptyFiles.Formats()) != 0 || status != locales.StatusFileMissing() {
		t.Fatalf("expected empty file drag data + missing status, got formats=%v status=%q", emptyFiles.Formats(), status)
	}
}

func TestCardDragGestureLifecycleAndClickCoexistence(t *testing.T) {
	writes := stubWriteClipItem(t)
	st, a := newTestAppWithStore(t)
	_, err := st.SaveText("drag me out", store.SaveOptions{})
	if err != nil {
		t.Fatal(err)
	}
	a.reload()

	tt := ui.NewTester(a.view, panelWidth, panelHeight)
	rect, ok := tt.Find("drag me out")
	if !ok {
		t.Fatalf("expected card in view")
	}

	// 1. Dragging >= 4 DIPs starts native drag without triggering click-to-paste.
	tt.Press(rect.X+20, rect.Y+rect.H/2)
	tt.Move(rect.X+60, rect.Y+rect.H/2)
	if !a.draggingOut {
		t.Fatalf("expected draggingOut=true once drag starts")
	}
	if len(*writes) != 0 {
		t.Fatalf("dragging a card must not trigger click-to-paste, got %d writes", len(*writes))
	}

	// 2. Escape cancels native drag and clears draggingOut via Done callback.
	tt.Key(0, ui.KeyEscape)
	if a.draggingOut {
		t.Fatalf("expected draggingOut=false after Escape cancels drag")
	}

	// 3. Normal click still pastes cleanly.
	clickCenter(tt, rect)
	if len(*writes) != 1 || (*writes)[0].item.Text != "drag me out" {
		t.Fatalf("expected click to paste after drag cancel, got %+v", *writes)
	}

	// 4. Multi-select mode disables drag-out so clicks/drags only select.
	a.toggleMultiSelectMode()
	tt.Frame()
	rect, _ = tt.Find("drag me out")
	tt.Press(rect.X+20, rect.Y+rect.H/2)
	tt.Move(rect.X+60, rect.Y+rect.H/2)
	tt.Release(rect.X+60, rect.Y+rect.H/2)
	if a.draggingOut {
		t.Fatalf("expected multi-select mode not to start native drag-out")
	}
}

func TestOnCardDragDoneUpdatesTouchAndGuardsInternalDrop(t *testing.T) {
	st, a := newTestAppWithStore(t)
	first, _ := st.SaveText("older", store.SaveOptions{})
	time.Sleep(5 * time.Millisecond)
	_, _ = st.SaveText("newer", store.SaveOptions{})
	a.settings.MoveToTopOnPaste = true
	a.settings.DeleteAfterPaste = true // Copy drag must never delete items.
	a.reload()

	// Canceled drag does nothing.
	a.draggingOut = true
	a.onCardDragDone(first, transfer.Result{Canceled: true})
	if a.draggingOut || a.items[0].ID == first.ID {
		t.Fatalf("canceled drag should not touch item or stay dragging")
	}

	// Drop released inside the panel (e.g. pinned reorder / dropping back onto list)
	// must not treat the drop as an external paste.
	panelRect := mygo.Rectangle{X: 100, Y: 100, Width: 400, Height: 600}
	origBoundsFn := dragPanelBoundsFn
	dragPanelBoundsFn = func(*clipApp) (mygo.Rectangle, bool) { return panelRect, true }
	t.Cleanup(func() { dragPanelBoundsFn = origBoundsFn })

	a.draggingOut = true
	a.onCardDragDone(first, transfer.Result{Operation: transfer.Copy, Point: image.Pt(250, 300)})
	if a.draggingOut || a.items[0].ID == first.ID {
		t.Fatalf("in-panel drop should not trigger external MoveToTopOnPaste")
	}

	// Successful external copy touches item (MoveToTopOnPaste) and keeps item intact.
	time.Sleep(5 * time.Millisecond)
	a.draggingOut = true
	a.onCardDragDone(first, transfer.Result{Operation: transfer.Copy, Point: image.Pt(900, 400)})
	if a.draggingOut {
		t.Fatalf("expected draggingOut cleared")
	}
	if len(a.items) != 2 || a.items[0].ID != first.ID {
		t.Fatalf("expected external copy drop to move item to top without deleting, got %+v", a.items)
	}

	// Panel rectangle containment helper check.
	if !pointInPanelRect(image.Pt(250, 300), panelRect) {
		t.Fatalf("expected point inside panel rect")
	}
	if pointInPanelRect(image.Pt(600, 300), panelRect) {
		t.Fatalf("expected point outside panel rect")
	}
}
