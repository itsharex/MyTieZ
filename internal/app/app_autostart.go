package app

import (
	"log"

	"mytiez/internal/sys"
	"mytiez/locales"

	"github.com/egoist/mygo"
)

type adminOpsState struct {
	autoStartBusy bool
	restarting    bool
}

var (
	openAtLoginFn                = func() bool { return mygo.App.OpenAtLogin() }
	setOpenAtLoginFn             = func(on bool) error { return mygo.App.SetOpenAtLogin(on) }
	elevatedAutoStartSupportedFn = sys.ElevatedAutoStartSupported
	isElevatedAutoStartEnabledFn = sys.IsElevatedAutoStartEnabled
	setElevatedAutoStartFn       = sys.SetElevatedAutoStart
)

func (a *clipApp) syncAutoStartOnReady() {
	a.settings.AutoStart = openAtLoginFn()
	if !elevatedAutoStartSupportedFn() {
		a.settings.ElevatedAutoStart = false
		return
	}
	panel := a.panel
	go func() {
		enabled := isElevatedAutoStartEnabledFn()
		if panel == nil {
			return
		}
		panel.Update(func() {
			if a.adminOps.autoStartBusy {
				return
			}
			a.settings.ElevatedAutoStart = enabled
		})
	}()
}

func (a *clipApp) setAutoStartMode(mode string) {
	if a.adminOps.autoStartBusy {
		return
	}
	switch mode {
	case "off":
		if a.settings.ElevatedAutoStart {
			a.settings.ElevatedAutoStart = false
			a.setElevatedAutoStart(false)
			return
		}
		if a.settings.AutoStart {
			a.settings.AutoStart = false
			a.setStandardAutoStart(false)
		}
	case "standard":
		if !a.settings.ElevatedAutoStart && a.settings.AutoStart {
			return
		}
		a.settings.AutoStart = true
		a.setStandardAutoStart(true)
	case "admin":
		if !elevatedAutoStartSupportedFn() {
			return
		}
		if a.settings.ElevatedAutoStart {
			return
		}
		a.settings.ElevatedAutoStart = true
		a.setElevatedAutoStart(true)
	}
}

func (a *clipApp) setStandardAutoStart(on bool) {
	if a.adminOps.autoStartBusy {
		a.settings.AutoStart = !on
		return
	}
	if !on || !a.settings.ElevatedAutoStart || !elevatedAutoStartSupportedFn() {
		if err := setOpenAtLoginFn(on); err != nil {
			log.Printf("set open at login: %v", err)
			a.settings.AutoStart = !on
			a.setStatus(locales.SettingsAutostartErr(err.Error()))
		}
		a.persistSettings()
		return
	}

	// Switching from elevated autostart to standard autostart: remove the elevated task first
	// so both startup paths are never active at the same time.
	panel := a.panel
	a.adminOps.autoStartBusy = true
	a.panelWin.pickingApp = true

	apply := func(removeErr error) {
		a.adminOps.autoStartBusy = false
		a.panelWin.pickingApp = false
		if removeErr != nil {
			log.Printf("disable elevated auto start: %v", removeErr)
			a.settings.AutoStart = false
			a.settings.ElevatedAutoStart = true
			a.setStatus(locales.SettingsElevatedAutostartErr(removeErr.Error()))
			a.persistSettings()
			return
		}
		a.settings.ElevatedAutoStart = false
		if err := setOpenAtLoginFn(true); err != nil {
			log.Printf("set open at login: %v", err)
			a.settings.AutoStart = false
			a.setStatus(locales.SettingsAutostartErr(err.Error()))
		} else {
			a.settings.AutoStart = true
		}
		a.persistSettings()
	}

	if panel == nil {
		apply(setElevatedAutoStartFn(false))
		return
	}
	go func() {
		err := setElevatedAutoStartFn(false)
		panel.Update(func() { apply(err) })
	}()
}

func (a *clipApp) setElevatedAutoStart(on bool) {
	if !elevatedAutoStartSupportedFn() {
		a.settings.ElevatedAutoStart = false
		return
	}
	if a.adminOps.autoStartBusy {
		a.settings.ElevatedAutoStart = !on
		return
	}

	panel := a.panel
	a.adminOps.autoStartBusy = true
	a.panelWin.pickingApp = true

	apply := func(err error) {
		a.adminOps.autoStartBusy = false
		a.panelWin.pickingApp = false
		if err != nil {
			log.Printf("set elevated auto start: %v", err)
			a.settings.ElevatedAutoStart = !on
			a.setStatus(locales.SettingsElevatedAutostartErr(err.Error()))
			a.persistSettings()
			return
		}
		a.settings.ElevatedAutoStart = on
		if on {
			if a.settings.AutoStart || (appIsReadyFn() && openAtLoginFn()) {
				if stdErr := setOpenAtLoginFn(false); stdErr != nil {
					log.Printf("disable standard open at login: %v", stdErr)
				} else {
					a.settings.AutoStart = false
				}
			} else {
				a.settings.AutoStart = false
			}
		} else if a.settings.AutoStart {
			if stdErr := setOpenAtLoginFn(false); stdErr != nil {
				log.Printf("disable standard open at login: %v", stdErr)
				a.setStatus(locales.SettingsAutostartErr(stdErr.Error()))
			} else {
				a.settings.AutoStart = false
			}
		}
		a.persistSettings()
	}

	if panel == nil {
		apply(setElevatedAutoStartFn(on))
		return
	}
	go func() {
		err := setElevatedAutoStartFn(on)
		panel.Update(func() { apply(err) })
	}()
}
