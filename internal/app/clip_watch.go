package app

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"log"
	"os"
	"slices"
	"strings"
	"sync"
	"time"

	"mytiez/internal/store"
	"mytiez/internal/sys"
	"mytiez/locales"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/transfer"
	"github.com/egoist/mygo/ui"
)

type clipWatchState struct {
	paused        bool
	stop          func()
	ignoreHash    string
	ignoreAltHash string
	ignoreUntil   time.Time
	ignoreClipSeq uint32
}

func (w *clipWatchState) markSelfCopyHash(hash string) {
	w.markSelfCopyHashes(hash, "")
}

func (w *clipWatchState) markSelfCopyHashes(primary, alt string) {
	w.ignoreHash = primary
	w.ignoreAltHash = alt
	w.ignoreUntil = time.Now().Add(1500 * time.Millisecond)
}

func (w *clipWatchState) captureIgnoreSeq() {
	if seq := sys.ClipboardSequenceNumber(); seq != 0 {
		w.ignoreClipSeq = seq
	}
}

type settingsPersistState struct {
	timer   *time.Timer
	pending bool
}

var ensurePastePermissionFn = sys.EnsurePastePermission

type loadedHistoryState struct {
	revision    uint64
	tagRevision uint64
	query       string
	kind        store.ClipKind
	limit       int
	sortMode    store.SortMode
}

type saveQueueState struct {
	mu      sync.Mutex
	pending []func() (int64, error)
	running bool
}

func (a *clipApp) currentKind() store.ClipKind {
	switch a.filterIdx {
	case 1:
		return store.KindText
	case 2:
		return store.KindImage
	case 3:
		return store.KindFile
	case 4:
		return store.KindURL
	case 5:
		return store.KindCode
	case 6:
		return store.KindRichText
	default:
		return ""
	}
}

type searchState struct {
	query  string
	hits   []store.ClipItem
	handle ui.Handle
	timer  *time.Timer
}

func (a *clipApp) stopSearchTimer() {
	if a.search.timer != nil {
		a.search.timer.Stop()
		a.search.timer = nil
	}
}

func (a *clipApp) defaultControlsCollapsed() bool {
	return !a.settings.PinSearchBox && strings.TrimSpace(a.search.query) == ""
}

func (a *clipApp) resetScrollPosition() {
	a.scrollUI.atTop = true
	a.scrollUI.upScrollAccum = 0
	a.listUI.scroll.Y = 0
}

func (a *clipApp) resetScrollToTop() {
	a.scrollUI.controlsCollapsed = a.defaultControlsCollapsed()
	a.resetScrollPosition()
}

func (a *clipApp) scrollListToTop() {
	if len(a.items) > 0 {
		a.listUI.list.ScrollTo(0, ui.Start)
	}
}

func (a *clipApp) syncSelectionBounds() {
	if len(a.items) == 0 {
		a.selected = -1
	} else if a.selected >= len(a.items) {
		a.selected = len(a.items) - 1
	}
}

func (a *clipApp) applyActiveTabFilter() {
	kind := a.currentKind()
	if kind == "" {
		a.items = a.search.hits
	} else {
		filtered := make([]store.ClipItem, 0, len(a.search.hits))
		for _, item := range a.search.hits {
			if item.Kind == kind {
				filtered = append(filtered, item)
			}
		}
		a.items = filtered
	}
	a.syncSelectionBounds()
}

func (a *clipApp) onTabChanged() {
	a.closeFileMenus()
	a.selected = -1
	a.resetScrollPosition()
	if strings.TrimSpace(a.search.query) != "" && a.search.timer == nil && a.search.hits != nil {
		// 搜索态下切 Tab 直接在全局命中结果内按类别过滤，无需重复查库
		a.applyActiveTabFilter()
	} else {
		a.stopSearchTimer()
		a.reload()
	}
	a.scrollListToTop()
}

func (a *clipApp) runSearchReload() {
	a.search.timer = nil
	a.selected = -1
	a.resetScrollPosition()
	a.reload()
	a.scrollListToTop()
}

