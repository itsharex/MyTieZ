package app

import (
	"strconv"
	"strings"
	"time"

	"mytiez/internal/store"
	"mytiez/locales"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
)

type settingsPageState struct {
	open   bool
	scroll ui.ScrollState
}

// Zero value keeps every group collapsed by default.
type settingsGroupExpanded struct {
	general          bool
	window           bool
	shortcuts        bool
	clipboard        bool
	lanSync          bool
	privacy          bool
	appearance       bool
	listLayout       bool
	openApps         bool
	data             bool
	privacyKinds     bool
	privacyRules     bool
	privacyMasking   bool
	copyRulesApps    bool
	copyRulesCleanup bool
	accentPicker     bool
	fontPicker       bool
}

type settingEntry struct {
	section  string
	keywords []string
	hidden   bool
	render   func()
}

type settingGroupDef struct {
	key      string
	title    string
	icon     *ui.SVG
	expanded *bool
	entries  []settingEntry
}

type settingsSearchState struct {
	query        string
	open         bool
	focusPending bool
	wasFocused   bool
	inputHandle  ui.Handle
	boxHandle    ui.Handle
	btnHandle    ui.Handle
}

const (
	settingsNavDefaultWidth float32 = 204
	settingsNavMinWidth     float32 = 176
	settingsNavMaxWidth     float32 = 280
	settingsContentMinWidth float32 = 320
	settingsAboutKey        string  = "about"
)

type settingsWideState struct {
	navWidth  float32
	activeKey string
	navScroll ui.ScrollState
}

func (s *settingsWideState) ensureDefaults(groups []settingGroupDef) {
	if s.navWidth <= 0 {
		s.navWidth = settingsNavDefaultWidth
	}
	if s.activeKey == settingsAboutKey {
		return
	}
	for _, g := range groups {
		if g.key == s.activeKey {
			return
		}
	}
	if len(groups) > 0 {
		s.activeKey = groups[0].key
	}
}

var settingsFloatingSearchTransition = ui.ElementTransition{
	Animation: &ui.Animation{
		Duration: 180 * time.Millisecond,
		Ease:     ui.EaseOut,
	},
	Enter: &ui.Motion{Y: -10, Opacity: 0},
}

func (a *clipApp) openSettingsSearch() {
	a.cancelHotkeyRecording()
	a.settingsSearch.open = true
	a.settingsSearch.focusPending = true
	a.settingsSearch.wasFocused = false
	a.activatePanelForInput()
}

func (a *clipApp) clearSettingsSearch() {
	a.cancelHotkeyRecording()
	a.settingsSearch.query = ""
	a.settingsPage.scroll = ui.ScrollState{}
	a.settingsSearch.focusPending = true
	a.settingsSearch.wasFocused = false
	a.activatePanelForInput()
}

func (a *clipApp) closeSettingsSearch() {
	a.cancelHotkeyRecording()
	a.settingsSearch.open = false
	a.settingsSearch.focusPending = false
	a.settingsSearch.wasFocused = false
	if a.settingsSearch.query != "" {
		a.settingsSearch.query = ""
		a.settingsPage.scroll = ui.ScrollState{}
	}
}

func (a *clipApp) activeHotkeyRecorderHandle() *ui.Handle {
	switch a.hotkeyRec.target {
	case recordTargetGlobal:
		return &a.hotkeyRec.globalHandle
	case recordTargetGlobalPlain:
		return &a.hotkeyRec.globalPlainHandle
	case recordTargetSeqPaste:
		return &a.hotkeyRec.seqHandle
	default:
		return nil
	}
}

func (a *clipApp) syncHotkeyRecordingFocus(c *ui.Context) {
	if !a.hotkeyRec.recording || a.hotkeyRec.focusPending {
		return
	}
	if h := a.activeHotkeyRecorderHandle(); h == nil || !h.Focused(c) {
		a.cancelHotkeyRecording()
	}
}

