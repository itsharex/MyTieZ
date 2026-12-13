package app

import (
	"log"
	"os"
	"runtime/debug"
	"strings"
	"sync/atomic"
	"time"

	"mytiez/internal/store"
	"mytiez/internal/sys"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
)

const (
	// warmThumbCacheLimit keeps up to 4 recently viewed thumbnails (~3-4 MB at
	// 850x250) intact on panel hide when process memory is healthy so MyGo's D3D11
	// renderer reuses existing textures instead of creating new IDs on every show.
	warmThumbCacheLimit = 4
	// heapReleaseDelay returns idle Go heap spans to the OS shortly after hiding
	// without evicting warm bitmaps, preventing working set from creeping up.
	heapReleaseDelay = 5 * time.Second
	// idleUnloadDelay unloads hidden UI caches and item slices after the panel
	// stays hidden for 10 minutes (inspired by CopyQ's tab expiration), allowing
	// long-running background instances to settle at minimal RAM usage.
	idleUnloadDelay = 10 * time.Minute
)

type clipApp struct {
	iconPNG        []byte
	store          *store.Store
	settings       store.Settings
	panel          *mygo.Window
	clipWatch      clipWatchState
	hotkeys        globalHotkeysState
	items          []store.ClipItem
	search         searchState
	filterIdx      int // 0: all, 1: text, 2: image, 3: file, 4: link, 5: code, 6: rich text
	selected       int
	listUI         historyListUIState
	tags           tagState
	loaded         loadedHistoryState
	sortMenu       sortMenuState
	tray           trayState

	thumbs      *bitmapCache
	appIcons    *bitmapCache
	richCache   richSpanCacheState
	themeCache  themeCacheState
	renderCache cardRenderCacheState
	sensitive   sensitiveRevealState
	extEdit     externalEditState
	cardMenu    cardMenuState

	panelWin  panelWindowState
	noActivate noActivateState
	edgeDock  edgeDockState
	panelSize panelSizeState
	adminOps  adminOpsState
	quitting  bool
	persist   settingsPersistState
	memTrim   memTrimState
	memDebug  memDebugState
	updater   updaterState

	settingsPage   settingsPageState
	confirm        confirmDialogState
	clearUndo      clearUndoState
	scrollUI       scrollRevealState
	expanded       settingsGroupExpanded
	settingsSearch settingsSearchState
	settingsWide   settingsWideState
	accentPicker   *accentPickerState
	fontPicker     fontPickerState
	uiScale        uiScaleSliderState
	copyRulesUI    copyRulesUIState
	hotkeyRec      hotkeyRecorderState
	queue          pasteQueueState
	multiSelect    multiSelectState
	toast          toastState
	saveQueue      saveQueueState
	backup         backupDialogState
	textEditor     textEditorState
	widePreview    widePreviewState
	stickers       stickerManagerState
	lanSync        lanSyncState
}

type memTrimState struct {
	heapTimer *time.Timer
	heapGen   uint64
	idleTimer *time.Timer
	idleGen   uint64
	trimming  atomic.Bool
}

func newClipApp(st *store.Store, iconPNG []byte) *clipApp {
	cfg := store.DefaultSettings()
	if st != nil {
		if loaded, err := st.LoadSettings(); err == nil {
			cfg = loaded
		}
	}
	a := &clipApp{
		iconPNG:    iconPNG,
		store:      st,
		settings:   cfg,
		selected:   -1,
		scrollUI:   scrollRevealState{atTop: true, controlsCollapsed: !cfg.PinSearchBox},
		panelWin:   panelWindowState{pinned: !cfg.AutoHideOnBlur},
		noActivate: noActivateState{active: supportsNoFocusMode() && cfg.NoFocusMode},
		thumbs:     newBitmapCacheWithBudget(1, maxThumbCacheBytes),
		appIcons:   newBitmapCacheWithBudget(2, maxAppIconCacheBytes),
	}
	a.refreshLanSyncRuntimeOpts()
	return a
}