func (a *clipApp) scheduleSearchReload() {
	a.stopSearchTimer()
	if a.panel == nil || strings.TrimSpace(a.search.query) == "" {
		a.runSearchReload()
		return
	}
	a.search.timer = time.AfterFunc(160*time.Millisecond, func() {
		if a.panel != nil {
			a.panel.Update(a.runSearchReload)
		}
	})
}

func (a *clipApp) historyLimit() int {
	limit := 500
	if a.settings.MaxHistory > 0 {
		limit = max(a.settings.MaxHistory, 200)
	}
	return limit
}

func (a *clipApp) reloadIfStale() {
	if a.store == nil {
		return
	}
	rev := a.store.Revision()
	kind := a.currentKind()
	limit := a.historyLimit()
	sortMode := store.NormalizeSortMode(string(a.settings.SortMode))
	if rev == a.loaded.revision &&
		a.loaded.query == a.search.query &&
		a.loaded.kind == kind &&
		a.loaded.limit == limit &&
		a.loaded.sortMode == sortMode &&
		a.store.TagRevision() == a.loaded.tagRevision {
		return
	}
	a.reload()
}

func (a *clipApp) reload() {
	if a.store == nil {
		return
	}
	limit := a.historyLimit()
	kind := a.currentKind()
	sortMode := store.NormalizeSortMode(string(a.settings.SortMode))
	rev := a.store.Revision()
	if strings.TrimSpace(a.search.query) != "" {
		// 搜索时拉取全类别匹配结果，便于在不同 Tab 间即时切换查看
		hits, err := a.store.ListSummariesSorted(a.search.query, "", limit, sortMode)
		if err != nil {
			log.Printf("list clipboard items: %v", err)
			return
		}
		a.search.hits = hits
		a.applyActiveTabFilter()
	} else {
		a.search.hits = nil
		items, err := a.store.ListSummariesSorted("", kind, limit, sortMode)
		if err != nil {
			log.Printf("list clipboard items: %v", err)
			return
		}
		a.items = items
		a.syncSelectionBounds()
	}
	a.loaded.revision = rev
	a.loaded.query = a.search.query
	a.loaded.kind = kind
	a.loaded.limit = limit
	a.loaded.sortMode = sortMode
	if tagRev := a.store.TagRevision(); tagRev != a.loaded.tagRevision {
		if tags, err := a.store.ListAllTags(); err == nil {
			a.tags.all = tags
			a.loaded.tagRevision = tagRev
		}
	}
}

func (a *clipApp) moveSelection(delta int) {
	if len(a.items) == 0 {
		a.selected = -1
		return
	}
	if a.selected < 0 {
		a.selected = 0
		a.widePreview.setActiveID(a.items[0].ID)
		a.listUI.list.ScrollIntoView(0)
		return
	}
	next := a.selected + delta
	if next < 0 {
		next = 0
	}
	if next >= len(a.items) {
		next = len(a.items) - 1
	}
	a.selected = next
	a.widePreview.setActiveID(a.items[next].ID)
	a.listUI.list.ScrollIntoView(next)
}

func (a *clipApp) togglePin(id int64) {
	if a.store == nil {
		return
	}
	pinned, err := a.store.TogglePin(id)
	if err != nil {
		log.Printf("toggle pin: %v", err)
		return
	}
	if item, ok := a.lanSyncSnapshotForEvent(id); ok {
		a.pushLanSyncItemEvent(item, "pin", pinned, nil, "")
	}
	a.syncQuickPasteHotkeys()
	a.reload()
}

func (a *clipApp) deleteItem(id int64) {
	if a.store == nil {
		return
	}
	a.closeFileMenus()
	snap, hasSnap := a.lanSyncSnapshotForEvent(id)
	if err := a.store.Delete(id); err != nil {
		log.Printf("delete item: %v", err)
		return
	}
	if hasSnap {
		a.pushLanSyncItemEvent(snap, "delete", false, nil, "")
	}
	a.removeTempFilesForID(id)
	a.removeIDFromQueueAndSelection(id)
	a.syncQuickPasteHotkeys()
	a.reload()
}

func (a *clipApp) clearUnpinned() {
	batch, ok := a.clearByScopeForUndo(clearScopeAll)
	if ok && a.store != nil {
		a.store.DiscardUndoBatch(batch)
	}
}

