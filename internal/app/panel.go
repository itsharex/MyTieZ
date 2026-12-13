package app

import (
	"time"

	"mytiez/internal/store"
	"mytiez/internal/sys"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
)

type panelWindowState struct {
	pinned          bool
	pickingApp      bool
	draggingOut     bool
	lastShowAt      time.Time
	lastOutsideHide            time.Time
	hasShownOnce               bool
	accessibilityGuidePrompted bool
	resizeTimer                *time.Timer
	stopTrack       func()
}

func (s *panelWindowState) blocksBlur() bool {
	return s.pickingApp || s.draggingOut
}

func (a *clipApp) resetHiddenListPresentation() {
	a.stopSearchTimer()
	a.selected = -1
	a.filterIdx = 0
	a.resetScrollToTop()
	a.scrollUI.topReachedAt = time.Time{}
	a.listUI.scroll = ui.ScrollState{}
	a.scrollUI.listResetPending = true
	a.scrollUI.snapNextFrame = true
}

func (a *clipApp) settleHiddenState() {
	a.resetHiddenListPresentation()
	a.reloadIfStale()
}

func (a *clipApp) consumePendingListReset() {
	if !a.scrollUI.listResetPending {
		return
	}
	a.listUI.list = ui.ListState{}
	a.scrollUI.listResetPending = false
}

func (a *clipApp) maybePromptAccessibilityOnShow() {
	if !supportsAccessibilityGuide() || a.panelWin.accessibilityGuidePrompted || !appIsReadyFn() {
		return
	}
	a.panelWin.accessibilityGuidePrompted = true
	if hasPastePermissionFn() {
		return
	}
	_ = ensurePastePermissionFn()
	a.setAccessibilityGuideStatus()
}

func (a *clipApp) showPanel() {
	noFocus := supportsNoFocusMode() && a.settings.NoFocusMode
	a.showPanelWithFocus(!noFocus)
}

func (a *clipApp) showPanelWithFocus(focus bool) {
	if a.panel == nil {
		return
	}
	a.stopHeapReleaseTimer()
	a.stopIdleUnloadTimer()
	sys.TrackForegroundWindow()
	wasVisible := a.panel.IsVisible()
	wasDocked := a.edgeDock.pos != dockNone
	if wasDocked {
		a.undockWindow(false)
	}
	if !wasVisible {
		// 非固定窗口每次重新呼出从「全部」Tab 开始，避免遗忘停留在旧子分类中
		a.filterIdx = 0
		cursor := mygo.Screen.CursorScreenPoint()
		d := mygo.Screen.DisplayNearestPoint(cursor)
		a.refreshAutoUIScaleForWorkArea(d.WorkArea)
		w, h := a.targetPanelSize(d.WorkArea)
		curW, curH := a.panel.Size()
		if curW != w || curH != h {
			a.panel.SetSize(w, h)
		}
		a.recordAdaptivePanelSize(w, h)
		var x, y int
		if a.settings.FollowMouse {
			x, y = followMouseTarget(a.settings.FollowMouseAnchor, cursor, w, h, d.WorkArea)
		} else {
			x, y = centeredPanelTarget(w, h, d.WorkArea)
		}
		a.panel.SetPosition(x, y)
	}
	a.stopSearchTimer()
	a.closeFileMenus()
	a.selected = -1
	a.confirm.closeAll()
	a.closeTextEditor()
	a.resetScrollToTop()
	a.reloadIfStale()
	if !wasVisible || wasDocked {
		a.resetHiddenListPresentation()
		a.consumePendingListReset()
	}
	a.scrollListToTop()
	a.setPanelNoActivate(!focus)
	// 不抢焦点呼出时必须置顶，否则非置顶窗口执行 ShowInactive 会被压在当前前台窗口后面；
	// macOS 的 Panel 也不激活应用，同样需要保持在浮层级别之上。
	a.panel.SetAlwaysOnTop(a.shouldPanelAlwaysOnTop(focus))
	a.panelWin.lastShowAt = time.Now()
	hwnd := a.panel.NativeHandle()
	cloaked := !wasVisible && a.panelWin.hasShownOnce && hwnd != 0 && sys.SetWindowCloaked(hwnd, true)
	if cloaked {
		defer sys.SetWindowCloaked(hwnd, false)
	}
	if focus {
		a.panel.Show()
		a.panel.Focus()
	} else {
		a.panel.ShowInactive()
		a.syncOutsideClickWatch()
		a.syncKeyRouter()
	}
	if cloaked {
		sys.SyncWindowPaint(hwnd)
	}
	a.panelWin.hasShownOnce = true
	a.maybePromptAccessibilityOnShow()
	a.recordMemDebugEvent("show")
}

func (a *clipApp) hidePanel() {
	a.hidePanelWindow()
	a.finishHidePanel()
}

