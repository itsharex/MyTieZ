package app

import (
	"strings"
	"time"

	"mytiez/internal/store"
	"mytiez/locales"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
)

func (a *clipApp) closeLanSyncMenu() {
	a.lanSync.menuOpen = false
}

func lanPeerDisplayName(p store.LanTrustedPeer) string {
	if name := strings.TrimSpace(p.DeviceName); name != "" {
		return name
	}
	return p.DeviceID
}

func lanPeerTooltip(p store.LanTrustedPeer, msgs locales.Messages) string {
	meta := p.Addr
	if p.LastSeen > 0 {
		ts := time.UnixMilli(p.LastSeen)
		seen := ts.Local().Format("01-02 15:04")
		if time.Since(ts) < time.Minute {
			seen = msgs.SettingsLanSyncJustNow()
		}
		meta += " · " + msgs.SettingsLanSyncLastSeen(seen)
	}
	return meta
}

func (a *clipApp) openLanSyncSettings() {
	a.closeFileMenus()
	a.closeTextEditor()
	a.settingsPage.open = true
	a.expanded.lanSync = true
	a.stopKeyRouting()
}

func (a *clipApp) startLanSyncPairingWithToast() {
	a.startLanSyncPairing()
	if a.lanSync.mgr != nil {
		if code, _, ok := a.lanSync.mgr.PairingStatus(); ok {
			a.setStatus(locales.SettingsLanSyncCodeHint(code))
		}
	}
}

func (a *clipApp) copyLanSyncPairCode(code string) {
	if code == "" {
		return
	}
	a.clipWatch.markSelfCopyHash(store.TextContentHash(code, ""))
	if mygo.App.IsReady() {
		mygo.Clipboard.WriteText(code)
		a.clipWatch.captureIgnoreSeq()
	}
	a.setStatus(locales.LanMenuPairCodeCopied(code))
}

func (a *clipApp) handleLanSyncMenuScrollDismiss(ev ui.InputEvent) bool {
	if ev.Kind == ui.InputScroll && (ev.DX != 0 || ev.DY != 0) && a.lanSync.menuOpen {
		a.lanSync.menuOpen = false
		return true
	}
	return false
}

func (a *clipApp) lanSyncPopoverPanelStyle(c *ui.Context, t *ui.Theme, maxW float32) func(panel ui.Element) {
	bg := a.floatingSurface(c, t)
	sa := shadowAlpha(t, 0.14, 0.36)
	return func(panel ui.Element) {
		panel.MinWidth(108).MaxWidth(maxW).
			Padding(4).Radius(a.themeMetrics().RadiusGroup).
			Background(bg).Border(1, t.Border).
			NoShadow().Shadow(0, 6, 18, 0, ui.RGBA(0, 0, 0, sa)).
			HandleInput(a.handleLanSyncMenuScrollDismiss)
	}
}