// Run starts the clipboard manager application.
func Run(iconPNG []byte) {
	if handled, code := sys.HandleElevatedAutostartCLI(); handled {
		os.Exit(code)
	}
	sys.PrepareElevatedRestart()
	if os.Getenv("GOGC") == "" {
		debug.SetGCPercent(50)
	}
	if os.Getenv("GOMEMLIMIT") == "" {
		debug.SetMemoryLimit(96 << 20)
	}
	if !mygo.App.RequestSingleInstanceLock() {
		return
	}

	st, err := store.OpenStore("")
	if err != nil {
		log.Fatalf("open store: %v", err)
	}
	defer st.Close()

	app := newClipApp(st, iconPNG)
	mygo.App.SetActivationPolicy(mygo.ActivationPolicyAccessory)
	mygo.App.OnWindowAllClosed(func() {})
	mygo.Theme.SetSource(themeSourceFor(app.settings.ColorMode))
	mygo.App.OnSecondInstance(func([]string, string) {
		app.showPanel()
	})
	mygo.App.WhenReady(app.ready)

	if err := mygo.App.Run(); err != nil {
		log.Printf("run app: %v", err)
	}
}

func (a *clipApp) toggleWindowPin() {
	a.applyAutoHide(a.panelWin.pinned)
	a.persistSettings()
}

func (a *clipApp) applyAutoHide(autoHide bool) {
	a.settings.AutoHideOnBlur = autoHide
	a.panelWin.pinned = !autoHide
	if a.panel != nil && mygo.App.IsReady() {
		a.panel.SetAlwaysOnTop(a.shouldPanelAlwaysOnTop(!a.noActivate.active))
	}
	a.syncOutsideClickWatch()
}

func (a *clipApp) stopHeapReleaseTimer() {
	a.memTrim.heapGen++
	if a.memTrim.heapTimer != nil {
		a.memTrim.heapTimer.Stop()
		a.memTrim.heapTimer = nil
	}
}

func (a *clipApp) scheduleHeapRelease() {
	a.stopHeapReleaseTimer()
	if a.panel == nil || a.quitting {
		return
	}
	panel := a.panel
	gen := a.memTrim.heapGen
	a.memTrim.heapTimer = time.AfterFunc(heapReleaseDelay, func() {
		panel.Update(func() {
			a.releaseHiddenHeapForGen(gen)
		})
	})
}

func (a *clipApp) releaseHiddenHeapForGen(gen uint64) {
	if gen != a.memTrim.heapGen {
		return
	}
	a.releaseHiddenHeap()
}

// releaseHiddenHeap returns idle Go heap spans to the OS after the panel stays
// hidden briefly (heapReleaseDelay), without clearing warm bitmaps so D3D11
// textures stay reusable. Only if total working set still exceeds 128 MB after
// FreeOSMemory does it shrink SQLite, trim OS working set, and clear warm caches.
func (a *clipApp) releaseHiddenHeap() {
	a.stopHeapReleaseTimer()
	if a.quitting || (a.panel != nil && a.panel.IsVisible()) {
		return
	}
	a.recordMemDebugEvent("heap_release")
	if a.clearUndo.batch != nil || a.clearUndo.pendingToast {
		a.discardClearUndo()
		a.clearUndo.closeToast = true
	}
	if a.memTrim.trimming.CompareAndSwap(false, true) {
		st := a.store
		panel := a.panel
		go func() {
			defer a.memTrim.trimming.Store(false)
			debug.FreeOSMemory()
			if sys.WorkingSetBytes() <= sys.MemoryTrimThresholdBytes {
				return
			}
			if st != nil {
				st.ShrinkMemory()
			}
			if sys.WorkingSetBytes() > sys.MemoryTrimThresholdBytes {
				debug.FreeOSMemory()
				sys.TrimMemory()
				if panel != nil {
					panel.Update(a.clearHiddenWarmCaches)
				}
			}
		}()
	}
}

func (a *clipApp) clearHiddenWarmCaches() {
	if a.quitting || (a.panel != nil && a.panel.IsVisible()) {
		return
	}
	if a.thumbs != nil {
		a.thumbs.clear()
	}
	a.widePreview.clearImageCache()
	a.widePreview.invalidateHydrated(0)
	a.widePreview.clearSelection()
	if a.appIcons != nil {
		a.appIcons.clear()
	}
	a.richCache.clear()
	a.recordMemDebugEvent("clear_warm_caches")
}

