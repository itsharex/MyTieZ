package app

import (
	"strings"
	"time"

	"mytiez/internal/store"
	"mytiez/locales"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
)

const (
	lanMenuMinWidth        float32 = 148
	lanMenuMaxWidth        float32 = 192
	lanSubMenuMinWidth     float32 = 136
	lanSubMenuMaxWidth     float32 = 168
	lanMenuInlinePeerLimit         = 3
)

func (a *clipApp) closeLanSyncMenu() {
	a.lanSync.menuOpen = false
	a.lanSync.menuWasOpen = false
	a.cancelLanPeerProbes()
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

func lanPeerDotColor(status lanPeerStatus, t *ui.Theme) ui.Color {
	switch status {
	case lanPeerOnline:
		if t.Success.A > 0 {
			return t.Success
		}
		return ui.RGB(34, 197, 94)
	case lanPeerOffline:
		return t.Danger
	default:
		return t.TextMuted.Alpha(0.48)
	}
}

func styleLanPeerMenuItem(it *ui.MenuItem, name string, status lanPeerStatus, t *ui.Theme) *ui.MenuItem {
	dotColor := lanPeerDotColor(status, t)
	return it.Content(func(mc ui.MenuItemContent) {
		ui.Row(mc.Context).FillWidth().AlignItems(ui.Center).Gap(7).MinWidth(0).Children(func() {
			ui.Box(mc.Context).Size(8, 8).Shrink(0).Draw(func(p *ui.Painter, r ui.Rect) {
				cx, cy := r.X+r.W/2, r.Y+r.H/2
				if mc.Highlighted {
					const ringD float32 = 8
					p.Fill(ui.Rect{X: cx - ringD/2, Y: cy - ringD/2, W: ringD, H: ringD}, mc.Text.Alpha(0.92), ringD/2)
				}
				const dotD float32 = 6
				p.Fill(ui.Rect{X: cx - dotD/2, Y: cy - dotD/2, W: dotD, H: dotD}, dotColor, dotD/2)
			})
			ui.Text(mc.Context, name).
				Grow(1).Shrink(1).MinWidth(0).
				FontSize(fileMenuTitleFontSize).
				TextColor(mc.Text).
				SingleLine()
		})
	})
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
		a.closeLanSyncMenu()
		return true
	}
	return false
}

func (a *clipApp) lanSyncPopoverPanelStyle(c *ui.Context, t *ui.Theme, maxW float32) func(panel ui.Element) {
	bg := a.floatingSurface(c, t)
	sa := shadowAlpha(t, 0.14, 0.36)
	panelIdx := 0
	return func(panel ui.Element) {
		minW, curMaxW := min(lanMenuMinWidth, maxW), maxW
		if panelIdx == 0 {
			panel.Bind(&a.lanSync.menuRoot)
		} else {
			curMaxW = min(lanSubMenuMaxWidth, maxW)
			if rb := a.lanSync.menuRoot.Bounds(c); rb.W > 0 {
				const edgeMargin float32 = 4
				leftRoom := rb.X - edgeMargin
				rightRoom := a.windowContentWidth(c) - edgeMargin - (rb.X + rb.W)
				if availW := max(leftRoom, rightRoom); availW > 0 {
					curMaxW = max(96, min(lanSubMenuMaxWidth, availW))
				}
			}
			minW = min(lanSubMenuMinWidth, curMaxW)
		}
		panelIdx++
		panel.MinWidth(minW).MaxWidth(curMaxW).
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
	maxW := min(lanMenuMaxWidth, a.windowContentWidth(c)-32)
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

	if a.lanSync.menuOpen && !a.lanSync.menuWasOpen {
		a.lanSync.menuWasOpen = true
		a.probeLanSyncPeers(false)
	} else if !a.lanSync.menuOpen && a.lanSync.menuWasOpen {
		a.lanSync.menuWasOpen = false
		a.cancelLanPeerProbes()
	}
}

func (a *clipApp) buildLanSyncHeaderMenu(c *ui.Context, msgs locales.Messages, t *ui.Theme, menu *ui.Menu, maxW float32) {
	menu.MaxWidth(maxW)
	subMaxW := min(lanSubMenuMaxWidth, maxW)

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
					probe := a.lanPeerProbeStatus(p.DeviceID)
					if styleLanPeerMenuItem(sm.Item(name).ID("lan-menu:send-peer:"+p.DeviceID), name, probe.status, t).Chosen() {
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
		if a.settings.LanSyncEnabled {
			menu.Separator()
		}
		if len(peers) <= lanMenuInlinePeerLimit {
			for _, peer := range peers {
				p := peer
				name := lanPeerDisplayName(p)
				probe := a.lanPeerProbeStatus(p.DeviceID)
				if styleLanPeerMenuItem(menu.Item(name).ID("lan-menu:peer:"+p.DeviceID), name, probe.status, t).Chosen() {
					a.testTrustedPeer(p)
				}
			}
		} else {
			peersTitle := msgs.LanMenuPeers(len(peers))
			sub := menu.Submenu(peersTitle, func(sm *ui.Menu) {
				sm.MaxWidth(subMaxW)
				for _, peer := range peers {
					p := peer
					name := lanPeerDisplayName(p)
					probe := a.lanPeerProbeStatus(p.DeviceID)
					if styleLanPeerMenuItem(sm.Item(name).ID("lan-menu:peer:"+p.DeviceID), name, probe.status, t).Chosen() {
						a.testTrustedPeer(p)
					}
				}
			}).ID("lan-menu:peers")
			styleCardMenuItem(sub, peersTitle, "")
		}
	}

	if a.settings.LanSyncEnabled || len(peers) > 0 {
		menu.Separator()
	}

	settingsTitle := msgs.LanMenuSettings()
	if styleCardMenuItem(menu.Item(settingsTitle).ID("lan-menu:settings"), settingsTitle, "").Chosen() {
		a.openLanSyncSettings()
	}
}
