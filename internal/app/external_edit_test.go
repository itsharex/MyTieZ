package app

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"mytiez/internal/store"

	"github.com/egoist/mygo"
)

type fakeExternalWatcher struct {
	events chan []mygo.FileEvent
	closed atomic.Bool
	once   sync.Once
	done   chan struct{}
}

func newFakeExternalWatcher() *fakeExternalWatcher {
	return &fakeExternalWatcher{
		events: make(chan []mygo.FileEvent, 8),
		done:   make(chan struct{}),
	}
}

func (f *fakeExternalWatcher) Next(ctx context.Context) ([]mygo.FileEvent, error) {
	select {
	case <-ctx.Done():
		return nil, ctx.Err()
	case <-f.done:
		return nil, io.EOF
	case evs := <-f.events:
		return evs, nil
	}
}

func (f *fakeExternalWatcher) Close() error {
	f.once.Do(func() {
		f.closed.Store(true)
		close(f.done)
	})
	return nil
}

func (f *fakeExternalWatcher) emit(ops ...mygo.FileOp) {
	evs := make([]mygo.FileEvent, len(ops))
	for i, op := range ops {
		evs[i] = mygo.FileEvent{Op: op, Path: "."}
	}
	f.events <- evs
}

func waitDispatch(t *testing.T, ch <-chan func()) {
	t.Helper()
	select {
	case fn := <-ch:
		fn()
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for external edit dispatch")
	}
}

func TestExternalEditAutoWritebackAndCleanup(t *testing.T) {
	opened, _ := stubShellOpenAndFolder(t)
	st, a := newTestAppWithStore(t)
	t.Cleanup(func() { a.cleanupTempFiles() })

	dispatchCh := make(chan func(), 8)
	a.externalEditDispatch = func(fn func()) {
		dispatchCh <- fn
	}

	var mu sync.Mutex
	watchers := make(map[string]*fakeExternalWatcher)
	var gotOpts mygo.FileWatchOptions
	origWatch := externalWatchFileFn
	externalWatchFileFn = func(_ context.Context, path string, opts mygo.FileWatchOptions) (externalFileWatcher, error) {
		w := newFakeExternalWatcher()
		mu.Lock()
		watchers[path] = w
		gotOpts = opts
		mu.Unlock()
		return w, nil
	}
	t.Cleanup(func() { externalWatchFileFn = origWatch })

	item, err := st.SaveText("initial external text", store.SaveOptions{})
	if err != nil {
		t.Fatal(err)
	}
	a.reload()

	a.openItem(item)
	if len(*opened) != 1 {
		t.Fatalf("expected temp file opened, got %q", *opened)
	}
	tmpPath := (*opened)[0]
	if gotOpts.Debounce != externalEditDebounce {
		t.Fatalf("expected debounce %v, got %v", externalEditDebounce, gotOpts.Debounce)
	}

	mu.Lock()
	w := watchers[tmpPath]
	mu.Unlock()
	if w == nil {
		t.Fatalf("expected watcher registered for %q", tmpPath)
	}

	// Simulate external editor save with UTF-8 BOM and code content.
	editedCode := "func synced() {\n\treturn 42;\n}"
	if err := os.WriteFile(tmpPath, []byte(utf8BOM+editedCode), 0o600); err != nil {
		t.Fatal(err)
	}
	w.emit(mygo.FileWrite)
	waitDispatch(t, dispatchCh)

	updated, err := st.GetByID(item.ID)
	if err != nil {
		t.Fatal(err)
	}
	if updated.Text != editedCode || updated.Kind != store.KindCode {
		t.Fatalf("expected synced code item, got kind=%s text=%q", updated.Kind, updated.Text)
	}
	if len(a.items) != 1 || a.items[0].Hash != store.TextContentHash(editedCode, "") {
		t.Fatalf("expected UI list reloaded with updated hash, got %+v", a.items)
	}

	// Whitespace-only save should be ignored and keep previous DB content.
	if err := os.WriteFile(tmpPath, []byte("   \r\n\t "), 0o600); err != nil {
		t.Fatal(err)
	}
	w.emit(mygo.FileWrite)
	select {
	case <-dispatchCh:
		t.Fatal("expected whitespace-only write ignored")
	case <-time.After(80 * time.Millisecond):
	}

	// Atomic recreate (FileRemove followed by FileCreate) should still sync.
	nextText := "https://example.com/after-atomic-save"
	if err := os.WriteFile(tmpPath, []byte(nextText), 0o600); err != nil {
		t.Fatal(err)
	}
	w.emit(mygo.FileRemove)
	w.emit(mygo.FileCreate)
	waitDispatch(t, dispatchCh)

	updated2, err := st.GetByID(item.ID)
	if err != nil {
		t.Fatal(err)
	}
	if updated2.Text != nextText || updated2.Kind != store.KindURL {
		t.Fatalf("expected atomic recreate synced as URL, got kind=%s text=%q", updated2.Kind, updated2.Text)
	}

	// Deleting the item stops and closes the watcher and removes the temp file.
	watchDone := a.externalEditWatches[tmpPath].done
	a.deleteItem(item.ID)
	select {
	case <-watchDone:
	case <-time.After(2 * time.Second):
		t.Fatal("expected watcher goroutine to exit after deleteItem")
	}
	if !w.closed.Load() {
		t.Fatal("expected watcher closed after deleteItem")
	}
	if _, err := os.Stat(tmpPath); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("expected temp file removed after deleteItem, stat err=%v", err)
	}
}