// releaseImagePasteMemory returns transient full-resolution image decode
// buffers to the OS immediately after writing an image to the clipboard,
// including when the window is pinned or in click-copy-only mode. OS working
// set trimming only runs if total working set still exceeds the 128 MB active
// threshold so foreground/warm pages are not paged out unnecessarily.
func (a *clipApp) releaseImagePasteMemory() {
	if a.memTrim.trimming.CompareAndSwap(false, true) {
		go func() {
			defer a.memTrim.trimming.Store(false)
			debug.FreeOSMemory()
			sys.TrimMemory()
		}()
	}
}

func (a *clipApp) stopIdleUnloadTimer() {
	a.memTrim.idleGen++
	if a.memTrim.idleTimer != nil {
		a.memTrim.idleTimer.Stop()
		a.memTrim.idleTimer = nil
	}
}

func (a *clipApp) scheduleIdleUnload() {
	a.stopIdleUnloadTimer()
	if a.panel == nil || a.quitting {
		return
	}
	panel := a.panel
	gen := a.memTrim.idleGen
	a.memTrim.idleTimer = time.AfterFunc(idleUnloadDelay, func() {
		panel.Update(func() {
			a.unloadHiddenIdleStateForGen(gen)
		})
	})
}

func (a *clipApp) unloadHiddenIdleStateForGen(gen uint64) {
	if gen != a.memTrim.idleGen {
		return
	}
	a.unloadHiddenIdleState()
}

// unloadHiddenIdleState releases UI lists and caches after the panel stays hidden
// for idleUnloadDelay, similar to CopyQ's expired tab unloading. The next showPanel
// reloads fresh summaries seamlessly via reloadIfStale.
func (a *clipApp) unloadHiddenIdleState() {
	a.stopIdleUnloadTimer()
	if a.quitting || (a.panel != nil && a.panel.IsVisible()) {
		return
	}
	if a.clearUndo.batch != nil || a.clearUndo.pendingToast {
		a.discardClearUndo()
		a.clearUndo.closeToast = true
	}
	if a.thumbs != nil {
		a.thumbs.clear()
	}
	a.widePreview.clearImageCache()
	a.widePreview.invalidateHydrated(0)
	a.widePreview.clearSelection()
	if a.appIcons != nil {
		a.appIcons.clear()
	}
	a.richCache.clear()
	a.renderCache.clear()
	a.tags.clearRenderCache()
	a.search.hits = nil
	a.items = nil
	a.selected = -1
	a.loaded.revision = 0
	a.sensitive.ver++
	a.cardMenu.clearStatCache()
	a.cardMenu.fileOpen = nil
	a.recordMemDebugEvent("idle_unload")

	if a.memTrim.trimming.CompareAndSwap(false, true) {
		st := a.store
		go func() {
			defer a.memTrim.trimming.Store(false)
			if st != nil {
				st.ShrinkMemory()
			}
			debug.FreeOSMemory()
			sys.TrimIdleMemory()
		}()
	}
}

// releaseHiddenMemory prunes ephemeral hidden-panel state on hide while keeping
// up to warmThumbCacheLimit (4) recently viewed thumbnails intact. Over-128 MB
// trimming is deferred to releaseHiddenHeap() (5s) so transient spikes do not
// immediately evict warm caches or thrash OS working set pages.
func (a *clipApp) releaseHiddenMemory() {
	a.cardMenu.clearStatCache()
	if strings.TrimSpace(a.search.query) == "" {
		a.search.hits = nil
	}
	if a.thumbs != nil {
		a.thumbs.setActiveKeys(map[string]struct{}{})
		if a.thumbs.len() > warmThumbCacheLimit {
			a.thumbs.pruneTo(warmThumbCacheLimit)
		}
	}
	a.widePreview.clearImageCache()
	a.widePreview.invalidateHydrated(0)
	a.widePreview.clearSelection()
}

func (a *clipApp) panelWidth() float32 {
	winW := float32(a.settings.WindowWidth)
	if a.panel != nil {
		if w, _ := a.panel.Size(); w > 0 {
			winW = float32(w)
		}
	}
	if winW <= 0 {
		winW = panelWidth
	}
	return winW
}

func (a *clipApp) saveWindowSize() {
	if a.panel == nil {
		return
	}
	w, h := a.panel.Size()
	a.savePanelSize(w, h)
}

