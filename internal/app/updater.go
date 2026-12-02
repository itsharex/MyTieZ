package app

import (
	"context"
	"time"

	"mytiez/locales"

	"github.com/egoist/mygo"
)

const (
	updateCheckTimeout   = 10 * time.Second
	updateInstallTimeout = 5 * time.Minute
	autoUpdateInterval   = 24 * time.Hour
)

type updaterState struct {
	timer      *time.Timer
	checking   bool
	installing bool
	progress   int
	ready      bool
	available  *mygo.Update
}

func appVersion() string {
	if mygo.App.IsReady() {
		if v := mygo.App.Version(); v != "" {
			return v
		}
	}
	return "dev"
}

func (a *clipApp) checkForUpdates(manual bool) {
	if a.updater.checking || a.updater.installing {
		return
	}
	if !manual && a.settings.LastUpdateCheck > 0 && time.Since(time.Unix(a.settings.LastUpdateCheck, 0)) < autoUpdateInterval {
		return
	}
	if !mygo.App.IsReady() || !mygo.Updater.Enabled() {
		if manual {
			a.setStatus(locales.SettingsUpdateDisabled())
		}
		return
	}
	a.updater.checking = true
	panel := a.panel
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), updateCheckTimeout)
		defer cancel()
		up, err := mygo.Updater.Check(ctx)
		if panel == nil {
			return
		}
		panel.Update(func() {
			a.updater.checking = false
			if err != nil {
				if manual {
					a.setStatus(locales.SettingsUpdateErr(err.Error()))
				}
				return
			}
			a.settings.LastUpdateCheck = time.Now().Unix()
			a.persistSettings()
			if up == nil {
				a.updater.available = nil
				a.updater.ready = false
				if manual {
					a.setStatus(locales.SettingsUpToDate())
				}
				return
			}
			a.updater.available = up
			a.updater.ready = false
			if !manual {
				a.setStatus(locales.SettingsUpdateAvailable(up.Version))
			}
		})
	}()
}

func (a *clipApp) installAvailableUpdate() {
	if a.updater.installing || a.updater.available == nil || !mygo.App.IsReady() {
		return
	}
	up := a.updater.available
	a.updater.installing = true
	a.updater.progress = 0
	panel := a.panel

	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), updateInstallTimeout)
		defer cancel()
		lastPct := -1
		err := up.Install(ctx, func(downloaded, total int64) {
			if total <= 0 || panel == nil {
				return
			}
			pct := int(downloaded * 100 / total)
			if pct > 100 {
				pct = 100
			}
			if pct == lastPct || (pct < 100 && pct-lastPct < 2) {
				return
			}
			lastPct = pct
			panel.Update(func() {
				a.updater.progress = pct
			})
		})
		if panel == nil {
			return
		}
		panel.Update(func() {
			a.updater.installing = false
			if err != nil {
				a.setStatus(locales.SettingsUpdateErr(err.Error()))
				return
			}
			a.updater.ready = true
		})
	}()
}