func (a *clipApp) clearByScopeForUndo(scope clearScope) (*store.ClearUndoBatch, bool) {
	if a.store == nil {
		return nil, false
	}
	a.closeFileMenus()
	var (
		batch *store.ClearUndoBatch
		err   error
	)
	switch scope {
	case clearScopeCurrent:
		batch, err = a.store.ClearFilteredForUndo(a.confirm.clear.query, a.confirm.clear.kind)
	case clearScopeImages:
		batch, err = a.store.ClearKindsForUndo(store.KindImage)
	case clearScopeText:
		batch, err = a.store.ClearKindsForUndo(store.TextKinds...)
	case clearScopeFiles:
		batch, err = a.store.ClearKindsForUndo(store.KindFile)
	default:
		batch, err = a.store.ClearKindsForUndo()
	}
	if err != nil {
		log.Printf("clear history (%d): %v", scope, err)
		return nil, false
	}
	if scope == clearScopeAll || scope == clearScopeImages || scope == clearScopeCurrent {
		if a.thumbs != nil {
			a.thumbs.clear()
		}
		a.widePreview.clearImageCache()
	}
	if scope == clearScopeAll || scope == clearScopeText || scope == clearScopeCurrent {
		a.richCache.clear()
	}
	a.widePreview.invalidateHydrated(0)
	a.pruneDeletedExternalEditWatches()
	a.pruneDeletedQueueItems()
	a.exitMultiSelect()
	a.reload()
	return batch, true
}

func (a *clipApp) clearAll() {
	if a.store == nil {
		return
	}
	a.discardClearUndo()
	a.clearUndo.closeToast = true
	a.closeFileMenus()
	if err := a.store.ClearAll(); err != nil {
		log.Printf("clear all: %v", err)
		return
	}
	a.cleanupTempFiles()
	a.clearPasteQueue()
	a.exitMultiSelect()
	a.thumbs.clear()
	a.richCache.clear()
	a.syncQuickPasteHotkeys()
	a.reload()
}

func (a *clipApp) persistSettings() {
	a.refreshLanSyncRuntimeOpts()
	if a.persist.timer != nil {
		a.persist.timer.Stop()
		a.persist.timer = nil
	}
	a.persist.pending = false
	if a.store == nil {
		return
	}
	if err := a.store.SaveSettings(a.settings); err != nil {
		log.Printf("save settings: %v", err)
	}
}

func (a *clipApp) schedulePersistSettings() {
	a.refreshLanSyncRuntimeOpts()
	a.persist.pending = true
	if a.persist.timer != nil {
		a.persist.timer.Reset(300 * time.Millisecond)
		return
	}
	a.persist.timer = time.AfterFunc(300*time.Millisecond, func() {
		if a.panel != nil {
			a.panel.Update(a.flushPendingSettingsPersist)
		}
	})
}

func (a *clipApp) flushPendingSettingsPersist() {
	if a.persist.timer != nil {
		a.persist.timer.Stop()
		a.persist.timer = nil
	}
	if !a.persist.pending {
		return
	}
	a.persistSettings()
}

func (a *clipApp) resetSettings() {
	wasElevated := a.settings.ElevatedAutoStart
	if a.store == nil {
		a.settings = store.DefaultSettings()
	} else {
		cfg, err := a.store.ResetSettings()
		if err != nil {
			log.Printf("reset settings: %v", err)
			return
		}
		a.settings = cfg
	}
	a.applyAutoHide(a.settings.AutoHideOnBlur)
	a.uiScale.dragging = false
	a.applyNoFocusMode(a.settings.NoFocusMode)
	a.syncTray()
	a.scrollUI.controlsCollapsed = a.defaultControlsCollapsed()
	a.richCache.clear()
	a.applyBackdrop()
	a.applyColorMode()
	if mygo.App.IsReady() {
		if err := setOpenAtLoginFn(a.settings.AutoStart); err != nil {
			log.Printf("reset open at login: %v", err)
		}
		if wasElevated && elevatedAutoStartSupportedFn() {
			a.setElevatedAutoStart(false)
		}
		a.applyWinVOverride()
	}
	if a.panel != nil {
		workArea := panelDisplay(a.panel).WorkArea
		a.refreshAutoUIScaleForWorkArea(workArea)
		aw, ah := a.targetPanelSize(workArea)
		a.recordAdaptivePanelSize(aw, ah)
		a.panel.SetSize(aw, ah)
	}
	a.syncGlobalPlainPasteHotkey()
	a.syncQuickPasteHotkeys()
	a.clearPasteQueue()
	a.exitMultiSelect()
	a.lanSync.portLoaded = false
	a.lanSync.deviceNameLoaded = false
	a.cancelPeerAliasEdit()
	a.clearRemoveTrustedPeerConfirm()
	if a.lanSync.mgr != nil {
		a.syncLanSyncConfig()
	}
	if a.loaded.sortMode != a.settings.SortMode {
		a.reload()
	}
}