func (a *clipApp) savePanelSize(w, h int) {
	if w < minPanelWidth || h < minPanelHeight {
		return
	}
	if w == a.panelSize.adaptiveW && h == a.panelSize.adaptiveH {
		return
	}
	a.panelSize.adaptiveW = 0
	a.panelSize.adaptiveH = 0
	if a.settings.WindowWidth == w && a.settings.WindowHeight == h {
		return
	}
	a.settings.WindowWidth = w
	a.settings.WindowHeight = h
	a.persistSettings()
}

func (a *clipApp) ready() {
	a.applyColorMode()
	d := mygo.Screen.DisplayNearestPoint(mygo.Screen.CursorScreenPoint())
	winW, winH := a.targetPanelSize(d.WorkArea)
	a.recordAdaptivePanelSize(winW, winH)
	a.refreshAutoUIScaleForWorkArea(d.WorkArea)

	a.panel = mygo.NewWindow(mygo.WindowOptions{
		Title:           "MyTieZ",
		Panel:           true,
		AlwaysOnTop:     a.shouldPanelAlwaysOnTop(!a.noActivate.active),
		Hidden:          true,
		Frameless:       true,
		Transparent:     true,
		BackgroundColor: "transparent",
		Vibrancy:        a.activePreset().Vibrancy(),
		CornerRadius:    panelCornerRadius,
		Width:           winW,
		Height:          winH,
		MinWidth:        minPanelWidth,
		MinHeight:       minPanelHeight,
		StateKey:        "main-panel",
		Content:         ui.View(a.view),
	})

	a.panel.OnResize(func() {
		if a.panelWin.resizeTimer != nil {
			a.panelWin.resizeTimer.Reset(300 * time.Millisecond)
			return
		}
		a.panelWin.resizeTimer = time.AfterFunc(300*time.Millisecond, func() {
			if a.panel != nil {
				a.panel.Update(a.saveWindowSize)
			}
		})
	})
	a.panel.OnMove(a.refreshAutoUIScale)
	a.uiScale.stopDisplays = mygo.Screen.OnDisplaysChanged(func() {
		if a.panel != nil {
			a.panel.Update(a.refreshAutoUIScale)
		}
	})
	a.panel.OnClose(func(e *mygo.CloseEvent) {
		a.cancelHotkeyRecording()
		a.saveWindowSize()
		if a.quitting || !a.panel.IsVisible() {
			return
		}
		e.PreventDefault()
		a.hidePanel()
	})
	a.panel.OnBlur(func() {
		a.cancelHotkeyRecording()
		if !a.panelWin.pinned && !a.panelWin.blocksBlur() && !(supportsEdgeDocking() && a.settings.EdgeDocking && a.isNearDockEdge()) {
			if a.panel != nil && a.panel.IsVisible() {
				a.panelWin.lastOutsideHide = time.Now()
			}
			a.saveWindowSize()
			a.hidePanel()
		}
	})

	a.hotkeys.toggle = a.settings.Hotkey
	if supportsWinVOverride() && a.settings.OverrideWinV {
		a.applyWinVOverride()
	} else {
		a.registerFallbackHotkey()
	}
	a.syncGlobalPlainPasteHotkey()
	a.syncSequentialPasteHotkey()
	a.syncQuickPasteHotkeys()

	a.setupAppLifecycle()
	a.startMemDebugServer()
	a.syncTray()
	a.syncAutoStartOnReady()
	a.clipWatch.stop = mygo.Clipboard.OnChanged(a.onClipboardChanged)
	a.startForegroundTracker()
	if supportsEdgeDocking() {
		a.syncEdgeDocking()
	}
	a.reload()
	a.initLanSync()
	if supportsAutoUpdater() {
		a.updater.timer = time.AfterFunc(5*time.Second, func() {
			if a.panel != nil {
				a.panel.Update(func() { a.checkForUpdates(false) })
			}
		})
	}

	if !mygo.App.WasOpenedAtLogin() {
		a.showPanel()
	}
}

func (a *clipApp) startForegroundTracker() {
	if a.panelWin.stopTrack != nil {
		a.panelWin.stopTrack()
		a.panelWin.stopTrack = nil
	}
	stop, ok := sys.StartForegroundWatcher()
	if !ok {
		if currentOS == "windows" {
			log.Printf("start foreground watcher: SetWinEventHook failed")
		}
		return
	}
	a.panelWin.stopTrack = stop
}