func (a *clipApp) cancelHotkeyRecordingIfUnmounted(c *ui.Context) {
	if !a.hotkeyRec.recording {
		return
	}
	if h := a.activeHotkeyRecorderHandle(); h == nil || !c.Resolve(*h).Valid() {
		a.cancelHotkeyRecording()
	}
}

func (a *clipApp) toggleSettingsSearch() {
	if a.settingsSearch.open {
		a.closeSettingsSearch()
		return
	}
	a.openSettingsSearch()
}

func (a *clipApp) closeSettings() {
	a.cancelHotkeyRecording()
	a.settingsPage.open = false
	a.settingsSearch.open = false
	a.settingsSearch.focusPending = false
	a.settingsSearch.wasFocused = false
	a.settingsSearch.query = ""
	a.expanded.accentPicker = false
	a.expanded.fontPicker = false
	a.uiScale.dragging = false
	a.expanded.privacyKinds = false
	a.expanded.privacyRules = false
	a.expanded.privacyMasking = false
	a.expanded.copyRulesApps = false
	a.expanded.copyRulesCleanup = false
	a.copyRulesUI.appInput = ""
	a.settingsPage.scroll = ui.ScrollState{}
	a.settingsWide.navScroll = ui.ScrollState{}
	a.fontPicker.query = ""
	a.fontPicker.list = ui.ListState{}
	a.confirm.clearAll = false
	a.confirm.resetSettings = false
	a.clearRemoveTrustedPeerConfirm()
	a.commitPeerAliasEdit()
	if a.lanSync.deviceNameLoaded {
		a.applyLanSyncDeviceNameFromInput(a.lanSync.deviceNameBuf)
		a.lanSync.deviceNameWasFocused = false
	}
	if a.lanSync.portLoaded {
		a.applyLanSyncPortFromInput(a.lanSync.portBuf)
		a.lanSync.portWasFocused = false
	}
}

func settingsMatchQuery(query string, fields ...string) bool {
	if strings.TrimSpace(query) == "" {
		return true
	}
	var b strings.Builder
	for _, f := range fields {
		if f == "" {
			continue
		}
		if b.Len() > 0 {
			b.WriteByte(' ')
		}
		b.WriteString(f)
	}
	return store.MatchText(b.String(), query)
}

func (a *clipApp) settingsView(c *ui.Context) {
	t := c.Theme()
	m := a.themeMetrics()
	mo := a.themeMotion()
	msgs := locales.In(c.Locale())

	a.syncHotkeyRecordingFocus(c)

	// Collapse the empty search bar and unhighlight its header button on the same frame focus leaves.
	if a.settingsSearch.open && a.settingsSearch.wasFocused && !a.settingsSearch.focusPending &&
		strings.TrimSpace(a.settingsSearch.query) == "" &&
		!a.settingsSearch.boxHandle.FocusWithin(c) &&
		!a.settingsSearch.btnHandle.Focused(c) {
		a.closeSettingsSearch()
	}

	ui.Column(c.Key("settings-page")).Fill().Transition(mo.SettingsEnter).
		ObserveInput(func(ev ui.InputEvent) {
			if ev.Kind == ui.InputPointerDown && a.lanSync.confirmRemovePeerID != "" {
				b := a.lanSync.confirmRemoveHandle.Bounds(c)
				if b.W <= 0 || ev.X < b.X || ev.X > b.X+b.W || ev.Y < b.Y || ev.Y > b.Y+b.H {
					a.clearRemoveTrustedPeerConfirm()
				}
			}
		}).Children(func() {
		// Settings top bar (single compact row matching main view height, with search button on the right).
		ui.Column(c).FillWidth().Padding(10, 16, 8, 16).Children(func() {
			ui.Row(c).Height(m.HeaderBtnSize).AlignItems(ui.Center).Gap(8).DragWindow().Children(func() {
				a.renderHeaderIconBtn(c, iconBack, msgs.HeaderBack(), false, false, a.closeSettings)

				ui.Text(c, msgs.SettingsTitle()).FontSize(17).FontWeight(600).TextColor(t.Text)
				ui.Box(c).Grow(1)
				ui.Row(c).AlignItems(ui.Center).Gap(4).Children(func() {
					a.renderHeaderIconBtn(c, iconSearch, msgs.SettingsSearchLabel(), a.settingsSearch.open, false, a.toggleSettingsSearch).
						Bind(&a.settingsSearch.btnHandle)
					a.renderWindowActionButtons(c)
				})
			})
		})

		scrolled := a.settingsPage.scroll.Y > 2
		seam := ui.Box(c.Key("settings-top-seam")).FillWidth().Height(1)
		fade := seam.Animate("seam", b2f(scrolled), 140*time.Millisecond)
		seam.Background(t.Border.Alpha(0.16 + 0.42*fade))

		query := strings.TrimSpace(a.settingsSearch.query)
		searching := query != ""
		groups := a.buildSettingsGroups(c, msgs, searching)
		wideMode := a.isWideLayout(c) && !searching

		ui.Box(c.Key("settings-body")).FillWidth().Grow(1).Clip().Children(func() {
			if wideMode {
				a.renderSettingsWideBody(c, msgs, groups, fade)
			} else {
				a.renderSettingsSingleBody(c, msgs, groups, query, searching, fade)
			}

			if a.settingsSearch.open {
				a.renderSettingsFloatingSearch(c, msgs)
			}
		})

		a.cancelHotkeyRecordingIfUnmounted(c)

		a.renderBackupDialog(c)
	})
}

