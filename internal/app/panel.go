package app

import (
	"time"

	"mytiez/internal/sys"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
)

func (a *clipApp) resetHiddenListPresentation() {
	a.stopSearchTimer()
	a.selected = -1
	a.filterIdx = 0
	a.resetScrollToTop()
	a.topReachedAt = time.Time{}
	a.listScroll = ui.ScrollState{}
	a.listResetPending = true
	a.snapNextFrame = true
}

func (a *clipApp) settleHiddenState() {
	a.resetHiddenListPresentation()
	a.reloadIfStale()
}

func (a *clipApp) consumePendingListReset() {
	if !a.listResetPending {
		return
	}
	a.list = ui.ListState{}
	a.listResetPending = false
}

func (a *clipApp) showPanel() {
	a.showPanelWithFocus(!a.settings.NoFocusMode)
}

func (a *clipApp) showPanelWithFocus(focus bool) {
	if a.panel == nil {
		return
	}
	a.stopHeapReleaseTimer()
	a.stopIdleUnloadTimer()
	sys.TrackForegroundWindow()
	wasVisible := a.panel.IsVisible()
	wasDocked := a.edgeDock != dockNone
	if wasDocked {
		a.undockWindow(false)
	}
	if !wasVisible {
		// 非固定窗口每次重新呼出从「全部」Tab 开始，避免遗忘停留在旧子分类中
		a.filterIdx = 0
		cursor := mygo.Screen.CursorScreenPoint()
		d := mygo.Screen.DisplayNearestPoint(cursor)
		w, h := a.panel.Size()
		if w <= 0 {
			w = max(minPanelWidth, a.settings.WindowWidth)
		}
		if h <= 0 {
			h = max(minPanelHeight, a.settings.WindowHeight)
		}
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
	a.confirmClearOpen = false
	a.confirmClearAllOpen = false
	a.confirmResetOpen = false
	a.closeTextEditor()
	a.resetScrollToTop()
	a.reloadIfStale()
	if !wasVisible || wasDocked {
		a.resetHiddenListPresentation()
		a.consumePendingListReset()
	}
	a.scrollListToTop()
	a.setPanelNoActivate(!focus)
	// 不抢焦点呼出时必须置顶，否则非置顶窗口执行 ShowInactive 会被压在当前前台窗口后面
	a.panel.SetAlwaysOnTop(a.winPinned || !focus)
	a.lastShowAt = time.Now()
	hwnd := a.panel.NativeHandle()
	cloaked := !wasVisible && a.hasShownOnce && hwnd != 0 && sys.SetWindowCloaked(hwnd, true)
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
	a.hasShownOnce = true
}

func (a *clipApp) hidePanel() {
	a.flushPendingSettingsPersist()
	a.closeFileMenus()
	a.exitMultiSelect()
	a.stopOutsideClickWatch()
	a.stopKeyRouting()
	a.edgeDock = dockNone
	a.routedSearchActive = false
	a.revealedSensitive = nil
	a.confirmClearOpen = false
	a.confirmClearAllOpen = false
	a.confirmResetOpen = false
	a.closeTextEditor()
	if a.panel != nil {
		a.panel.Hide()
	}
	if a.settings.NoFocusMode {
		a.setPanelNoActivate(true)
	}
	a.settleHiddenState()
	a.releaseHiddenMemory()
	a.scheduleHeapRelease()
	a.scheduleIdleUnload()
}

func (a *clipApp) togglePanel() {
	a.togglePanelWithFocus(!a.settings.NoFocusMode)
}

func (a *clipApp) togglePanelWithFocus(focus bool) {
	if a.panel == nil {
		return
	}
	if a.panel.IsVisible() && a.edgeDock == dockNone {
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
