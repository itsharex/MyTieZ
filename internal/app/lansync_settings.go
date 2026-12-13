package app

import (
	"errors"
	"slices"
	"strconv"
	"strings"
	"time"

	"mytiez/internal/lansync"
	"mytiez/internal/store"
	"mytiez/locales"

	"github.com/egoist/mygo/ui"
)

func (a *clipApp) applyLanSyncPortFromInput(raw string) {
	port, err := strconv.Atoi(strings.TrimSpace(raw))
	if err != nil || port <= 0 || port > 65535 {
		port = lansync.DefaultPort
	}
	a.lanSync.portBuf = strconv.Itoa(port)
	if a.settings.LanSyncPort != port {
		a.settings.LanSyncPort = port
		a.persistSettings()
		a.syncLanSyncConfig()
	}
}

func (a *clipApp) startLanSyncPairing() {
	if !a.settings.LanSyncEnabled {
		a.settings.LanSyncEnabled = true
		a.persistSettings()
		a.syncLanSyncConfig()
	}
	if a.lanSync.mgr != nil && a.lanSync.mgr.Running() {
		if _, _, err := a.lanSync.mgr.StartPairing(lansync.DefaultPairingTTL); err != nil {
			a.setStatus(locales.SettingsLanSyncPairErr(err.Error()))
		}
	}
}

func (a *clipApp) pairWithLanPeer(addr, code string) {
	addr, code = strings.TrimSpace(addr), strings.TrimSpace(code)
	if a.lanSync.pairingBusy {
		return
	}
	if addr == "" {
		a.setStatus(locales.SettingsLanSyncTestEmpty())
		return
	}
	if len(code) != 6 {
		a.setStatus(locales.SettingsLanSyncPairInvalidCode())
		return
	}
	a.lanSync.pairingBusy = true
	mgr := a.ensureLanSyncMgr()
	go func() {
		peer, err := mgr.PairWithPeer(addr, code)
		a.runOnUI(func() {
			a.lanSync.pairingBusy = false
			if err != nil {
				switch {
				case errors.Is(err, lansync.ErrPairingClosed):
					a.setStatus(locales.SettingsLanSyncPairClosed())
				case errors.Is(err, lansync.ErrInvalidCode):
					a.setStatus(locales.SettingsLanSyncPairInvalidCode())
				default:
					a.setStatus(locales.SettingsLanSyncPairErr(err.Error()))
				}
				return
			}
			a.lanSync.pairCodeBuf = ""
			a.upsertTrustedPeer(peer)
			a.setStatus(locales.SettingsLanSyncPairOK(peer.DeviceName))
		})
	}()
}

func (a *clipApp) testTrustedPeer(p store.LanTrustedPeer) {
	if a.lanSync.testingPeerID != "" {
		return
	}
	a.lanSync.testingPeerID = p.DeviceID
	mgr := a.ensureLanSyncMgr()
	go func() {
		start := time.Now()
		res, err := mgr.PingPeer(lansync.TrustedPeer(p))
		elapsed := max(int64(1), time.Since(start).Milliseconds())
		now := time.Now()
		if err != nil {
			a.lanSync.probes.setResult(p.DeviceID, lanPeerOffline, 0, now)
		} else {
			a.lanSync.probes.setResult(p.DeviceID, lanPeerOnline, elapsed, now)
		}
		a.runOnUI(func() {
			a.lanSync.testingPeerID = ""
			if err != nil {
				a.setStatus(locales.SettingsLanSyncTestErr(p.Addr, err.Error()))
				return
			}
			a.syncPeerFromManager(lansync.TrustedPeer{DeviceID: p.DeviceID, DeviceName: res.DeviceName, LastSeen: now.UnixMilli()})
			a.setStatus(locales.SettingsLanSyncTestOK(p.Addr, res.DeviceName))
		})
	}()
}