func TestExternalEditWatchStoppedOnLaunchErrorAndCleanup(t *testing.T) {
	st, a := newTestAppWithStore(t)
	t.Cleanup(func() { a.cleanupTempFiles() })

	var lastWatcher *fakeExternalWatcher
	origWatch := externalWatchFileFn
	externalWatchFileFn = func(_ context.Context, _ string, _ mygo.FileWatchOptions) (externalFileWatcher, error) {
		lastWatcher = newFakeExternalWatcher()
		return lastWatcher, nil
	}
	t.Cleanup(func() { externalWatchFileFn = origWatch })

	origOpen := shellOpenPath
	shellOpenPath = func(string) error { return errors.New("editor launch failed") }
	t.Cleanup(func() { shellOpenPath = origOpen })

	item, err := st.SaveText("launch failure target", store.SaveOptions{})
	if err != nil {
		t.Fatal(err)
	}
	a.openItem(item)
	if len(a.externalEditWatches) != 0 {
		t.Fatalf("expected watch stopped on launch error, active=%d", len(a.externalEditWatches))
	}
	if lastWatcher == nil {
		t.Fatal("expected watcher created before launch attempt")
	}
	select {
	case <-lastWatcher.done:
	case <-time.After(2 * time.Second):
		t.Fatal("expected watcher closed after launch error")
	}

	// RichText external open should not register a text writeback watcher.
	shellOpenPath = func(string) error { return nil }
	rich, err := st.SaveText("rich external", store.SaveOptions{HTML: "<p><b>rich</b></p>"})
	if err != nil {
		t.Fatal(err)
	}
	lastWatcher = nil
	a.openItem(rich)
	if lastWatcher != nil || len(a.externalEditWatches) != 0 {
		t.Fatalf("expected no writeback watcher for rich_text html preview")
	}

	// ClearUnpinned should prune watchers of deleted unpinned items.
	a.openItem(item)
	if len(a.externalEditWatches) != 1 {
		t.Fatalf("expected 1 active watcher, got %d", len(a.externalEditWatches))
	}
	var doneCh chan struct{}
	for _, w := range a.externalEditWatches {
		doneCh = w.done
	}
	a.clearUnpinned()
	if len(a.externalEditWatches) != 0 {
		t.Fatalf("expected watcher pruned after clearUnpinned, active=%d", len(a.externalEditWatches))
	}
	select {
	case <-doneCh:
	case <-time.After(2 * time.Second):
		t.Fatal("expected pruned watcher to exit")
	}
	if _, err := os.Stat(filepath.Join(os.TempDir(), "MyTieZ_entry_999999.txt")); err == nil {
		t.Fatal("unexpected temp file")
	}

	// If the DB row was deleted externally before writeback runs, applyExternalEdit removes the temp file too.
	orphan, err := st.SaveText("will vanish", store.SaveOptions{})
	if err != nil {
		t.Fatal(err)
	}
	a.openItem(orphan)
	orphanTmp := filepath.Join(os.TempDir(), fmt.Sprintf("MyTieZ_entry_%d.txt", orphan.ID))
	if err := st.Delete(orphan.ID); err != nil {
		t.Fatal(err)
	}
	if ok := a.applyExternalEdit(orphan.ID, orphanTmp, "edited after vanish"); ok {
		t.Fatal("expected applyExternalEdit to return false for deleted item")
	}
	if _, err := os.Stat(orphanTmp); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("expected temp file removed when item is gone, stat err=%v", err)
	}
}
