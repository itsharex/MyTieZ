package app

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"mytiez/internal/store"
	"mytiez/locales"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
)

func stubSaveImageDialog(t *testing.T, fn func(mygo.SaveDialogOptions) (string, error)) {
	t.Helper()
	orig := saveImageDialogFn
	saveImageDialogFn = fn
	t.Cleanup(func() { saveImageDialogFn = orig })
}

func TestSaveImageAsContextMenuAction(t *testing.T) {
	msgs := locales.In("zh-Hans")
	st, a := newTestAppWithStore(t)
	imgItem := saveTestImage(t, st)
	a.reload()

	dst := filepath.Join(t.TempDir(), "exported.png")
	var capturedOpts mygo.SaveDialogOptions
	stubSaveImageDialog(t, func(opts mygo.SaveDialogOptions) (string, error) {
		capturedOpts = opts
		return dst, nil
	})

	tt := ui.NewTester(a.view, panelWidth, panelHeight)
	imgLabel := imgItem.SourceApp
	if imgLabel == "" {
		imgLabel = "Unknown"
	}
	rect, ok := tt.Find(imgLabel)
	if !ok {
		t.Fatalf("expected image card in view")
	}
	tt.RightClickAt(rect.X+16, rect.Y+28)
	saveInfo, ok := tt.AccessByRole(ui.RoleMenuItem, msgs.CardMenuSaveImage())
	if !ok {
		t.Fatalf("expected Save Image menu item, got %q", tt.Menu())
	}
	clickCenter(tt, saveInfo.Bounds)

	if len(capturedOpts.Filters) != 1 || len(capturedOpts.Filters[0].Extensions) != 1 || capturedOpts.Filters[0].Extensions[0] != "png" {
		t.Fatalf("expected PNG filter in SaveDialogOptions, got %+v", capturedOpts.Filters)
	}
	if !strings.HasSuffix(capturedOpts.DefaultPath, ".png") {
		t.Fatalf("expected .png default path, got %q", capturedOpts.DefaultPath)
	}
	srcBytes, err := os.ReadFile(imgItem.ImagePath)
	if err != nil {
		t.Fatal(err)
	}
	dstBytes, err := os.ReadFile(dst)
	if err != nil {
		t.Fatalf("expected saved PNG at %q: %v", dst, err)
	}
	if !bytes.Equal(srcBytes, dstBytes) {
		t.Fatalf("saved PNG bytes mismatch")
	}
	if a.pickingApp {
		t.Fatalf("expected pickingApp reset after save")
	}

	// Missing source image should show missing toast without invoking dialog.
	dialogCalled := false
	stubSaveImageDialog(t, func(mygo.SaveDialogOptions) (string, error) {
		dialogCalled = true
		return "", nil
	})
	_ = os.Remove(imgItem.ImagePath)
	a.saveImageAs(imgItem)
	if dialogCalled || a.pendingToast != locales.StatusImgMissing() {
		t.Fatalf("expected missing image toast without dialog, called=%v toast=%q", dialogCalled, a.pendingToast)
	}
}

func TestCopyFilePathsContextMenuAction(t *testing.T) {
	writes := stubWriteClipItem(t)
	msgs := locales.In("zh-Hans")

	dir := t.TempDir()
	f1 := filepath.Join(dir, "alpha.txt")
	f2 := filepath.Join(dir, "beta.txt")
	for _, p := range []string{f1, f2} {
		_ = os.WriteFile(p, []byte("ok"), 0o600)
	}

	a := newTestAppWithFiles(t, []string{f1, f2})
	tt := ui.NewTester(a.view, panelWidth, panelHeight)

	rect, ok := tt.Find("alpha.txt")
	if !ok {
		t.Fatalf("expected file card in view")
	}
	tt.RightClickAt(rect.X+16, rect.Y+rect.H/2)
	copyInfo, ok := tt.AccessByRole(ui.RoleMenuItem, msgs.CardMenuCopyPaths())
	if !ok {
		t.Fatalf("expected Copy File Paths menu item, got %q", tt.Menu())
	}
	clickCenter(tt, copyInfo.Bounds)

	wantText := f1 + "\n" + f2
	if len(*writes) != 1 || !(*writes)[0].plainText || (*writes)[0].item.Kind != store.KindText || (*writes)[0].item.Text != wantText {
		t.Fatalf("expected plain text file paths write %q, got %+v", wantText, *writes)
	}
	if a.ignoreHash != store.TextContentHash(wantText, "") {
		t.Fatalf("expected ignoreHash set to prevent self-capture")
	}
}