func (a *clipApp) hidePanelWindow() {
	a.flushLanSyncSettingsEdits()
	a.flushPendingSettingsPersist()
	a.closeFileMenus()
	a.exitMultiSelect()
	a.stopOutsideClickWatch()
	a.stopKeyRouting()
	a.edgeDock.pos = dockNone
	a.noActivate.routedSearch = false
	a.sensitive.clear()
	a.uiScale.dragging = false
	a.confirm.closeAll()
	a.closeTextEditor()
	if a.panel != nil {
		a.panel.Hide()
	}
	if supportsNoFocusMode() && a.settings.NoFocusMode {
		a.setPanelNoActivate(true)
	}
}

func (a *clipApp) finishHidePanel() {
	a.settleHiddenState()
	a.releaseHiddenMemory()
	a.scheduleHeapRelease()
	a.scheduleIdleUnload()
	a.recordMemDebugEvent("hide")
}

func (a *clipApp) togglePanel() {
	noFocus := supportsNoFocusMode() && a.settings.NoFocusMode
	a.togglePanelWithFocus(!noFocus)
}

func (a *clipApp) togglePanelWithFocus(focus bool) {
	if a.panel == nil {
		return
	}
	if a.panel.IsVisible() && a.edgeDock.pos == dockNone {
		a.hidePanel()
	} else {
		a.showPanelWithFocus(focus)
	}
}

func followMouseTarget(anchor string, cursor mygo.Point, w, h int, workArea mygo.Rectangle) (int, int) {
	const edgePad = 8
	clamp := func(v, lo, hi, fb int) int {
		if hi < lo {
			return fb
		}
		return max(lo, min(v, hi))
	}
	flip := func(pref, alt, lo, hi, fb int) int {
		if hi < lo {
			return fb
		}
		if pref > hi && alt >= lo {
			pref = alt
		}
		return max(lo, min(pref, hi))
	}
	minX, maxX := workArea.X+edgePad, workArea.X+workArea.Width-w-edgePad
	minY, maxY := workArea.Y+edgePad, workArea.Y+workArea.Height-h-edgePad

	switch anchor {
	case "side_center":
		return flip(cursor.X, cursor.X-w, minX, maxX, workArea.X), clamp(cursor.Y-h/2, minY, maxY, workArea.Y)
	case "vertical_center":
		return clamp(cursor.X-w/2, minX, maxX, workArea.X), flip(cursor.Y, cursor.Y-h, minY, maxY, workArea.Y)
	default:
		return clamp(cursor.X, minX, maxX, workArea.X), flip(cursor.Y, cursor.Y-h, minY, maxY, workArea.Y)
	}
}

type panelSizeState struct {
	adaptiveW int
	adaptiveH int
}

func (a *clipApp) targetPanelSize(workArea mygo.Rectangle) (int, int) {
	w := max(minPanelWidth, a.settings.WindowWidth)
	h := max(minPanelHeight, a.settings.WindowHeight)
	return adaptivePanelSize(w, h, workArea)
}

func (a *clipApp) recordAdaptivePanelSize(w, h int) {
	a.panelSize.adaptiveW = w
	a.panelSize.adaptiveH = h
}

func panelDisplay(w *mygo.Window) mygo.Display {
	if w != nil {
		b := w.Bounds()
		if b.Width > 0 && b.Height > 0 {
			center := mygo.Point{X: b.X + b.Width/2, Y: b.Y + b.Height/2}
			return mygo.Screen.DisplayNearestPoint(center)
		}
	}
	return mygo.Screen.DisplayNearestPoint(mygo.Screen.CursorScreenPoint())
}

func adaptivePanelSize(w, h int, workArea mygo.Rectangle) (int, int) {
	w = max(minPanelWidth, w)
	h = max(minPanelHeight, h)
	if workArea.Width <= 0 || workArea.Height <= 0 {
		return w, h
	}
	maxW := max(minPanelWidth, workArea.Width-16)
	maxH := max(minPanelHeight, workArea.Height-24)
	def := store.DefaultSettings()
	if (w == def.WindowWidth && h == def.WindowHeight) || (w == panelWidth && h == panelHeight) {
		capH := max(minPanelHeight, int(float64(workArea.Height)*0.46))
		maxH = min(maxH, capH)
	}
	return min(w, maxW), min(h, maxH)
}

func centeredPanelTarget(w, h int, workArea mygo.Rectangle) (int, int) {
	x := workArea.X + (workArea.Width-w)/2
	y := workArea.Y + (workArea.Height-h)/3
	if workArea.Width > w {
		x = max(workArea.X, min(x, workArea.X+workArea.Width-w))
	} else {
		x = workArea.X
	}
	if workArea.Height > h {
		y = max(workArea.Y, min(y, workArea.Y+workArea.Height-h))
	} else {
		y = workArea.Y
	}
	return x, y
}