func (a *clipApp) renderHeaderLanSyncMenuBtn(c *ui.Context, msgs locales.Messages) {
	t := c.Theme()
	m := a.themeMetrics()

	pending := a.lanSync.pendingSnap
	enabled := a.settings.LanSyncEnabled
	open := a.lanSync.menuOpen

	tip := msgs.HeaderLanSync()
	if pending != nil {
		tip = msgs.HeaderLanSyncTooltipPending(pending.OriginName)
	} else if enabled {
		tip = msgs.HeaderLanSyncTooltipOn()
	}

	btn := ui.ButtonBase(c.Key("header-lan-sync-btn")).
		Size(m.HeaderBtnSize, m.HeaderBtnSize).Center().Radius(m.HeaderBtnRadius).
		Label(msgs.HeaderLanSync())
	a.attachTooltip(c, btn, tip)

	fg := a.styleHeaderChromeBtn(c, btn, open, false)
	if !open && enabled {
		fg = t.Accent
	}
	maxW := min(float32(180), a.windowContentWidth(c)-32)
	btn.Children(func() {
		ui.Icon(c, iconLanSync).FontSize(16).TextColor(fg)
		if !open && pending != nil {
			dotSize := float32(6)
			ringSize := dotSize + 3
			offset := max(float32(-1.5), m.HeaderBtnRadius*0.2929-ringSize/2)
			ui.Box(c).Absolute().Top(offset).Right(offset).
				Size(ringSize, ringSize).Radius(ringSize / 2).Center().
				Background(t.Background).PassThrough().
				Children(func() {
					ui.Box(c).Size(dotSize, dotSize).Radius(dotSize / 2).Background(t.Danger).PassThrough()
				})
		}
	}).
		PopoverMenuButton(func(menu *ui.Menu) {
			a.buildLanSyncHeaderMenu(c, msgs, t, menu, maxW)
		}, ui.PopoverMenuButtonOptions{
			At:    ui.AnchorBottomStart,
			Self:  ui.AnchorTopStart,
			Open:  &a.lanSync.menuOpen,
			Panel: a.lanSyncPopoverPanelStyle(c, t, maxW),
			Item:  a.cardPopoverItemStyle,
		})
}