func (a *clipApp) hydrateItem(item store.ClipItem) store.ClipItem {
	if a.store == nil || item.ID == 0 {
		return item
	}
	needsText := item.Text == "" && (item.Kind == store.KindText || item.Kind == store.KindURL || item.Kind == store.KindCode || item.Kind == store.KindRichText)
	if !needsText && item.Kind != store.KindRichText {
		return item
	}
	if full, err := a.store.GetByID(item.ID); err == nil {
		return full
	}
	return item
}

var writeClipItemFn = writeClipItem

func (a *clipApp) pasteSelected() {
	if len(a.items) == 0 {
		return
	}
	idx := a.selected
	if idx < 0 || idx >= len(a.items) {
		idx = 0
	}
	a.pasteItem(a.items[idx], false)
}

type pasteOptions struct {
	plainText      bool
	forcePaste     bool
	fromBackground bool
}

func (a *clipApp) plainPasteUsesSelection(panelVisible bool) bool {
	if !panelVisible {
		return false
	}
	if a.settingsPage.open || a.tags.editingID != 0 || a.multiSelect.active ||
		a.hasBlockingModal() {
		return false
	}
	return a.selected >= 0 && a.selected < len(a.items)
}

func (a *clipApp) pasteLatestPlainTextGlobal() {
	if a.hotkeyRec.recording {
		return
	}
	panelVisible := a.panel != nil && a.panel.IsVisible()
	if a.plainPasteUsesSelection(panelVisible) {
		a.pasteItemWithOptions(a.items[a.selected], pasteOptions{
			plainText:  true,
			forcePaste: true,
		})
		return
	}
	if a.store == nil {
		return
	}
	item, err := a.store.LatestItem()
	if err != nil {
		return
	}
	a.pasteItemWithOptions(item, pasteOptions{
		plainText:      true,
		forcePaste:     true,
		fromBackground: !panelVisible,
	})
}

func (a *clipApp) pasteQuickPinned(index int) {
	if a.hotkeyRec.recording || a.store == nil || index < 0 || index >= maxQuickPasteSlots {
		return
	}
	item, err := a.store.PinnedItemAt(index)
	if err != nil {
		return
	}
	panelVisible := a.panel != nil && a.panel.IsVisible()
	a.pasteItemWithOptions(item, pasteOptions{
		plainText:      false,
		forcePaste:     true,
		fromBackground: !panelVisible,
	})
}

func (a *clipApp) pasteItem(raw store.ClipItem, plainText bool) {
	a.pasteItemWithOptions(raw, pasteOptions{plainText: plainText})
}

