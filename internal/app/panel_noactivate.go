package app

import (
	"time"

	"mytiez/internal/sys"

	"github.com/egoist/mygo"
)

type noActivateState struct {
	active           bool
	routedSearch     bool
	routedCaret      bool
	stopOutsideWatch func()
	stopKeyRouter    func()
}

func (a *clipApp) applyNoFocusMode(on bool) {
	if on && !supportsNoFocusMode() {
		a.settings.NoFocusMode = false
		return
	}
	a.settings.NoFocusMode = on
	a.setPanelNoActivate(on)
	if a.panel != nil && mygo.App.IsReady() {
		a.panel.SetAlwaysOnTop(a.shouldPanelAlwaysOnTop(!a.noActivate.active))
	}
	a.syncOutsideClickWatch()
}

func (a *clipApp) setPanelNoActivate(on bool) {
	a.noActivate.active = on
	if !on {
		a.noActivate.routedSearch = false
	}
	if a.panel != nil && mygo.App.IsReady() {
		sys.SetWindowNoActivate(a.panel.NativeHandle(), on)
	}
	a.syncOutsideClickWatch()
	a.syncKeyRouter()
}

func (a *clipApp) syncOutsideClickWatch() {
	shouldWatch := a.panel != nil && mygo.App.IsReady() && a.panel.IsVisible() &&
		a.settings.NoFocusMode && a.noActivate.active && !a.panelWin.pinned && !a.panelWin.blocksBlur()
	if !shouldWatch {
		a.stopOutsideClickWatch()
		return
	}
	if a.noActivate.stopOutsideWatch != nil {
		return
	}
	hwnd := a.panel.NativeHandle()
	if hwnd == 0 {
		return
	}
	stop, ok := sys.StartOutsideClickWatch(hwnd, func() {
		if a.panel == nil {
			return
		}
		a.panel.Update(func() {
			if a.panel == nil || !a.panel.IsVisible() {
				return
			}
			if !a.settings.NoFocusMode || !a.noActivate.active || a.panelWin.pinned || a.panelWin.blocksBlur() {
				return
			}
			a.panelWin.lastOutsideHide = time.Now()
			a.hidePanel()
		})
	})
	if ok {
		a.noActivate.stopOutsideWatch = stop
	}
}

func (a *clipApp) stopOutsideClickWatch() {
	if a.noActivate.stopOutsideWatch != nil {
		stop := a.noActivate.stopOutsideWatch
		a.noActivate.stopOutsideWatch = nil
		stop()
	}
}

func (a *clipApp) activatePanelForInput() {
	if !a.noActivate.active {
		return
	}
	a.setPanelNoActivate(false)
	if a.panel != nil && mygo.App.IsReady() {
		a.panel.SetAlwaysOnTop(a.panelWin.pinned)
		a.panel.Show()
		a.panel.Focus()
	}
}