func (a *clipApp) buildLanSyncHeaderMenu(c *ui.Context, msgs locales.Messages, t *ui.Theme, menu *ui.Menu, maxW float32) {
	menu.MaxWidth(maxW)
	subMaxW := min(float32(156), maxW)

	toggleTitle := msgs.LanMenuToggle()
	if styleSortMenuItem(menu.Item(toggleTitle).ID("lan-menu:toggle"), toggleTitle, a.settings.LanSyncEnabled, t).Chosen() {
		a.settings.LanSyncEnabled = !a.settings.LanSyncEnabled
		a.persistSettings()
		a.syncLanSyncConfig()
	}

	menu.Separator()

	if snap := a.lanSync.pendingSnap; snap != nil {
		pendingTitle := msgs.LanSnapPendingMenu(snap.ItemCount)
		sub := menu.Submenu(pendingTitle, func(sm *ui.Menu) {
			sm.MaxWidth(subMaxW)

			sm.Item(snap.OriginName).ID("lan-menu:pending-origin").Disabled(true).Content(func(mc ui.MenuItemContent) {
				ui.Text(mc.Context, snap.OriginName).
					FontSize(11).FontWeight(600).TextColor(t.TextMuted).SingleLine()
			})

			mergeTitle := msgs.LanSnapMerge()
			if styleCardMenuItem(sm.Item(mergeTitle).ID("lan-menu:snap-merge").Disabled(a.lanSync.applyingSnap), mergeTitle, "").Chosen() {
				a.applyPendingLanSnapshot(false)
			}

			overTitle := msgs.LanSnapOverwrite()
			if styleCardMenuItem(sm.Item(overTitle).ID("lan-menu:snap-overwrite").Danger().Disabled(a.lanSync.applyingSnap), overTitle, "").Chosen() {
				a.confirm.lanOverwrite = true
				a.stopKeyRouting()
			}

			ignTitle := msgs.LanSnapIgnore()
			if sm.Item(ignTitle).ID("lan-menu:snap-ignore").Content(func(mc ui.MenuItemContent) {
				fg := t.TextMuted
				if mc.Highlighted {
					fg = mc.Text
				}
				ui.Text(mc.Context, ignTitle).FontSize(fileMenuTitleFontSize).TextColor(fg).SingleLine()
			}).Chosen() {
				a.dismissPendingLanSnapshot()
			}
		}).ID("lan-menu:pending-sub")
		sub.Content(func(mc ui.MenuItemContent) {
			fg := t.Accent
			if mc.Highlighted {
				fg = mc.Text
			}
			ui.Text(mc.Context, pendingTitle).
				FontSize(fileMenuTitleFontSize).FontWeight(600).TextColor(fg).SingleLine()
		})
		menu.Separator()
	}

	peers := a.settings.LanSyncTrustedPeers
	if a.settings.LanSyncEnabled {
		switch {
		case a.lanSync.sendingSnap:
			lbl := msgs.LanMenuSendingHistory()
			styleCardMenuItem(menu.Item(lbl).ID("lan-menu:send-busy").Disabled(true), lbl, "")
		case len(peers) == 0:
			lbl := msgs.LanMenuSendHistory()
			styleCardMenuItem(menu.Item(lbl).ID("lan-menu:send-disabled").Disabled(true), lbl, "")
		case len(peers) == 1:
			p := peers[0]
			lbl := msgs.LanMenuSendHistory()
			if styleCardMenuItem(menu.Item(lbl).ID("lan-menu:send-one"), lbl, "").Chosen() {
				a.sendAllHistoryToPeers([]store.LanTrustedPeer{p})
			}
		default:
			lbl := msgs.LanMenuSendHistory()
			sub := menu.Submenu(lbl, func(sm *ui.Menu) {
				sm.MaxWidth(subMaxW)
				for _, peer := range peers {
					p := peer
					name := lanPeerDisplayName(p)
					if styleCardMenuItem(sm.Item(name).ID("lan-menu:send-peer:"+p.DeviceID), name, "").Chosen() {
						a.sendAllHistoryToPeers([]store.LanTrustedPeer{p})
					}
				}
				sm.Separator()
				allLbl := msgs.LanMenuSendToAll()
				if styleCardMenuItem(sm.Item(allLbl).ID("lan-menu:send-all"), allLbl, "").Chosen() {
					a.sendAllHistoryToPeers(peers)
				}
			}).ID("lan-menu:send-sub")
			styleCardMenuItem(sub, lbl, "")
		}

		scanTitle := msgs.LanMenuScanCatchUp()
		if styleCardMenuItem(menu.Item(scanTitle).ID("lan-menu:scan"), scanTitle, "").Chosen() {
			a.refreshLanSyncDiscovery()
		}

		var pairCode string
		var pairActive bool
		if a.lanSync.mgr != nil {
			pairCode, _, pairActive = a.lanSync.mgr.PairingStatus()
		}
		if pairActive {
			codeTitle := msgs.LanMenuPairCodeActive(pairCode)
			if styleCardMenuItem(menu.Item(codeTitle).ID("lan-menu:pair-code"), codeTitle, "").Chosen() {
				a.copyLanSyncPairCode(pairCode)
			}
			stopTitle := msgs.SettingsLanSyncStopCodeBtn()
			if styleCardMenuItem(menu.Item(stopTitle).ID("lan-menu:pair-stop"), stopTitle, "").Chosen() {
				a.lanSync.mgr.StopPairing()
			}
		} else {
			genTitle := msgs.SettingsLanSyncGenCodeBtn()
			if styleCardMenuItem(menu.Item(genTitle).ID("lan-menu:pair-gen"), genTitle, "").Chosen() {
				a.startLanSyncPairingWithToast()
			}
		}
	}

	if len(peers) > 0 {
		peersTitle := msgs.LanMenuPeers(len(peers))
		sub := menu.Submenu(peersTitle, func(sm *ui.Menu) {
			sm.MaxWidth(subMaxW)
			for _, peer := range peers {
				p := peer
				name := lanPeerDisplayName(p)
				if styleCardMenuItem(sm.Item(name).ID("lan-menu:peer:"+p.DeviceID), name, "").Chosen() {
					a.testTrustedPeer(p)
				}
			}
		}).ID("lan-menu:peers")
		styleCardMenuItem(sub, peersTitle, "")
	}

	if a.settings.LanSyncEnabled || len(peers) > 0 {
		menu.Separator()
	}

	settingsTitle := msgs.LanMenuSettings()
	if styleCardMenuItem(menu.Item(settingsTitle).ID("lan-menu:settings"), settingsTitle, "").Chosen() {
		a.openLanSyncSettings()
	}
}
