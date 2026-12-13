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

func (a *clipApp) applyLanSyncDeviceNameFromInput(raw string) {
	name := store.TrimLanDisplayName(raw)
	a.lanSync.deviceNameBuf = name
	if a.settings.LanSyncDeviceName != name {
		a.settings.LanSyncDeviceName = name
		a.persistSettings()
		a.syncLanSyncConfig()
	}
}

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

func (a *clipApp) startLanSyncPairing() (string, bool) {
	if !a.settings.LanSyncEnabled {
		a.settings.LanSyncEnabled = true
		a.persistSettings()
		a.syncLanSyncConfig()
	}
	if a.lanSync.mgr != nil && a.lanSync.mgr.Running() {
		code, _, err := a.lanSync.mgr.StartPairing(lansync.DefaultPairingTTL)
		if err != nil {
			a.setStatus(locales.SettingsLanSyncPairErr(err.Error()))
			return "", false
		}
		a.copyLanSyncText(code)
		return code, true
	}
	return "", false
}

func (a *clipApp) copyLanSyncAddr(addr string) {
	if addr == "" {
		return
	}
	a.copyLanSyncText(addr)
	a.setQuickStatus(locales.SettingsLanSyncAddrCopied(addr))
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
			a.setStatus(locales.SettingsLanSyncPairOK(a.lanOriginDisplayName(peer.DeviceID, peer.DeviceName)))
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
		res, err := mgr.PingPeer(toLanPeer(p))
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
			a.setStatus(locales.SettingsLanSyncTestOK(p.Addr, a.lanOriginDisplayName(p.DeviceID, res.DeviceName)))
		})
	}()
}