func attachSettingsTopScrollShadow(scroll ui.Element, fade float32, t *ui.Theme) {
	if fade <= 0 {
		return
	}
	maxAlpha := float32(0.065)
	if t.Dark {
		maxAlpha = 0.22
	}
	scroll.DrawOver(func(p *ui.Painter, r ui.Rect) {
		const h float32 = 12
		shadowRect := ui.Rect{X: r.X, Y: r.Y, W: r.W, H: min(h, r.H)}
		p.FillGradient(shadowRect, ui.LinearGradient{
			From:  ui.RGBA(0, 0, 0, maxAlpha*fade),
			To:    ui.RGBA(0, 0, 0, 0),
			Angle: 180,
		}, 0)
	})
}

func (a *clipApp) renderSettingsSingleBody(c *ui.Context, msgs locales.Messages, groups []settingGroupDef, query string, searching bool, fade float32) {
	t := c.Theme()
	m := a.themeMetrics()
	scroll := ui.Scroll(c.Key("settings-scroll")).TrackScroll(&a.settingsPage.scroll).Fill()
	attachSettingsTopScrollShadow(scroll, fade, t)
	topPad := float32(12)
	if searching && a.settingsSearch.open {
		// Reserve top padding only when search results are shown so opening the bar does not push cards down.
		topPad = 12 + m.SearchBoxHeight + 10
	}
	scroll.Children(func() {
		ui.Column(c).FillWidth().Padding(topPad, 16, 10, 16).Gap(7).Children(func() {
			matchedGroups := 0
			for _, g := range groups {
				group := g
				if !searching {
					a.renderSettingsGroup(c, group.key, group.title, group.icon, group.expanded, func() {
						a.renderSettingEntries(c, group.entries)
					})
					continue
				}

				groupTitleMatched := settingsMatchQuery(query, group.title)
				var matched []settingEntry
				if groupTitleMatched {
					matched = group.entries
				} else {
					for _, entry := range group.entries {
						fields := make([]string, 0, len(entry.keywords)+2)
						fields = append(fields, group.title, entry.section)
						fields = append(fields, entry.keywords...)
						if settingsMatchQuery(query, fields...) {
							matched = append(matched, entry)
						}
					}
				}
				if len(matched) == 0 {
					continue
				}
				matchedGroups++
				a.renderSettingsSearchGroup(c, group.key, group.title, group.icon, func() {
					a.renderSettingEntries(c, matched)
				})
			}

			footerFields := []string{
				msgs.SettingsResetAll(),
				"reset version 重置 恢复 版本",
			}
			if supportsAutoUpdater() {
				footerFields = append(footerFields, msgs.SettingsCheckUpdate(), "update 更新")
			}
			if supportsHideTrayIcon() && a.settings.HideTrayIcon {
				footerFields = append(footerFields, msgs.SettingsQuitApp(), "quit exit 退出")
			}
			footerMatched := !searching || settingsMatchQuery(query, footerFields...)

			if searching && matchedGroups == 0 && !footerMatched {
				a.renderSettingsSearchEmpty(c, msgs)
			}

			// Footer with reset action and version info.
			if footerMatched {
				a.renderSettingsFooter(c, msgs)
			}
		})
	})
}

