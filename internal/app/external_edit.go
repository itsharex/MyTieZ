package app

import (
	"context"
	"database/sql"
	"errors"
	"log"
	"os"
	"strings"
	"time"

	"github.com/egoist/mygo"
)

const (
	externalEditDebounce = 150 * time.Millisecond
	utf8BOM              = "\uFEFF"
)

type externalFileWatcher interface {
	Next(ctx context.Context) ([]mygo.FileEvent, error)
	Close() error
}

// externalWatchFileFn can be overridden in unit tests to inject a deterministic
// watcher without starting the mygo event loop.
var externalWatchFileFn func(ctx context.Context, path string, opts mygo.FileWatchOptions) (externalFileWatcher, error)

type externalEditState struct {
	tempFiles map[string]struct{}
	watches   map[string]*externalEditWatch
	dispatch  func(func())
}

type externalEditWatch struct {
	itemID int64
	cancel context.CancelFunc
	done   chan struct{}
}

func openExternalFileWatcher(ctx context.Context, path string, opts mygo.FileWatchOptions) (externalFileWatcher, error) {
	if externalWatchFileFn != nil {
		return externalWatchFileFn(ctx, path, opts)
	}
	if !mygo.App.IsReady() {
		return nil, nil
	}
	return mygo.WatchFiles(ctx, path, opts)
}

func (a *clipApp) watchExternalEdit(itemID int64, tmpPath, initialText string) {
	if itemID <= 0 || tmpPath == "" {
		return
	}
	a.stopExternalEditWatch(tmpPath)

	ctx, cancel := context.WithCancel(context.Background())
	w, err := openExternalFileWatcher(ctx, tmpPath, mygo.FileWatchOptions{
		Debounce: externalEditDebounce,
	})
	if err != nil {
		cancel()
		log.Printf("watch external edit %q: %v", tmpPath, err)
		return
	}
	if w == nil {
		cancel()
		return
	}

	done := make(chan struct{})
	if a.extEdit.watches == nil {
		a.extEdit.watches = make(map[string]*externalEditWatch)
	}
	a.extEdit.watches[tmpPath] = &externalEditWatch{
		itemID: itemID,
		cancel: cancel,
		done:   done,
	}

	panel := a.panel
	dispatch := a.extEdit.dispatch
	go a.runExternalEditWatch(ctx, w, itemID, tmpPath, initialText, panel, dispatch, done)
}

func (a *clipApp) stopExternalEditWatch(tmpPath string) {
	if tmpPath == "" || len(a.extEdit.watches) == 0 {
		return
	}
	w, ok := a.extEdit.watches[tmpPath]
	if !ok {
		return
	}
	delete(a.extEdit.watches, tmpPath)
	w.cancel()
}

func (a *clipApp) stopAllExternalEditWatches() {
	if len(a.extEdit.watches) == 0 {
		return
	}
	watches := a.extEdit.watches
	a.extEdit.watches = nil
	for _, w := range watches {
		w.cancel()
	}
}

func (a *clipApp) pruneDeletedExternalEditWatches() {
	if a.store == nil || len(a.extEdit.watches) == 0 {
		return
	}
	for p, w := range a.extEdit.watches {
		if _, err := a.store.GetByID(w.itemID); errors.Is(err, sql.ErrNoRows) {
			a.stopExternalEditWatch(p)
			_ = os.Remove(p)
			delete(a.extEdit.tempFiles, p)
		}
	}
}

func hasExternalEditWriteEvent(events []mygo.FileEvent) bool {
	for _, ev := range events {
		if ev.Op == mygo.FileWrite || ev.Op == mygo.FileCreate {
			return true
		}
	}
	return false
}

func readExternalEditFile(ctx context.Context, path string) ([]byte, error) {
	var lastErr error
	for attempt := 0; attempt < 3; attempt++ {
		data, err := os.ReadFile(path)
		if err == nil || errors.Is(err, os.ErrNotExist) {
			return data, err
		}
		lastErr = err
		timer := time.NewTimer(50 * time.Millisecond)
		select {
		case <-ctx.Done():
			timer.Stop()
			return nil, ctx.Err()
		case <-timer.C:
		}
	}
	return nil, lastErr
}

func (a *clipApp) runExternalEditWatch(
	ctx context.Context,
	w externalFileWatcher,
	itemID int64,
	tmpPath string,
	initialText string,
	panel *mygo.Window,
	dispatch func(func()),
	done chan struct{},
) {
	defer close(done)
	defer func() { _ = w.Close() }()

	hadBOM := strings.HasPrefix(initialText, utf8BOM)
	lastSynced := initialText

	for {
		events, err := w.Next(ctx)
		if err != nil {
			return
		}
		if !hasExternalEditWriteEvent(events) {
			continue
		}
		data, err := readExternalEditFile(ctx, tmpPath)
		if err != nil {
			continue
		}
		text := string(data)
		if !hadBOM {
			text = strings.TrimPrefix(text, utf8BOM)
		}
		if strings.TrimSpace(text) == "" || text == lastSynced {
			continue
		}
		nextText := text
		applied := make(chan bool, 1)
		apply := func() {
			applied <- a.applyExternalEdit(itemID, tmpPath, nextText)
		}
		switch {
		case dispatch != nil:
			dispatch(apply)
		case panel != nil:
			panel.Update(apply)
		default:
			apply()
		}
		select {
		case ok := <-applied:
			if ok {
				lastSynced = nextText
			}
		case <-ctx.Done():
			return
		}
	}
}

func (a *clipApp) applyExternalEdit(itemID int64, tmpPath, newText string) bool {
	if a.quitting || a.store == nil {
		return false
	}
	if _, ok := a.extEdit.watches[tmpPath]; !ok {
		return false
	}
	oldItem, hasOld := a.lanSyncSnapshotForEvent(itemID)
	if _, err := a.store.UpdateText(itemID, newText, a.updateTextOptions()); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			a.stopExternalEditWatch(tmpPath)
			_ = os.Remove(tmpPath)
			delete(a.extEdit.tempFiles, tmpPath)
			return false
		}
		log.Printf("sync external edit item %d: %v", itemID, err)
		return false
	}
	if hasOld {
		a.pushLanSyncItemEvent(oldItem, "edit", false, nil, newText)
	}
	a.richCache.invalidate(itemID)
	if a.panel == nil || a.panel.IsVisible() {
		a.reload()
	}
	return true
}