func (a *clipApp) renderLanSyncSettings(c *ui.Context, msgs locales.Messages) {
	t, m, mo := c.Theme(), a.themeMetrics(), a.themeMotion()
	if a.settings.LanSyncEnabled && a.lanSync.mgr != nil && a.lanSync.mgr.Running() && time.Since(a.lanSync.lastAutoScan) > 15*time.Second {
		a.lanSync.lastAutoScan = time.Now()
		a.refreshLanSyncDiscovery()
	}
	a.renderSwitchRow(c, msgs.SettingsLanSync(), msgs.SettingsLanSyncDesc(), &a.settings.LanSyncEnabled, func(bool) {
		a.clearRemoveTrustedPeerConfirm()
		a.persistSettings()
		a.syncLanSyncConfig()
	})
	a.renderSwitchRow(c, msgs.SettingsLanSyncWriteClip(), msgs.SettingsLanSyncWriteClipDesc(), &a.settings.LanSyncWriteClip, func(bool) {
		a.clearRemoveTrustedPeerConfirm()
		a.persistSettings()
	})
	a.renderSwitchRow(c, msgs.SettingsLanSyncImages(), msgs.SettingsLanSyncImagesDesc(), &a.settings.LanSyncImages, func(bool) {
		a.clearRemoveTrustedPeerConfirm()
		a.persistSettings()
	})
	if !a.lanSync.deviceNameLoaded {
		a.lanSync.deviceNameBuf, a.lanSync.deviceNameLoaded = a.settings.LanSyncDeviceName, true
	}
	deviceNameFocused := a.lanSync.deviceNameHandle.Focused(c)
	if a.lanSync.deviceNameWasFocused && !deviceNameFocused {
		a.applyLanSyncDeviceNameFromInput(a.lanSync.deviceNameBuf)
	}
	a.lanSync.deviceNameWasFocused = deviceNameFocused

	if !a.lanSync.portLoaded {
		a.lanSync.portBuf, a.lanSync.portLoaded = strconv.Itoa(a.settings.LanSyncPort), true
	}
	// Apply listen port immediately when the input loses focus, before rendering IP chips.
	portFocused := a.lanSync.portHandle.Focused(c)
	if a.lanSync.portWasFocused && !portFocused {
		a.applyLanSyncPortFromInput(a.lanSync.portBuf)
	}
	a.lanSync.portWasFocused = portFocused

	// Commit inline peer alias edit when focus leaves the active alias input.
	if a.lanSync.editAliasPeerID != "" && !a.lanSync.editAliasFocusPending {
		aliasFocused := a.lanSync.editAliasHandle.Focused(c)
		if a.lanSync.editAliasWasFocused && !aliasFocused {
			a.commitPeerAliasEdit()
		} else {
			a.lanSync.editAliasWasFocused = aliasFocused
		}
	}

	const netControlHeight float32 = 28
	inputRadius := min(m.RadiusGroup, float32(10))
	cardRadius := min(m.RadiusControl, float32(12))

	divider := func() {
		ui.Box(c).FillWidth().Height(1).Background(t.Border.Alpha(0.28))
	}
	type lanActionTone uint8
	const (
		lanToneDefault lanActionTone = iota
		lanTonePrimary
		lanToneDanger
		lanToneDangerSolid
	)
	actionBtn := func(label string, h, px float32, tone lanActionTone, onClick func()) ui.Element {
		fs := float32(12)
		if h <= 26 {
			fs = 11.5
		}
		b := ui.ButtonBase(c).Height(h).Padding(0, px).Center().Shrink(0).Radius(m.ControlRadius(h)).Label(label)
		hovered := b.Hovered()
		bg, border, fg := t.Surface, t.Border.Alpha(0.7), t.Text
		switch tone {
		case lanTonePrimary:
			bg, border, fg = t.Accent, t.Accent, t.AccentText
			if hovered {
				bg, border = t.AccentHover, t.AccentHover
			}
		case lanToneDanger:
			fg = t.Danger
			if hovered {
				bg = t.Surface.Mix(t.Danger, 0.12)
				border = t.Danger.Alpha(0.55)
			}
		case lanToneDangerSolid:
			bg, border, fg = t.Danger, t.Danger, ui.RGB(255, 255, 255)
			if hovered {
				bg = t.Danger.Alpha(0.88)
				border = bg
			}
		default:
			if hovered {
				bg = t.SurfaceHover
				border = t.Border
			}
		}
		b.Background(bg).Border(1, border).Transition(mo.Color).OnClick(onClick).
			Children(func() { ui.Text(c, label).FontSize(fs).FontWeight(500).TextColor(fg).SingleLine() })
		return b
	}
	iconBtn := func(key string, icon *ui.SVG, label string, onClick func()) {
		b := ui.ButtonBase(c.Key(key)).Size(netControlHeight, netControlHeight).Center().Shrink(0).
			Radius(m.ControlRadius(netControlHeight)).Label(label)
		a.attachTooltip(c, b, label)
		bg, border, fg := t.Surface, t.Border.Alpha(0.7), t.TextMuted
		if b.Hovered() {
			bg, border, fg = t.SurfaceHover, t.Border, t.Text
		}
		b.Background(bg).Border(1, border).Transition(mo.Color).OnClick(onClick).
			Children(func() { ui.Icon(c, icon).FontSize(13.5).TextColor(fg) })
	}
	emptyHint := func(text string) {
		ui.Box(c).FillWidth().Padding(10, 12).Radius(cardRadius).
			Background(t.Background.Alpha(0.55)).Border(1, t.Border.Alpha(0.4)).Children(func() {
			ui.Text(c, text).FontSize(12).TextColor(t.TextMuted).Wrap()
		})
	}
	peerCard := func(key string, header, actions func(), sub string) {
		ui.Column(c).Key(key).FillWidth().Padding(9, 11).Gap(5).Radius(cardRadius).
			Background(t.Background.Alpha(0.65)).Border(1, t.Border.Alpha(0.5)).Children(func() {
			ui.Row(c).FillWidth().MinHeight(26).AlignItems(ui.Center).Gap(8).Children(func() {
				header()
				ui.Row(c).AlignItems(ui.Center).Gap(6).Shrink(0).Children(actions)
			})
			ui.Text(c, sub).FillWidth().FontSize(11.5).TextColor(t.TextMuted).SingleLine()
		})
	}

	ui.Column(c).FillWidth().Padding(6, 16, 10, 16).Gap(12).Children(func() {
		divider()

		// 本机网络信息与端口设置
		ui.Column(c).Key("lan-sync-net-section").FillWidth().Gap(8).Children(func() {
			ui.Row(c).Key("lan-sync-device-name-row").FillWidth().AlignItems(ui.Center).Gap(8).Children(func() {
				ui.Text(c, msgs.SettingsLanSyncDeviceName()).FontSize(13).FontWeight(500).TextColor(t.Text).Grow(1)
				nameBorder := t.Border.Alpha(0.8)
				if deviceNameFocused {
					nameBorder = t.Accent
				}
				nameBox := ui.TextInputBase(c.Key("lan-sync-device-name-input"), &a.lanSync.deviceNameBuf).
					Bind(&a.lanSync.deviceNameHandle).
					Height(netControlHeight).Width(156).Padding(0, 11).Radius(inputRadius).
					FontSize(12.5).TextColor(t.Text).
					Background(t.Background).Border(1, nameBorder).Transition(mo.Color).
					Placeholder(defaultLanDeviceName()).
					Label(msgs.SettingsLanSyncDeviceName()).
					ObserveInput(func(ev ui.InputEvent) {
						if ev.Kind == ui.InputPointerDown {
							a.clearRemoveTrustedPeerConfirm()
							a.activatePanelForInput()
						}
					})
				if nameBox.Submitted() {
					a.applyLanSyncDeviceNameFromInput(a.lanSync.deviceNameBuf)
				}
			})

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
							b := ui.ButtonBase(c.Key("lan-sync-ip-"+ip)).
								Height(netControlHeight).Padding(0, 11).Center().Shrink(0).
								Radius(inputRadius).Label(addr)
							bg, border, fg := t.Background.Alpha(0.75), t.Border.Alpha(0.55), t.TextMuted
							if b.Hovered() {
								bg, border, fg = t.SurfaceHover, t.Border, t.Text
							}
							b.Background(bg).Border(1, border).Transition(mo.Color).OnClick(func() {
								a.clearRemoveTrustedPeerConfirm()
								a.copyLanSyncAddr(addr)
							}).Children(func() {
								ui.Text(c, addr).FontSize(12.5).FontWeight(500).FontFeatures("tnum").TextColor(fg).SingleLine()
							})
						}
					})
				})
			}

			ui.Row(c).Key("lan-sync-port-row").FillWidth().AlignItems(ui.Center).Gap(8).Children(func() {
				ui.Text(c, msgs.SettingsLanSyncListen()).FontSize(13).FontWeight(500).TextColor(t.Text).Grow(1)
				portBorder := t.Border.Alpha(0.8)
				if portFocused {
					portBorder = t.Accent
				}
				portBox := ui.TextInputBase(c.Key("lan-sync-port-input"), &a.lanSync.portBuf).
					Bind(&a.lanSync.portHandle).
					Height(netControlHeight).Width(72).Padding(0, 11).Radius(inputRadius).
					FontSize(12.5).FontFeatures("tnum").TextColor(t.Text).
					Background(t.Background).Border(1, portBorder).Transition(mo.Color).
					Label(msgs.SettingsLanSyncListen()).
					ObserveInput(func(ev ui.InputEvent) {
						if ev.Kind == ui.InputPointerDown {
							a.clearRemoveTrustedPeerConfirm()
							a.activatePanelForInput()
						}
					})
				if portBox.Submitted() {
					a.applyLanSyncPortFromInput(a.lanSync.portBuf)
				}
			})
		})

		divider()

		// 设备配对（含附近未配对设备快捷填入）
		ui.Column(c).Key("lan-sync-pair-section").FillWidth().Gap(8).Children(func() {
			var pairCode string
			var pairActive bool
			if a.lanSync.mgr != nil {
				pairCode, _, pairActive = a.lanSync.mgr.PairingStatus()
			}
			ui.Row(c).FillWidth().Height(netControlHeight).AlignItems(ui.Center).Gap(8).Children(func() {
				ui.Text(c, msgs.SettingsLanSyncPairSection()).FontSize(13).FontWeight(600).TextColor(t.Text).Grow(1)
				ui.Row(c).AlignItems(ui.Center).Gap(6).Shrink(0).Children(func() {
					iconBtn("lan-sync-scan-btn", iconRotateCw, msgs.SettingsLanSyncScanBtn(), func() {
						a.clearRemoveTrustedPeerConfirm()
						a.lanSync.lastAutoScan, a.lanSync.localIPsAt = time.Now(), time.Time{}
						a.refreshLanSyncDiscovery()
					})
					if pairActive {
						codeBtn := ui.ButtonBase(c.Key("lan-sync-pair-code-pill")).
							Height(netControlHeight).Padding(0, 11).Center().Shrink(0).
							Radius(m.ControlRadius(netControlHeight)).Label(pairCode)
						bg, border := t.Accent.Alpha(0.10), t.Accent.Alpha(0.45)
						if codeBtn.Hovered() {
							bg, border = t.Accent.Alpha(0.18), t.Accent.Alpha(0.75)
						}
						codeBtn.Background(bg).Border(1, border).Transition(mo.Color).OnClick(func() {
							a.clearRemoveTrustedPeerConfirm()
							a.copyLanSyncPairCode(pairCode)
						}).Children(func() {
							ui.Text(c, pairCode).FontSize(12.5).FontWeight(600).FontFeatures("tnum").TextColor(t.Accent).SingleLine()
						})
						iconBtn("lan-sync-stop-code-btn", iconClear, msgs.SettingsLanSyncStopCodeBtn(), func() {
							a.clearRemoveTrustedPeerConfirm()
							if a.lanSync.mgr != nil {
								a.lanSync.mgr.StopPairing()
							}
						})
					} else {
						actionBtn(msgs.SettingsLanSyncGenCodeBtn(), netControlHeight, 12, lanToneDefault, func() {
							a.clearRemoveTrustedPeerConfirm()
							if code, ok := a.startLanSyncPairing(); ok {
								a.setQuickStatus(locales.LanMenuPairCodeCopied(code))
							}
						})
					}
				})
			})
			pairFocused := a.lanSync.pairAddrHandle.Focused(c) || a.lanSync.pairCodeHandle.Focused(c)
			pairBorder := t.Border.Alpha(0.8)
			if pairFocused {
				pairBorder = t.Accent
			}
			ui.Row(c.Key("lan-sync-pair-form")).FillWidth().AlignItems(ui.Center).Gap(8).Children(func() {
				ui.Row(c.Key("lan-sync-pair-seg")).Grow(1).Shrink(1).MinWidth(0).
					Height(netControlHeight).AlignItems(ui.Center).Radius(inputRadius).
					Background(t.Background).Border(1, pairBorder).Transition(mo.Color).
					ObserveInput(func(ev ui.InputEvent) {
						if ev.Kind == ui.InputPointerDown {
							a.clearRemoveTrustedPeerConfirm()
							a.activatePanelForInput()
						}
					}).
					Children(func() {
						addrIn := ui.TextInputBase(c.Key("lan-sync-pair-addr"), &a.lanSync.pairAddrBuf).
							Bind(&a.lanSync.pairAddrHandle).
							Grow(1).Shrink(1).MinWidth(0).Height(netControlHeight-2).Padding(0, 10).
							FontSize(12.5).FontFeatures("tnum").TextColor(t.Text).
							Placeholder(msgs.SettingsLanSyncPairAddrPlaceholder()).
							Label(msgs.SettingsLanSyncPairAddrPlaceholder())
						if addrIn.Submitted() {
							a.clearRemoveTrustedPeerConfirm()
							if strings.TrimSpace(a.lanSync.pairCodeBuf) == "" {
								a.lanSync.pairCodeHandle.Focus(c)
							} else {
								a.pairWithLanPeer(a.lanSync.pairAddrBuf, a.lanSync.pairCodeBuf)
							}
						}

						ui.Box(c).Width(1).Height(14).Background(t.Border.Alpha(0.55)).Shrink(0)

						codeIn := ui.TextInputBase(c.Key("lan-sync-pair-code"), &a.lanSync.pairCodeBuf).
							Bind(&a.lanSync.pairCodeHandle).
							Width(88).Shrink(0).Height(netControlHeight-2).Padding(0, 9).
							FontSize(12.5).FontFeatures("tnum").TextColor(t.Text).
							Placeholder(msgs.SettingsLanSyncPairCodePlaceholder()).
							Label(msgs.SettingsLanSyncPairCodePlaceholder())
						if codeIn.Submitted() {
							a.clearRemoveTrustedPeerConfirm()
							a.pairWithLanPeer(a.lanSync.pairAddrBuf, a.lanSync.pairCodeBuf)
						}
					})
				actionBtn(msgs.SettingsLanSyncPairBtn(), netControlHeight, 14, lanTonePrimary, func() {
					a.clearRemoveTrustedPeerConfirm()
					a.pairWithLanPeer(a.lanSync.pairAddrBuf, a.lanSync.pairCodeBuf)
				})
			})
			var discovered []lansync.DiscoveredPeer
			if a.lanSync.mgr != nil {
				for _, dp := range a.lanSync.mgr.DiscoveredPeers() {
					if !slices.ContainsFunc(a.settings.LanSyncTrustedPeers, func(tp store.LanTrustedPeer) bool { return tp.DeviceID == dp.DeviceID }) {
						discovered = append(discovered, dp)
					}
				}
			}
			if len(discovered) > 0 {
				ui.Row(c.Key("lan-sync-nearby-row")).FillWidth().AlignItems(ui.Center).Gap(6).Wrap().Children(func() {
					for _, dp := range discovered {
						d := dp
						name := strings.TrimSpace(d.DeviceName)
						a11y := d.Addr
						if name != "" {
							a11y = name + " " + d.Addr
						}
						if d.Pairing {
							a11y += " " + msgs.SettingsLanSyncPairingBadge()
						}
						chip := ui.ButtonBase(c.Key("discovered-"+d.DeviceID)).
							Height(26).Padding(0, 10).Center().Shrink(0).
							Radius(m.ControlRadius(26)).Label(a11y)
						bg, border := t.Background.Alpha(0.75), t.Border.Alpha(0.55)
						if chip.Hovered() {
							bg, border = t.SurfaceHover, t.Border
						}
						chip.Background(bg).Border(1, border).Transition(mo.Color).OnClick(func() {
							a.clearRemoveTrustedPeerConfirm()
							a.lanSync.pairAddrBuf = d.Addr
							a.lanSync.pairCodeHandle.Focus(c)
						}).Children(func() {
							ui.Row(c).AlignItems(ui.Center).Gap(6).Children(func() {
								if d.Pairing {
									ui.Box(c).Size(6, 6).Radius(3).Background(t.Accent).Shrink(0)
								}
								if name != "" {
									ui.Text(c, name).FontSize(11.5).FontWeight(500).TextColor(t.Text).SingleLine()
								}
								ui.Text(c, d.Addr).FontSize(11.5).FontFeatures("tnum").TextColor(t.TextMuted).SingleLine()
							})
						})
					}
				})
			}
		})

		divider()

		// 已配对设备
		ui.Column(c).FillWidth().Gap(8).Children(func() {
			ui.Text(c, msgs.SettingsLanSyncTrustedTitle()).FontSize(13).FontWeight(600).TextColor(t.Text)
			if len(a.settings.LanSyncTrustedPeers) == 0 {
				emptyHint(msgs.SettingsLanSyncTrustedEmpty())
			}
			for _, peer := range a.settings.LanSyncTrustedPeers {
				p := peer
				confirming := a.lanSync.confirmRemovePeerID == p.DeviceID
				removeLabel := msgs.SettingsLanSyncRemoveBtn()
				removeTone := lanToneDanger
				if confirming {
					removeLabel = msgs.SettingsLanSyncConfirmRemoveBtn()
					removeTone = lanToneDangerSolid
				}
				editingAlias := a.lanSync.editAliasPeerID == p.DeviceID
				peerCard("trusted-"+p.DeviceID, func() {
					if editingAlias {
						placeholder := strings.TrimSpace(p.DeviceName)
						if placeholder == "" {
							placeholder = p.DeviceID
						}
						aliasBorder := t.Border.Alpha(0.8)
						if a.lanSync.editAliasHandle.Focused(c) || a.lanSync.editAliasFocusPending {
							aliasBorder = t.Accent
						}
						aliasIn := ui.TextInputBase(c.Key("lan-sync-alias-input-"+p.DeviceID), &a.lanSync.editAliasBuf).
							Bind(&a.lanSync.editAliasHandle).
							Grow(1).Shrink(1).MinWidth(0).Height(26).Padding(0, 8).Radius(m.ControlRadius(26)).
							FontSize(12.5).TextColor(t.Text).
							Background(t.Background).Border(1, aliasBorder).Transition(mo.Color).
							Placeholder(placeholder).Label(msgs.SettingsLanSyncAliasLabel()).
							ObserveInput(func(ev ui.InputEvent) {
								if ev.Kind == ui.InputPointerDown {
									a.clearRemoveTrustedPeerConfirm()
									a.activatePanelForInput()
								}
							})
						if a.lanSync.editAliasFocusPending {
							a.lanSync.editAliasFocusPending = false
							a.lanSync.editAliasHandle.Focus(c)
						}
						if aliasIn.Submitted() {
							a.commitPeerAliasEdit()
						}
						return
					}
					title := lanPeerDisplayName(p)
					nameBtn := ui.ButtonBase(c.Key("lan-sync-alias-btn-"+p.DeviceID)).
						Grow(1).Shrink(1).MinWidth(0).Height(26).Padding(0, 4, 0, 0).
						Radius(m.RadiusMicro).Label(msgs.SettingsLanSyncAliasLabel() + " " + title)
					iconCol := t.TextMuted.Alpha(0.45)
					bg := ui.Transparent
					if nameBtn.Hovered() {
						iconCol = t.TextMuted
						bg = t.SurfaceHover
					}
					nameBtn.Background(bg).Transition(mo.Color).OnClick(func() {
						a.beginPeerAliasEdit(p)
					}).Children(func() {
						ui.Row(c).FillWidth().AlignItems(ui.Center).Gap(5).MinWidth(0).Children(func() {
							ui.Text(c, title).Shrink(1).MinWidth(0).FontSize(13).FontWeight(600).TextColor(t.Text).SingleLine()
							ui.Icon(c, iconEdit).FontSize(11.5).TextColor(iconCol).Shrink(0)
						})
					})
				}, func() {
					actionBtn(msgs.SettingsLanSyncTestBtn(), 26, 10, lanToneDefault, func() {
						a.clearRemoveTrustedPeerConfirm()
						a.testTrustedPeer(p)
					})
					btn := actionBtn(removeLabel, 26, 10, removeTone, func() {
						a.armOrRemoveTrustedPeer(p.DeviceID)
					})
					if confirming {
						btn.Bind(&a.lanSync.confirmRemoveHandle)
					}
				}, lanPeerTooltip(p, msgs))
			}
		})
	})
}