func (a *clipApp) renderSettingsWideBody(c *ui.Context, msgs locales.Messages, groups []settingGroupDef, fade float32) {
	t := c.Theme()
	a.settingsWide.ensureDefaults(groups)

	ui.Split(c.Key("settings-wide-split"), &a.settingsWide.navWidth,
		func() {
			a.renderSettingsWideNav(c, msgs, groups)
		},
		func() {
			a.renderSettingsWideContent(c, msgs, groups, fade, t)
		},
	).SplitLimits(ui.SplitLimits{
		FirstMin:  settingsNavMinWidth,
		FirstMax:  settingsNavMaxWidth,
		SecondMin: settingsContentMinWidth,
	}).SplitReset(settingsNavDefaultWidth).Fill()
}

func (a *clipApp) renderSettingsWideNav(c *ui.Context, msgs locales.Messages, groups []settingGroupDef) {
	t := c.Theme()
	navBg := t.Surface.Mix(t.Background, 0.45)

	ui.Column(c.Key("settings-wide-nav")).Fill().Background(navBg).Children(func() {
		ui.Scroll(c.Key("settings-nav-scroll")).TrackScroll(&a.settingsWide.navScroll).Grow(1).FillWidth().Children(func() {
			ui.Column(c).FillWidth().Padding(12, 10, 8, 10).Gap(2).Children(func() {
				for _, g := range groups {
					group := g
					a.renderSettingsNavItem(c, group.key, group.title, group.icon)
				}
			})
		})

		ui.Box(c).FillWidth().Height(1).Background(t.Border.Alpha(0.55))
		ui.Column(c).FillWidth().Padding(8, 10, 10, 10).Children(func() {
			a.renderSettingsNavItem(c, settingsAboutKey, msgs.SettingsGroupAbout(), iconInfo)
		})
	})
}

func (a *clipApp) renderSettingsNavItem(c *ui.Context, key, label string, icon *ui.SVG) {
	t := c.Theme()
	m := a.themeMetrics()
	mo := a.themeMotion()
	active := a.settingsWide.activeKey == key

	btn := ui.ButtonBase(c.Key("settings-nav-"+key)).FillWidth().Height(34).Padding(0, 10).
		Radius(m.RadiusControl).Label(label)
	bg := ui.Transparent
	iconColor := t.TextMuted
	textColor := t.Text
	weight := 400
	if active {
		bg = t.Accent.Alpha(0.12)
		iconColor = t.Accent
		weight = 600
	} else if btn.Pressed() {
		bg = t.SurfacePressed
	} else if btn.Hovered() {
		bg = t.SurfaceHover
	}
	btn.Background(bg).Transition(mo.Color).
		OnClick(func() {
			if a.settingsWide.activeKey == key {
				return
			}
			a.cancelHotkeyRecording()
			a.settingsWide.activeKey = key
			a.settingsPage.scroll = ui.ScrollState{}
		}).
		Children(func() {
			ui.Row(c).FillWidth().AlignItems(ui.Center).Gap(10).Children(func() {
				ui.Icon(c, icon).FontSize(16).TextColor(iconColor)
				ui.Text(c, label).FontSize(13.5).FontWeight(weight).TextColor(textColor).SingleLine().Grow(1)
			})
		})
}