func (a *clipApp) pasteItemWithOptions(raw store.ClipItem, opts pasteOptions) bool {
	plainText := opts.plainText
	item := a.hydrateItem(raw)
	if item.HTML != "" && item.Text != "" {
		plainHash := store.TextContentHash(item.Text, "")
		if plainText {
			a.clipWatch.markSelfCopyHash(plainHash)
		} else {
			a.clipWatch.markSelfCopyHashes(item.Hash, plainHash)
		}
	} else {
		a.clipWatch.markSelfCopyHash(item.Hash)
	}

	if mygo.App.IsReady() || writeClipItemFn != nil {
		if err := writeClipItemFn(item, plainText); err != nil {
			log.Printf("write clipboard: %v", err)
			return false
		}
		a.clipWatch.captureIgnoreSeq()
		if item.Kind == store.KindImage && mygo.App.IsReady() {
			a.releaseImagePasteMemory()
		}
	}
	copyOnly := a.settings.ClickCopyOnly && !opts.forcePaste
	willAutoHide := !copyOnly && !opts.fromBackground && a.panel != nil && !a.panelWin.pinned
	willDeleteAfterPaste := !copyOnly && a.settings.DeleteAfterPaste && a.store != nil && item.ID > 0
	if item.ID > 0 && !willDeleteAfterPaste {
		a.pushHistoryItemToLanSync(item.ID)
	}
	if willDeleteAfterPaste {
		if err := a.store.Delete(item.ID); err != nil {
			log.Printf("delete after paste: %v", err)
		} else {
			a.removeTempFilesForID(item.ID)
			a.removeIDFromQueueAndSelection(item.ID)
			a.syncQuickPasteHotkeys()
			if !willAutoHide {
				a.reload()
			}
		}
	} else if a.store != nil && item.ID > 0 {
		if err := a.store.RecordUse(item.ID, a.settings.MoveToTopOnPaste); err != nil {
			log.Printf("record item use: %v", err)
		} else if !willAutoHide {
			a.reload()
		}
	}
	if copyOnly {
		a.setQuickStatus(locales.StatusCopied())
		return true
	}
	if appIsReadyFn() && !opts.fromBackground {
		if err := ensurePastePermissionFn(); errors.Is(err, sys.ErrAccessibilityPermission) {
			if willAutoHide {
				a.reloadIfStale()
			}
			a.setAccessibilityGuideStatus()
			return true
		}
	}
	wasNoActivate := a.noActivate.active
	restoreFocus := !opts.fromBackground && a.panelWin.pinned && !wasNoActivate
	if !opts.fromBackground {
		if willAutoHide {
			// Hide the window first so focus returns to the target app immediately;
			// hidden list settlement runs below in parallel with the paste timer.
			a.hidePanelWindow()
		} else if a.panelWin.pinned && supportsNoFocusMode() && a.settings.NoFocusMode && !wasNoActivate {
			a.setPanelNoActivate(true)
		}
	}
	if appIsReadyFn() {
		method := a.settings.PasteMethod
		text := item.Text
		isTextKind := item.Kind == store.KindText || item.Kind == store.KindRichText || item.Kind == store.KindURL || item.Kind == store.KindCode
		fromBackground := opts.fromBackground
		go func() {
			if fromBackground {
				time.Sleep(30 * time.Millisecond)
			} else if restoreFocus {
				sys.RestoreForegroundWindow()
				time.Sleep(70 * time.Millisecond)
			} else if wasNoActivate {
				time.Sleep(30 * time.Millisecond)
			} else {
				time.Sleep(60 * time.Millisecond)
			}
			sendFn := func() error {
				return sys.SendPasteWith(method, text, isTextKind)
			}
			var err error
			if method == "game_mode" && isTextKind && text != "" {
				err = sendFn()
			} else {
				err = runWithTimeout(pasteTimeout, sendFn)
			}
			if err != nil {
				log.Printf("send paste: %v", err)
				if errors.Is(err, sys.ErrAccessibilityPermission) && a.panel != nil {
					a.panel.Update(func() {
						if a.panel == nil {
							return
						}
						if fromBackground && !a.panel.IsVisible() {
							a.showPanel()
						}
						if a.panel.IsVisible() {
							a.setAccessibilityGuideStatus()
						}
					})
				}
			}
		}()
	}
	if willAutoHide {
		a.finishHidePanel()
	}
	return true
}