func (a *clipApp) renderLanSyncSettings(c *ui.Context, msgs locales.Messages) {
	t, m, mo := c.Theme(), a.themeMetrics(), a.themeMotion()
	if a.settings.LanSyncEnabled && a.lanSync.mgr != nil && a.lanSync.mgr.Running() && time.Since(a.lanSync.lastAutoScan) > 15*time.Second {
		a.lanSync.lastAutoScan = time.Now()
		a.refreshLanSyncDiscovery()
	}
	a.renderSwitchRow(c, msgs.SettingsLanSync(), msgs.SettingsLanSyncDesc(), &a.settings.LanSyncEnabled, func(bool) { a.persistSettings(); a.syncLanSyncConfig() })
	a.renderSwitchRow(c, msgs.SettingsLanSyncWriteClip(), msgs.SettingsLanSyncWriteClipDesc(), &a.settings.LanSyncWriteClip, func(bool) { a.persistSettings() })
	a.renderSwitchRow(c, msgs.SettingsLanSyncImages(), msgs.SettingsLanSyncImagesDesc(), &a.settings.LanSyncImages, func(bool) { a.persistSettings() })
	if !a.lanSync.portLoaded {
		a.lanSync.portBuf, a.lanSync.portLoaded = strconv.Itoa(a.settings.LanSyncPort), true
	}

	inputRadius := min(m.RadiusGroup, float32(10))
	cardRadius := min(m.RadiusControl, float32(12))

	divider := func() {
		ui.Box(c).FillWidth().Height(1).Background(t.Border.Alpha(0.28))
	}
	actionBtn := func(label string, h, px float32, primary, danger bool, onClick func()) {
		fs := float32(12)
		if h <= 26 {
			fs = 11.5
		}
		b := ui.ButtonBase(c).Height(h).Padding(0, px).Center().Shrink(0).Radius(m.ControlRadius(h)).Label(label)
		hovered := b.Hovered()
		bg, border, fg := t.Surface, t.Border.Alpha(0.7), t.Text
		switch {
		case primary:
			bg, border, fg = t.Accent, t.Accent, t.AccentText
			if hovered {
				bg, border = t.AccentHover, t.AccentHover
			}
		case danger:
			fg = t.Danger
			if hovered {
				bg = t.Surface.Mix(t.Danger, 0.12)
				border = t.Danger.Alpha(0.55)
			}
		default:
			if hovered {
				bg = t.SurfaceHover
				border = t.Border
			}
		}
		b.Background(bg).Border(1, border).Transition(mo.Color).OnClick(onClick).
			Children(func() { ui.Text(c, label).FontSize(fs).FontWeight(500).TextColor(fg).SingleLine() })
	}
	input := func(key string, val *string, placeholder, label string, h, w float32, bg ui.Color, onSubmit func()) {
		box := ui.TextInputBase(c.Key(key), val).Height(h).Padding(0, 11).Radius(inputRadius).
			FontSize(12.5).FontFeatures("tnum").TextColor(t.Text).
			Background(bg).Border(1, t.Border.Alpha(0.8)).Label(label).
			ObserveInput(func(ev ui.InputEvent) {
				if ev.Kind == ui.InputPointerDown {
					a.activatePanelForInput()
				}
			})
		if w > 0 {
			box.Width(w)
		} else {
			box.Grow(1)
		}
		if placeholder != "" {
			box.Placeholder(placeholder)
		}
		if onSubmit != nil && box.Submitted() {
			onSubmit()
		}
	}
	emptyHint := func(text string) {
		ui.Box(c).FillWidth().Padding(10, 12).Radius(cardRadius).
			Background(t.Background.Alpha(0.55)).Border(1, t.Border.Alpha(0.4)).Children(func() {
			ui.Text(c, text).FontSize(12).TextColor(t.TextMuted).Wrap()
		})
	}
	peerCard := func(key, title, sub string, actions func()) {
		ui.Column(c).Key(key).FillWidth().Padding(9, 11).Gap(5).Radius(cardRadius).
			Background(t.Background.Alpha(0.65)).Border(1, t.Border.Alpha(0.5)).Children(func() {
			ui.Row(c).FillWidth().AlignItems(ui.Center).Gap(8).Children(func() {
				ui.Text(c, title).Grow(1).Shrink(1).FontSize(13).FontWeight(600).TextColor(t.Text).SingleLine()
				ui.Row(c).AlignItems(ui.Center).Gap(6).Shrink(0).Children(actions)
			})
			ui.Text(c, sub).FillWidth().FontSize(11.5).TextColor(t.TextMuted).SingleLine()
		})
	}
	secHead := func(title, actLabel string, onAct func()) {
		ui.Row(c).FillWidth().AlignItems(ui.Center).Gap(8).Children(func() {
			ui.Text(c, title).FontSize(13).FontWeight(600).TextColor(t.Text).Grow(1)
			if actLabel != "" {
				actionBtn(actLabel, 28, 12, false, false, onAct)
			}
		})
	}

	ui.Column(c).FillWidth().Padding(6, 16, 10, 16).Gap(12).Children(func() {
		divider()

		// 本机网络信息与端口设置
		ui.Column(c).Key("lan-sync-net-section").FillWidth().Gap(8).Children(func() {
			if a.lanSync.localIPsAt.IsZero() || time.Since(a.lanSync.localIPsAt) > 15*time.Second {
				a.lanSync.localIPs, a.lanSync.localIPsAt = lansync.LocalIPv4Addrs(), time.Now()
			}
			if ips := a.lanSync.localIPs; len(ips) > 0 {
				port := a.settings.LanSyncPort
				if port <= 0 {
					port = lansync.DefaultPort
				}
				ui.Row(c).Key("lan-sync-local-ips").FillWidth().AlignItems(ui.Center).Justify(ui.SpaceBetween).Gap(8).Wrap().Children(func() {
					ui.Text(c, msgs.SettingsLanSyncLocalIPs()).FontSize(13).FontWeight(500).TextColor(t.Text)
					ui.Row(c).AlignItems(ui.Center).Gap(6).Wrap().Children(func() {
						for _, ip := range ips {
							addr := ip + ":" + strconv.Itoa(port)
							ui.Box(c).Padding(3, 9).Radius(min(m.RadiusMicro+2, 8)).
								Background(t.Background.Alpha(0.75)).Border(1, t.Border.Alpha(0.5)).
								Children(func() {
									ui.Text(c, addr).FontSize(12).FontWeight(500).FontFeatures("tnum").TextColor(t.TextMuted).SingleLine()
								})
						}
					})
				})
			}

			ui.Row(c).Key("lan-sync-port-row").FillWidth().AlignItems(ui.Center).Gap(8).Children(func() {
				ui.Text(c, msgs.SettingsLanSyncListen()).FontSize(13).FontWeight(500).TextColor(t.Text).Grow(1)
				input("lan-sync-port-input", &a.lanSync.portBuf, "", msgs.SettingsLanSyncListen(), 28, 82, t.Background, func() { a.applyLanSyncPortFromInput(a.lanSync.portBuf) })
				actionBtn(msgs.SettingsLanSyncPortApply(), 28, 12, false, false, func() { a.applyLanSyncPortFromInput(a.lanSync.portBuf) })
			})
		})

		divider()

		// 设备配对
		ui.Column(c).Key("lan-sync-pair-section").FillWidth().Gap(8).Children(func() {
			var pairCode string
			var pairActive bool
			if a.lanSync.mgr != nil {
				pairCode, _, pairActive = a.lanSync.mgr.PairingStatus()
			}
			label := msgs.SettingsLanSyncGenCodeBtn()
			if pairActive {
				label = msgs.SettingsLanSyncStopCodeBtn()
			}
			secHead(msgs.SettingsLanSyncPairSection(), label, func() {
				if pairActive && a.lanSync.mgr != nil {
					a.lanSync.mgr.StopPairing()
				} else {
					a.startLanSyncPairing()
				}
			})
			if pairActive {
				ui.Box(c).Key("lan-sync-pair-hint").FillWidth().Padding(9, 12).Radius(cardRadius).
					Background(t.Accent.Alpha(0.10)).Border(1, t.Accent.Alpha(0.35)).Children(func() {
					ui.Text(c, msgs.SettingsLanSyncCodeHint(pairCode)).FontSize(12.5).FontWeight(600).TextColor(t.Accent).Wrap()
				})
			}
			ui.Column(c).Key("lan-sync-pair-form").FillWidth().Padding(10).Gap(8).Radius(cardRadius).
				Background(t.Background.Alpha(0.55)).Border(1, t.Border.Alpha(0.42)).Children(func() {
				ui.Row(c).Key("lan-sync-pair-addr-row").FillWidth().Children(func() {
					input("lan-sync-pair-addr", &a.lanSync.pairAddrBuf, msgs.SettingsLanSyncPairAddrPlaceholder(), msgs.SettingsLanSyncPairAddrPlaceholder(), 30, 0, t.Surface, nil)
				})
				ui.Row(c).Key("lan-sync-pair-code-row").FillWidth().AlignItems(ui.Center).Gap(8).Children(func() {
					input("lan-sync-pair-code", &a.lanSync.pairCodeBuf, msgs.SettingsLanSyncPairCodePlaceholder(), msgs.SettingsLanSyncPairCodePlaceholder(), 30, 0, t.Surface, func() {
						a.pairWithLanPeer(a.lanSync.pairAddrBuf, a.lanSync.pairCodeBuf)
					})
					actionBtn(msgs.SettingsLanSyncPairBtn(), 30, 18, true, false, func() {
						a.pairWithLanPeer(a.lanSync.pairAddrBuf, a.lanSync.pairCodeBuf)
					})
				})
			})
		})

		divider()

		// 已发现设备
		ui.Column(c).FillWidth().Gap(8).Children(func() {
			secHead(msgs.SettingsLanSyncDiscoveredTitle(), msgs.SettingsLanSyncScanBtn(), func() {
				a.lanSync.lastAutoScan, a.lanSync.localIPsAt = time.Now(), time.Time{}
				a.refreshLanSyncDiscovery()
			})
			var discovered []lansync.DiscoveredPeer
			if a.lanSync.mgr != nil {
				for _, dp := range a.lanSync.mgr.DiscoveredPeers() {
					if !slices.ContainsFunc(a.settings.LanSyncTrustedPeers, func(tp store.LanTrustedPeer) bool { return tp.DeviceID == dp.DeviceID }) {
						discovered = append(discovered, dp)
					}
				}
			}
			if len(discovered) == 0 {
				emptyHint(msgs.SettingsLanSyncDiscoveredEmpty())
			}
			for _, dp := range discovered {
				d, name := dp, dp.DeviceName
				if name == "" {
					name = d.DeviceID
				}
				if d.Pairing {
					name += " · " + msgs.SettingsLanSyncPairingBadge()
				}
				peerCard("discovered-"+d.DeviceID, name, d.Addr, func() {
					actionBtn(msgs.SettingsLanSyncFillPairBtn(), 26, 10, false, false, func() { a.lanSync.pairAddrBuf = d.Addr })
				})
			}
		})

		divider()

		// 已配对设备
		ui.Column(c).FillWidth().Gap(8).Children(func() {
			secHead(msgs.SettingsLanSyncTrustedTitle(), "", nil)
			if len(a.settings.LanSyncTrustedPeers) == 0 {
				emptyHint(msgs.SettingsLanSyncTrustedEmpty())
			}
			for _, peer := range a.settings.LanSyncTrustedPeers {
				p := peer
				peerCard("trusted-"+p.DeviceID, lanPeerDisplayName(p), lanPeerTooltip(p, msgs), func() {
					actionBtn(msgs.SettingsLanSyncTestBtn(), 26, 10, false, false, func() { a.testTrustedPeer(p) })
					actionBtn(msgs.SettingsLanSyncRemoveBtn(), 26, 10, false, true, func() { a.removeTrustedPeer(p.DeviceID) })
				})
			}
		})
	})
}