func (a *clipApp) renderSettingsWideContent(c *ui.Context, msgs locales.Messages, groups []settingGroupDef, fade float32, t *ui.Theme) {
	scroll := ui.Scroll(c.Key("settings-wide-content-scroll")).TrackScroll(&a.settingsPage.scroll).Fill()
	attachSettingsTopScrollShadow(scroll, fade, t)

	scroll.Children(func() {
		ui.Column(c).FillWidth().AlignItems(ui.Center).Padding(18, 24, 32, 24).Children(func() {
			ui.Column(c.Key("settings-wide-page-"+a.settingsWide.activeKey)).FillWidth().MaxWidth(680).Gap(12).Children(func() {
				if a.settingsWide.activeKey == settingsAboutKey {
					ui.Row(c).AlignItems(ui.Center).Gap(8).Children(func() {
						ui.Icon(c, iconInfo).FontSize(18).TextColor(t.Accent)
						ui.Text(c, msgs.SettingsGroupAbout()).FontSize(17).FontWeight(600).TextColor(t.Text)
					})
					ui.Box(c).FillWidth().Height(1).Background(t.Border.Alpha(0.55))
					a.renderSettingsFooter(c, msgs)
					return
				}

				var activeGroup *settingGroupDef
				for i := range groups {
					if groups[i].key == a.settingsWide.activeKey {
						activeGroup = &groups[i]
						break
					}
				}
				if activeGroup == nil && len(groups) > 0 {
					activeGroup = &groups[0]
				}
				if activeGroup == nil {
					return
				}

				ui.Row(c).AlignItems(ui.Center).Gap(8).Children(func() {
					ui.Icon(c, activeGroup.icon).FontSize(18).TextColor(t.Accent)
					ui.Text(c, activeGroup.title).FontSize(17).FontWeight(600).TextColor(t.Text)
				})
				ui.Box(c).FillWidth().Height(1).Background(t.Border.Alpha(0.55))
				a.renderSettingEntries(c, activeGroup.entries)
			})
		})
	})
}

func (a *clipApp) renderSettingsFloatingSearch(c *ui.Context, msgs locales.Messages) {
	t := c.Theme()
	m := a.themeMetrics()
	mo := a.themeMotion()
	if a.settingsSearch.focusPending {
		a.settingsSearch.focusPending = false
		a.settingsSearch.inputHandle.Focus(c)
	}
	focused := a.settingsSearch.inputHandle.Focused(c)
	if focused || a.settingsSearch.boxHandle.FocusWithin(c) {
		a.settingsSearch.wasFocused = true
	}
	searchBorder := t.Border
	if focused {
		searchBorder = t.Accent
	}
	ui.Row(c.Key("settings-floating-search")).
		Bind(&a.settingsSearch.boxHandle).
		Absolute().Top(12).Left(16).Right(16).ZIndex(25).
		Height(m.SearchBoxHeight).Padding(0, 12).Gap(8).
		AlignItems(ui.Center).Radius(m.SearchRadius()).
		Background(a.floatingSurface(c, t)).Border(1, searchBorder).
		Shadow(0, 8, 24, 0, ui.RGBA(0, 0, 0, shadowAlpha(t, 0.16, 0.48))).
		Transition(settingsFloatingSearchTransition).
		ObserveInput(func(ev ui.InputEvent) {
			if ev.Kind == ui.InputPointerDown {
				a.activatePanelForInput()
			}
		}).
		Children(func() {
			ui.Icon(c, iconSearch).FontSize(18).TextColor(t.TextMuted)
			in := ui.TextInputBase(c.Key("settings-search-input"), &a.settingsSearch.query).
				Bind(&a.settingsSearch.inputHandle).
				Grow(1).FontSize(14).FontWeight(500).
				Placeholder(msgs.SettingsSearchPlaceholder()).
				Label(msgs.SettingsSearchLabel())
			if in.Changed() {
				a.settingsPage.scroll = ui.ScrollState{}
			}
			if a.settingsSearch.query != "" {
				clr := ui.ButtonBase(c.Key("settings-search-clear")).Size(24, 24).Center().
					Radius(m.RadiusMicro).Label(msgs.SettingsSearchClear())
				if clr.Hovered() {
					clr.Background(t.SurfaceHover)
				}
				clr.Transition(mo.Color).OnClick(a.clearSettingsSearch).Children(func() {
					ui.Icon(c, iconClear).FontSize(16).TextColor(t.TextMuted)
				})
			}
		})
}