func TestEditContentDialogAndTopToast(t *testing.T) {
	msgs := locales.In("zh-Hans")
	st, a := newTestAppWithStore(t)

	// Long text (>1024 runes) ensures edit dialog hydrates full content rather than empty summary text.
	longText := "prefix-marker " + strings.Repeat("abcdefghij", 120) + " suffix-marker"
	item, err := st.SaveText(longText, store.SaveOptions{})
	if err != nil {
		t.Fatal(err)
	}
	a.reload()

	tt := ui.NewTester(a.view, panelWidth, panelHeight)
	rect, ok := tt.Find(item.Preview)
	if !ok {
		t.Fatalf("expected text card in view (preview=%q)", item.Preview)
	}

	// Open Edit Content from context menu.
	tt.RightClickAt(rect.X+16, rect.Y+rect.H/2)
	editInfo, ok := tt.AccessByRole(ui.RoleMenuItem, msgs.CardMenuEditContent())
	if !ok {
		t.Fatalf("expected Edit Content menu item, got %q", tt.Menu())
	}
	clickCenter(tt, editInfo.Bounds)

	if !a.textEditor.open || a.textEditor.itemID != item.ID || a.textEditor.content != longText {
		t.Fatalf("expected hydrated full text in editor, open=%v id=%d len=%d", a.textEditor.open, a.textEditor.itemID, len(a.textEditor.content))
	}
	if !a.hasBlockingModal() {
		t.Fatalf("expected hasBlockingModal true while text editor is open")
	}

	// Empty content should stay open and show the toast above the open editor dialog.
	a.textEditor.content = "   "
	tt.Frame()
	if err := tt.Click(msgs.TextEditorSave()); err != nil {
		t.Fatalf("click save empty: %v", err)
	}
	if !a.textEditor.open {
		t.Fatalf("expected editor to stay open on empty content")
	}
	if !tt.HasText(msgs.TextEditorEmptyErr()) {
		t.Fatalf("expected empty-content toast visible while editor dialog is open, texts=%q", tt.Texts())
	}
	if _, ok := tt.AccessByRole(ui.RoleStatus, msgs.TextEditorEmptyErr()); !ok {
		t.Fatalf("expected toast status element above modal dialog (not inert behind it)")
	}

	// Modify text to a URL and save via Save button.
	a.textEditor.content = "https://example.com/updated-snippet"
	tt.Frame()
	if err := tt.Click(msgs.TextEditorSave()); err != nil {
		t.Fatalf("click save: %v", err)
	}
	if a.textEditor.open {
		t.Fatalf("expected editor closed after save")
	}
	updated, err := st.GetByID(item.ID)
	if err != nil {
		t.Fatal(err)
	}
	if updated.Text != "https://example.com/updated-snippet" || updated.Kind != store.KindURL {
		t.Fatalf("expected updated URL item, got kind=%s text=%q", updated.Kind, updated.Text)
	}

	// Save edited text via Ctrl+Enter shortcut.
	a.openEditTextEditor(updated)
	tt.Frame()
	a.textEditor.content = "Updated via shortcut"
	tt.Frame()
	tt.Key(ui.Ctrl, ui.KeyEnter)
	if a.textEditor.open {
		t.Fatalf("expected Ctrl+Enter to save and close text editor")
	}
	updated2, err := st.GetByID(item.ID)
	if err != nil {
		t.Fatal(err)
	}
	if updated2.Text != "Updated via shortcut" {
		t.Fatalf("unexpected updated item after Ctrl+Enter: %+v", updated2)
	}

	// Cancel with Escape.
	a.openEditTextEditor(updated2)
	tt.Frame()
	tt.Key(0, ui.KeyEscape)
	if a.textEditor.open {
		t.Fatalf("expected Escape to close text editor")
	}

	// Closing via backdrop (DialogBase toggling textEditor.open to false) must clear stale editor state.
	a.openEditTextEditor(updated2)
	tt.Frame()
	a.textEditor.open = false
	tt.Frame()
	if a.textEditor.itemID != 0 || a.textEditor.content != "" {
		t.Fatalf("expected backdrop close to clear editor state, got id=%d content=%q", a.textEditor.itemID, a.textEditor.content)
	}
}