func writeClipItem(item store.ClipItem, plainText bool) error {
	if !mygo.App.IsReady() {
		return nil
	}
	switch item.Kind {
	case store.KindText, store.KindRichText, store.KindURL, store.KindCode:
		if item.HTML != "" && (!plainText || item.Text == "") {
			return mygo.Clipboard.Write(transfer.New(transfer.NewItem(
				transfer.Bytes(transfer.Text, []byte(item.Text)),
				transfer.Bytes(transfer.HTML, []byte(item.HTML)),
			)))
		}
		return mygo.Clipboard.Write(transfer.New(transfer.NewItem(
			transfer.Bytes(transfer.Text, []byte(item.Text)),
		)))
	case store.KindImage:
		if err := sys.WriteClipboardImageFile(item.ImagePath); err == nil {
			return nil
		} else if !errors.Is(err, sys.ErrClipboardUnsupported) {
			return err
		}
		b, err := os.ReadFile(item.ImagePath)
		if err != nil {
			return err
		}
		return mygo.Clipboard.Write(transfer.New(transfer.NewItem(
			transfer.Bytes(transfer.PNG, b),
		)))
	case store.KindFile:
		return mygo.Clipboard.WriteFiles(item.Files...)
	default:
		return nil
	}
}

func (a *clipApp) onClipboardChanged() {
	if a.clipWatch.paused {
		return
	}
	if seq := sys.ClipboardSequenceNumber(); seq != 0 && seq == a.clipWatch.ignoreClipSeq && time.Now().Before(a.clipWatch.ignoreUntil) {
		return
	}
	formats := mygo.Clipboard.Formats()
	if len(formats) == 0 {
		return
	}
	pref, ok := transfer.PreferredFormat(formats, transfer.FileList, transfer.URIList, transfer.PNG, transfer.HTML, transfer.Text)
	if !ok {
		return
	}

	sourceApp, sourcePath := sys.CaptureClipboardSource()
	ignoredSource, appCleanupRaws := store.EvaluateCopySource(
		a.settings.CopyRulesEnabled,
		a.settings.AppCopyRules,
		sourceApp,
		sourcePath,
	)
	if ignoredSource {
		return
	}
	opts := store.SaveOptions{
		Deduplicate: a.settings.Deduplicate,
		MaxHistory:  a.settings.MaxHistory,
		SourceApp:   sourceApp,
		SourcePath:  sourcePath,
	}

	switch pref {
	case transfer.FileList, transfer.URIList:
		if !a.settings.CaptureFiles {
			return
		}
		files, err := mygo.Clipboard.ReadFiles()
		if err != nil || len(files) == 0 {
			return
		}
		if h, err := store.FilesContentHash(files); err == nil {
			if a.shouldIgnore(h) {
				return
			}
			opts.PrecomputedHash = h
		}
		a.saveAsync(func() (int64, error) {
			it, err := a.store.SaveFiles(files, opts)
			return it.ID, err
		})
	case transfer.PNG:
		data, err := mygo.Clipboard.ReadFormat(transfer.PNG)
		if err != nil || len(data) == 0 {
			return
		}
		sum := sha256.Sum256(data)
		h := hex.EncodeToString(sum[:])
		if a.shouldIgnore(h) {
			return
		}
		opts.PrecomputedHash = h
		a.saveAsync(func() (int64, error) {
			it, err := a.store.SaveImage(data, opts)
			return it.ID, err
		})
	case transfer.HTML, transfer.Text:
		data, err := mygo.Clipboard.ReadFormat(transfer.Text)
		if err != nil || len(data) == 0 {
			return
		}
		text := string(data)
		if strings.TrimSpace(text) == "" {
			return
		}
		var htmlStr string
		if a.settings.CaptureRichText && slices.Contains(formats, transfer.HTML) {
			if htmlData, err := mygo.Clipboard.ReadFormat(transfer.HTML); err == nil && len(htmlData) > 0 {
				htmlStr = normalizeCapturedHTML(htmlData, text)
			}
		}
		h := store.TextContentHash(text, htmlStr)
		if a.shouldIgnore(h) {
			return
		}
		finalHash := h
		if a.settings.CopyRulesEnabled {
			origText, origHTML := text, htmlStr
			var skip bool
			text, htmlStr, skip = a.applyCopyRulesToText(text, htmlStr, appCleanupRaws)
			if skip {
				return
			}
			if text != origText || htmlStr != origHTML {
				if cleanedHash := store.TextContentHash(text, htmlStr); cleanedHash != h {
					if a.shouldIgnore(cleanedHash) {
						return
					}
					finalHash = cleanedHash
				}
			}
		}
		opts.HTML = htmlStr
		opts.PrecomputedHash = finalHash
		snap := privacySnapshot{
			enabled:     a.settings.PrivacyProtection,
			kinds:       slices.Clone(a.settings.PrivacyKinds),
			customRules: a.settings.PrivacyCustomRules,
		}
		a.saveAsync(func() (int64, error) {
			it, err := a.saveTextWithPrivacySnapshot(text, opts, snap)
			return it.ID, err
		})
	}
}