func (a *clipApp) renderSettingEntries(c *ui.Context, entries []settingEntry) {
	t := c.Theme()
	lastSection := ""
	for i, entry := range entries {
		if entry.section != "" && entry.section != lastSection {
			if i > 0 {
				ui.Box(c).FillWidth().Padding(4, 16, 2, 16).Children(func() {
					ui.Box(c).FillWidth().Height(1).Background(t.Border.Alpha(0.32))
				})
			}
			ui.Row(c).FillWidth().Padding(6, 16, 2, 16).Children(func() {
				ui.Text(c, entry.section).FontSize(11.5).FontWeight(600).TextColor(t.TextMuted).SingleLine()
			})
			lastSection = entry.section
		}
		entry.render()
	}
}

func (a *clipApp) renderSettingsSearchEmpty(c *ui.Context, msgs locales.Messages) {
	t := c.Theme()
	m := a.themeMetrics()
	mo := a.themeMotion()
	ui.Column(c.Key("settings-search-empty")).FillWidth().AlignItems(ui.Center).Padding(36, 16, 28, 16).Gap(10).Children(func() {
		ui.Box(c).Size(40, 40).Center().Radius(20).Background(t.Text.Alpha(0.05)).Children(func() {
			ui.Icon(c, iconSearch).FontSize(18).TextColor(t.TextMuted)
		})
		ui.Text(c, msgs.SettingsSearchEmpty()).FontSize(13.5).TextColor(t.TextMuted)
		clr := ui.ButtonBase(c).Height(m.PillHeight).Padding(0, 14).Radius(m.ControlRadius(m.PillHeight)).Label(msgs.SettingsSearchClear())
		clr.Background(surfaceBg(t, clr.Hovered())).Border(1, t.Border.Alpha(0.7)).Transition(mo.Color).
			OnClick(a.clearSettingsSearch).
			Children(func() {
				ui.Text(c, msgs.SettingsSearchClear()).FontSize(12.5).FontWeight(500).TextColor(t.Text)
			})
	})
}