type privacySnapshot struct {
	enabled     bool
	kinds       []string
	customRules string
}

func normalizeCapturedHTML(htmlData []byte, plainText string) string {
	htmlStr := decodeClipboardHTML(htmlData)
	if htmlStr != "" && !isMeaningfulRichHTML(htmlStr, plainText) {
		return ""
	}
	return htmlStr
}

func (a *clipApp) saveTextWithPrivacy(text string, opts store.SaveOptions) (store.ClipItem, error) {
	return a.saveTextWithPrivacySnapshot(text, opts, privacySnapshot{
		enabled:     a.settings.PrivacyProtection,
		kinds:       a.settings.PrivacyKinds,
		customRules: a.settings.PrivacyCustomRules,
	})
}

func (a *clipApp) saveTextWithPrivacySnapshot(text string, opts store.SaveOptions, snap privacySnapshot) (store.ClipItem, error) {
	if snap.enabled && store.ContainsSensitiveInfo(text, snap.kinds, snap.customRules) {
		opts.Tags = append(opts.Tags, store.SensitiveTag)
	}
	return a.store.SaveText(text, opts)
}

func (a *clipApp) applyCopyRulesToText(text, htmlStr string, appCleanupRaws []string) (outText, outHTML string, skip bool) {
	cleaned, changed := store.ApplyCleanupRules(text, a.settings.CleanupRules, appCleanupRaws...)
	if !changed {
		return text, htmlStr, false
	}
	if strings.TrimSpace(cleaned) == "" {
		return "", "", true
	}
	// 文本已被清洗规则改写时丢弃原 HTML，避免带格式粘贴把已清除的敏感或追踪信息带回
	return cleaned, "", false
}

func (a *clipApp) shouldIgnore(h string) bool {
	if h == "" || !time.Now().Before(a.clipWatch.ignoreUntil) {
		return false
	}
	return (a.clipWatch.ignoreHash != "" && h == a.clipWatch.ignoreHash) ||
		(a.clipWatch.ignoreAltHash != "" && h == a.clipWatch.ignoreAltHash)
}

func (a *clipApp) saveAsync(fn func() (int64, error)) {
	if fn == nil {
		return
	}
	a.saveQueue.mu.Lock()
	a.saveQueue.pending = append(a.saveQueue.pending, fn)
	if a.saveQueue.running {
		a.saveQueue.mu.Unlock()
		return
	}
	a.saveQueue.running = true
	a.saveQueue.mu.Unlock()
	go a.drainSaveQueue()
}

func (a *clipApp) drainSaveQueue() {
	for {
		a.saveQueue.mu.Lock()
		if len(a.saveQueue.pending) == 0 {
			a.saveQueue.pending = nil
			a.saveQueue.running = false
			a.saveQueue.mu.Unlock()
			return
		}
		fn := a.saveQueue.pending[0]
		a.saveQueue.pending[0] = nil
		a.saveQueue.pending = a.saveQueue.pending[1:]
		a.saveQueue.mu.Unlock()

		var savedID int64
		err := runWithTimeout(saveAsyncTimeout, func() error {
			id, err := fn()
			savedID = id
			return err
		})
		if err != nil {
			log.Printf("save clipboard item: %v", err)
			continue
		}
		if a.panel != nil {
			panel := a.panel
			id := savedID
			panel.Update(func() {
				a.onItemSaved(id)
				a.pushItemToLanSync(id)
				if !panel.IsVisible() {
					if a.loaded.revision != 0 {
						a.settleHiddenState()
					}
					return
				}
				wasAtTop := a.listUI.scroll.Y <= atTopEpsilon
				a.reload()
				if wasAtTop && len(a.items) > 0 {
					a.listUI.scroll.Y = 0
					a.listUI.list.ScrollTo(0, ui.Start)
				}
			})
		}
	}
}