func (a *clipApp) renderSettingsFooter(c *ui.Context, msgs locales.Messages) {
	t := c.Theme()
	m := a.themeMetrics()
	mo := a.themeMotion()
	footerRadius := m.RadiusCard
	if m.PillControls {
		footerRadius = m.ControlRadius(36)
	}
	ui.Column(c).FillWidth().AlignItems(ui.Center).Padding(7, 0, 0, 0).Gap(10).Children(func() {
		ui.Row(c).AlignItems(ui.Center).Gap(8).Children(func() {
			resetBg, resetBorder, resetText := t.Surface, t.Border, t.Text
			resetBtn := ui.ButtonBase(c).Height(36).Padding(0, 18).Radius(footerRadius).Label(msgs.SettingsResetAll())
			if resetBtn.Hovered() {
				resetBg = t.SurfaceHover
				resetBorder = t.Border.Mix(t.TextMuted, 0.35)
			}
			if resetBtn.Pressed() {
				resetBtn.AnimatePose(ui.Pose{Scale: 0.96}, ui.Snappy)
			} else {
				resetBtn.AnimatePose(ui.Pose{}, ui.Snappy)
			}
			resetBtn.Background(resetBg).Border(1, resetBorder).Transition(mo.Color).
				OnClick(func() { a.confirm.resetSettings = true }).
				Children(func() {
					ui.Row(c).AlignItems(ui.Center).Gap(7).Children(func() {
						ui.Icon(c, iconRotateCcw).FontSize(16).TextColor(resetText)
						ui.Text(c, msgs.SettingsResetAll()).FontSize(14).TextColor(resetText)
					})
				})

			if supportsHideTrayIcon() && a.settings.HideTrayIcon {
				quitBg, quitBorder, quitText := t.Surface, t.Border, t.Danger
				quitBtn := ui.ButtonBase(c.Key("settings-quit-app")).Height(36).Padding(0, 16).Radius(footerRadius).Label(msgs.SettingsQuitApp())
				if quitBtn.Hovered() {
					quitBg = t.Surface.Mix(t.Danger, 0.12)
					quitBorder = t.Danger.Alpha(0.75)
				}
				if quitBtn.Pressed() {
					quitBtn.AnimatePose(ui.Pose{Scale: 0.96}, ui.Snappy)
				} else {
					quitBtn.AnimatePose(ui.Pose{}, ui.Snappy)
				}
				quitBtn.Background(quitBg).Border(1, quitBorder).Transition(mo.Color).
					OnClick(a.quitApp).
					Children(func() {
						ui.Row(c).AlignItems(ui.Center).Gap(6).Children(func() {
							ui.Icon(c, iconPower).FontSize(15).TextColor(quitText)
							ui.Text(c, msgs.SettingsQuitApp()).FontSize(14).TextColor(quitText)
						})
					})
			}
		})

		ui.Column(c).AlignItems(ui.Center).Gap(5).Children(func() {
			ui.Text(c, "MyTieZ v"+appVersion()).FontSize(13).TextColor(t.TextMuted)
			if supportsAutoUpdater() {
				a.renderUpdateControls(c, msgs)
			}
		})
	})
}

func (a *clipApp) renderUpdateControls(c *ui.Context, msgs locales.Messages) {
	t := c.Theme()
	m := a.themeMetrics()
	mo := a.themeMotion()
	btnLabel := msgs.SettingsCheckUpdate()
	accent := false
	switch {
	case a.updater.ready:
		btnLabel = msgs.SettingsRestartToUpdate()
		accent = true
	case a.updater.installing:
		btnLabel = msgs.SettingsDownloadingUpdate(strconv.Itoa(a.updater.progress))
	case a.updater.checking:
		btnLabel = msgs.SettingsCheckingUpdate()
	case a.updater.available != nil:
		btnLabel = msgs.SettingsInstallUpdate()
		accent = true
	}

	btn := ui.ButtonBase(c).Height(m.PillHeight).Padding(0, 14).Radius(m.ControlRadius(m.PillHeight)).Label(btnLabel)
	bg, border, fg := t.Surface, t.Border.Alpha(0.7), t.Text
	if accent {
		bg, border, fg = t.Accent, t.Accent, t.AccentText
		if btn.Hovered() {
			bg, border = t.AccentHover, t.AccentHover
		}
	} else if btn.Hovered() {
		bg, border = t.SurfaceHover, t.Border
	}
	btn.Background(bg).Border(1, border).Transition(mo.Color).
		OnClick(func() {
			switch {
			case a.updater.ready:
				if mygo.App.IsReady() {
					mygo.App.Relaunch()
				}
			case a.updater.checking || a.updater.installing:
				return
			case a.updater.available != nil:
				a.installAvailableUpdate()
			default:
				a.checkForUpdates(true)
			}
		}).
		Children(func() {
			ui.Text(c, btnLabel).FontSize(12.5).FontWeight(500).TextColor(fg)
		})
}
