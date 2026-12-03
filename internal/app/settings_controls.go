package app

import (
	"strconv"

	"mytiez/locales"

	"github.com/egoist/mygo/ui"
)

type choiceOption struct {
	label   string
	a11y    string
	tooltip string
	active  bool
	onClick func()
}

type hotkeyRecorderSpec struct {
	key           string
	target        string
	handle        *ui.Handle
	title         string
	desc          string
	recordingDesc string
	current       string
	emptyLabel    string
	recA11y       string
	muted         bool
	canReset      bool
	resetIcon     *ui.SVG
	resetA11y     string
	resetTooltip  string
	onReset       func()
	onStart       func()
}

func (a *clipApp) renderSettingsGroupIcon(c *ui.Context, icon *ui.SVG, active bool) {
	if icon == nil {
		return
	}
	t := c.Theme()
	m := a.themeMetrics()
	mo := a.themeMotion()
	bg := t.Text.Alpha(0.05)
	if t.Dark {
		bg = t.Text.Alpha(0.07)
	}
	fg := t.TextMuted
	if active {
		bg = t.Accent.Alpha(0.12)
		if t.Dark {
			bg = t.Accent.Alpha(0.18)
		}
		fg = t.Accent
	}
	ui.Box(c).Size(26, 26).Shrink(0).Center().Radius(m.RadiusMicro + 2).
		Background(bg).Transition(mo.Color).
		Children(func() {
			ui.Icon(c, icon).FontSize(14.5).TextColor(fg)
		})
}

func (a *clipApp) renderSettingsGroup(c *ui.Context, key, title string, icon *ui.SVG, expanded *bool, body func()) {
	t := c.Theme()
	m := a.themeMetrics()
	sa := shadowAlpha(t, 0.05, 0.22)
	ui.Column(c.Key("group-"+key)).FillWidth().Radius(m.RadiusControl).
		Background(t.Surface).Border(1, t.Border.Alpha(0.38)).
		Shadow(0, 2, 8, 0, ui.RGBA(0, 0, 0, sa)).
		Children(func() {
			p := ui.CollapsibleBase(c, expanded)
			tr := p.Trigger.FillWidth().MinHeight(44).Padding(0, 14, 0, 12).Radius(m.RadiusControl).
				Justify(ui.SpaceBetween).AlignItems(ui.Center).Label(title)
			if tr.Hovered() {
				tr.Background(t.SurfaceHover)
			}
			tr.Children(func() {
				ui.Row(c).AlignItems(ui.Center).Gap(10).Children(func() {
					a.renderSettingsGroupIcon(c, icon, expanded != nil && *expanded)
					ui.Text(c, title).FontSize(14).FontWeight(600).TextColor(t.Text)
				})
				ui.Icon(c, iconChevronRight).FontSize(15).TextColor(t.TextMuted).Rotate(90 * p.Progress())
			})

			if panel := p.Panel(func() {
				ui.Box(c).FillWidth().Height(1).Background(t.Border.Alpha(0.35))
				ui.Column(c).FillWidth().Padding(4, 0, 8, 0).Children(body)
			}); panel.Valid() {
				panel.FillWidth()
			}
		})
}

func (a *clipApp) renderSettingsSearchGroup(c *ui.Context, key, title string, icon *ui.SVG, body func()) {
	t := c.Theme()
	m := a.themeMetrics()
	sa := shadowAlpha(t, 0.05, 0.22)
	ui.Column(c.Key("search-group-"+key)).FillWidth().Radius(m.RadiusControl).
		Background(t.Surface).Border(1, t.Border.Alpha(0.38)).
		Shadow(0, 2, 8, 0, ui.RGBA(0, 0, 0, sa)).
		Children(func() {
			ui.Row(c).FillWidth().MinHeight(42).Padding(0, 14, 0, 12).AlignItems(ui.Center).Gap(10).Children(func() {
				a.renderSettingsGroupIcon(c, icon, true)
				ui.Text(c, title).FontSize(14).FontWeight(600).TextColor(t.Text)
			})
			ui.Box(c).FillWidth().Height(1).Background(t.Border.Alpha(0.35))
			ui.Column(c).FillWidth().Padding(4, 0, 8, 0).Children(body)
		})
}

func (a *clipApp) renderPrivacySubgroup(c *ui.Context, key, title, desc string, expanded *bool, forceExpanded bool, body func()) {
	t := c.Theme()
	if forceExpanded {
		ui.Column(c.Key("privacy-search-sub-"+key)).FillWidth().Children(func() {
			ui.Box(c).FillWidth().Height(1).Background(t.Border.Alpha(0.28))
			ui.Row(c).FillWidth().MinHeight(36).Padding(0, 4).Gap(8).AlignItems(ui.Center).Children(func() {
				ui.Box(c).Size(20, 20).Center().Radius(10).Border(1, t.Border.Alpha(0.75)).
					Background(t.Background.Alpha(0.5)).
					Children(func() {
						ui.Icon(c, iconChevronRight).FontSize(12).TextColor(t.TextMuted).Rotate(90)
					})
				ui.Row(c).AlignItems(ui.Center).Gap(5).Children(func() {
					ui.Text(c, title).FontSize(13).FontWeight(500).TextColor(t.Text).SingleLine()
					if desc != "" {
						a.renderHelpTooltip(c, desc)
					}
				})
			})
			ui.Column(c).FillWidth().Children(body)
		})
		return
	}
	ui.Column(c.Key("privacy-sub-"+key)).FillWidth().Children(func() {
		ui.Box(c).FillWidth().Height(1).Background(t.Border.Alpha(0.28))
		p := ui.CollapsibleBase(c, expanded)
		p.Trigger.FillWidth().MinHeight(38).Padding(0, 4).Gap(8).AlignItems(ui.Center).Label(title).
			Children(func() {
				ui.Box(c).Size(20, 20).Center().Radius(10).Border(1, t.Border.Alpha(0.75)).
					Background(t.Background.Alpha(0.5)).
					Children(func() {
						ui.Icon(c, iconChevronRight).FontSize(12).TextColor(t.TextMuted).Rotate(90 * p.Progress())
					})
				ui.Row(c).AlignItems(ui.Center).Gap(5).Children(func() {
					ui.Text(c, title).FontSize(13).FontWeight(500).TextColor(t.Text).SingleLine()
					if desc != "" {
						a.renderHelpTooltip(c, desc)
					}
				})
			})
		if panel := p.Panel(body); panel.Valid() {
			panel.FillWidth()
		}
	})
}

func (a *clipApp) renderSettingTitle(c *ui.Context, title, desc string) ui.Element {
	t := c.Theme()
	return ui.Row(c).AlignItems(ui.Center).Gap(5).Children(func() {
		ui.Text(c, title).Shrink(1).FontSize(14).FontWeight(500).TextColor(t.Text).SingleLine()
		if desc != "" {
			a.renderHelpTooltip(c, desc)
		}
	})
}

func (a *clipApp) renderHelpTooltip(c *ui.Context, tip string) {
	if tip == "" {
		return
	}
	t := c.Theme()
	badge := ui.Box(c).Size(18, 18).Shrink(0).Center().Radius(9).Role(ui.RoleImage).Description(tip)
	a.attachTooltip(c, badge, tip)
	fg := t.TextMuted
	if badge.Hovered() {
		fg = t.Text
		badge.Background(t.SurfaceHover)
	}
	badge.Children(func() {
		ui.Icon(c, iconHelpCircle).FontSize(13.5).TextColor(fg)
	})
}

func (a *clipApp) renderSettingRow(c *ui.Context, title, desc string, control func()) {
	ui.Row(c).FillWidth().MinHeight(44).Padding(8, 16).Gap(16).AlignItems(ui.Center).Children(func() {
		a.renderSettingTitle(c, title, desc).Grow(1).Shrink(1)
		control()
	})
}

func (a *clipApp) renderSettingActionBtn(c *ui.Context, text, a11y string, onClick func()) {
	t := c.Theme()
	m := a.themeMetrics()
	mo := a.themeMotion()
	if a11y == "" {
		a11y = text
	}
	btn := ui.ButtonBase(c).Height(m.PillHeight).Padding(0, 12).Radius(m.ControlRadius(m.PillHeight)).Label(a11y)
	bg, border := t.Surface, t.Border.Alpha(0.7)
	if btn.Hovered() {
		bg = t.SurfaceHover
		border = t.Border
	}
	btn.Background(bg).Border(1, border).Transition(mo.Color).
		OnClick(onClick).
		Children(func() {
			ui.Text(c, text).FontSize(13).FontWeight(500).TextColor(t.Text)
		})
}

func (a *clipApp) renderSettingIconBtn(c *ui.Context, icon *ui.SVG, a11y, tooltip string, onClick func()) {
	t := c.Theme()
	m := a.themeMetrics()
	mo := a.themeMotion()
	btn := ui.ButtonBase(c).Size(m.PillHeight, m.PillHeight).Radius(m.ControlRadius(m.PillHeight)).Center().Label(a11y)
	if tooltip != "" {
		if tooltip != a11y {
			btn.Description(tooltip)
		}
		a.attachTooltip(c, btn, tooltip)
	}
	fg := t.TextMuted
	if btn.Hovered() {
		fg = t.Text
	}
	btn.Background(surfaceBg(t, btn.Hovered())).Border(1, t.Border.Alpha(0.7)).Transition(mo.Color).
		OnClick(onClick).
		Children(func() {
			ui.Icon(c, icon).FontSize(14.5).TextColor(fg)
		})
}

func (a *clipApp) renderChoiceGroup(c *ui.Context, title string, opts []choiceOption) {
	ui.Column(c).FillWidth().Padding(8, 16).Gap(8).Children(func() {
		a.renderSettingTitle(c, title, "")
		ui.Row(c).FillWidth().Wrap().Gap(8).Children(func() {
			for _, opt := range opts {
				a.renderChoicePill(c, opt.label, opt.a11y, opt.tooltip, opt.active, opt.onClick)
			}
		})
	})
}

// renderChoiceGrid 按固定列数渲染平铺选项组，末行不足时使用透明占位对齐列宽。
func (a *clipApp) renderChoiceGrid(c *ui.Context, title string, cols int, opts []choiceOption) {
	a.renderChoiceGridWithDesc(c, title, "", cols, opts)
}

func (a *clipApp) renderChoiceGridWithDesc(c *ui.Context, title, desc string, cols int, opts []choiceOption) {
	if cols <= 0 {
		a.renderChoiceGroup(c, title, opts)
		return
	}
	ui.Column(c).FillWidth().Padding(8, 16).Gap(8).Children(func() {
		a.renderSettingTitle(c, title, desc)
		ui.Column(c).FillWidth().Gap(8).Children(func() {
			for start := 0; start < len(opts); start += cols {
				end := min(start+cols, len(opts))
				ui.Row(c).FillWidth().Gap(8).Children(func() {
					for _, opt := range opts[start:end] {
						item := opt
						ui.Box(c).Grow(1).Shrink(0).Basis(0).MinWidth(0).Children(func() {
							a.renderChoicePill(c, item.label, item.a11y, item.tooltip, item.active, item.onClick).
								FillWidth().MinWidth(0)
						})
					}
					for empty := end - start; empty < cols; empty++ {
						ui.Box(c).Grow(1).Shrink(0).Basis(0).MinWidth(0).Height(32)
					}
				})
			}
		})
	})
}

func (a *clipApp) renderSwitchRow(c *ui.Context, title, desc string, val *bool, onChanged func(bool)) {
	msgs := locales.In(c.Locale())
	a.renderSettingRow(c, title, desc, func() {
		if a.renderSwitch(c, val, msgs.SettingsSwitchA11y(title)) {
			if onChanged != nil {
				onChanged(*val)
			}
		}
	})
}

func (a *clipApp) renderSwitch(c *ui.Context, val *bool, label string) bool {
	t := c.Theme()
	mo := a.themeMotion()
	sw := ui.SwitchBase(c, val).Size(46, 25).Radius(12.5).Label(label)
	pos := sw.Animate("knob", b2f(*val), mo.SwitchMs)

	offBg := t.Border.Mix(t.Accent, 0.08)
	if t.Dark {
		offBg = t.Text.Alpha(0.18)
	}
	onBg := t.Accent
	if sw.Hovered() {
		onBg = t.AccentHover
	}
	if pos > 0 {
		sw.Background(offBg.Mix(onBg, pos))
	} else {
		sw.Background(offBg)
	}
	sw.Draw(func(p *ui.Painter, r ui.Rect) {
		const inset float32 = 3
		d := r.H - 2*inset
		knob := ui.Rect{X: r.X + inset + pos*(r.W-r.H), Y: r.Y + inset, W: d, H: d}
		p.Shadow(knob, d/2, 0, 1, 3, 0, ui.RGBA(0, 0, 0, 0.16))
		p.Fill(knob, ui.RGB(255, 255, 255), d/2)
	})
	return sw.Changed()
}

func b2f(b bool) float32 {
	if b {
		return 1
	}
	return 0
}

func (a *clipApp) renderChoicePill(c *ui.Context, text, a11yLabel, tooltip string, active bool, onClick func()) ui.Element {
	t := c.Theme()
	m := a.themeMetrics()
	mo := a.themeMotion()
	const h float32 = 32
	pill := ui.ButtonBase(c).Grow(1).Shrink(0).Padding(0, 12).Height(h).Center().Radius(m.ControlRadius(h)).Label(a11yLabel)
	if tooltip != "" {
		pill.Description(tooltip)
		a.attachTooltip(c, pill, tooltip)
	}
	bg, border, fg := t.Surface, t.Border.Alpha(0.65), t.Text
	if active {
		bg = t.Accent
		border = t.Accent
		fg = t.AccentText
	} else if pill.Hovered() {
		bg = t.SurfaceHover
		border = t.Border
	}
	pill.Background(bg).Border(1, border).Transition(mo.Color).
		OnClick(func() {
			onClick()
		}).
		Children(func() {
			w := 500
			if active {
				w = 600
			}
			ui.Text(c, text).FontSize(13).FontWeight(w).TextColor(fg).SingleLine()
		})
	return pill
}

func (a *clipApp) renderNumberStepperRow(c *ui.Context, label string, val *int, minVal, maxVal int, onChange func()) {
	t := c.Theme()
	m := a.themeMetrics()
	ui.Row(c).FillWidth().MinHeight(30).AlignItems(ui.Center).Justify(ui.SpaceBetween).Gap(8).Children(func() {
		ui.Text(c, label).FontSize(12.5).TextColor(t.Text).SingleLine()
		ui.Row(c).Height(28).Radius(m.ControlRadius(28)).Background(t.Background).Border(1, t.Border).
			AlignItems(ui.Center).Children(func() {
			ui.ButtonBase(c).Size(24, 26).Center().Label("-").OnClick(func() {
				if *val > minVal {
					*val--
					onChange()
				}
			}).Children(func() {
				ui.Text(c, "−").FontSize(13).TextColor(t.TextMuted)
			})
			ui.Text(c, strconv.Itoa(*val)).Width(26).TextAlign(ui.Center).
				FontSize(13).FontWeight(500).TextColor(t.Text).SingleLine()
			ui.ButtonBase(c).Size(24, 26).Center().Label("+").OnClick(func() {
				if *val < maxVal {
					*val++
					onChange()
				}
			}).Children(func() {
				ui.Text(c, "+").FontSize(13).TextColor(t.TextMuted)
			})
		})
	})
}

func (a *clipApp) renderHotkeyRecorderRow(c *ui.Context, spec hotkeyRecorderSpec) {
	t := c.Theme()
	m := a.themeMetrics()
	mo := a.themeMotion()
	msgs := locales.In(c.Locale())
	recording := a.hotkeyRec.recording && a.hotkeyRec.target == spec.target

	if recording && a.hotkeyRec.focusPending {
		a.hotkeyRec.focusPending = false
		spec.handle.Focus(c)
	} else if recording && !spec.handle.Focused(c) {
		a.cancelHotkeyRecording()
		recording = false
	}

	desc := spec.desc
	if recording {
		desc = spec.recordingDesc
	}

	a.renderSettingRow(c, spec.title, desc, func() {
		ui.Row(c).AlignItems(ui.Center).Gap(6).Children(func() {
			if recording {
				a.renderSettingIconBtn(c, iconClear, msgs.SettingsHotkeyCancelA11y(), msgs.SettingsHotkeyCancel(), func() {
					a.cancelHotkeyRecording()
				})
			} else if spec.canReset {
				a.renderSettingIconBtn(c, spec.resetIcon, spec.resetA11y, spec.resetTooltip, spec.onReset)
			}

			labelText := spec.current
			if labelText == "" {
				labelText = spec.emptyLabel
			}
			if recording {
				labelText = recordingHotkeyLabel(msgs, a.hotkeyRec.mods)
			}

			recBtn := ui.ButtonBase(c.Key(spec.key)).Bind(spec.handle).
				Height(m.PillHeight).MinWidth(108).Padding(0, 12).Radius(m.ControlRadius(m.PillHeight)).
				Center().Label(spec.recA11y).
				HandleInput(a.handleHotkeyInput)

			bg, border, borderW, fg := t.Surface, t.Border.Alpha(0.7), float32(1), t.Text
			if recording {
				bg = t.Surface.Mix(t.Accent, 0.12)
				border = t.Accent
				borderW = 1.5
				fg = t.Accent
			} else if spec.muted {
				border = t.Border.Alpha(0.45)
				fg = t.TextMuted
				if recBtn.Hovered() {
					bg = t.SurfaceHover
					border = t.Border
				}
			} else if recBtn.Hovered() {
				bg = t.SurfaceHover
				border = t.Border
			}

			recBtn.Background(bg).Border(borderW, border).Transition(mo.Color).
				OnClick(spec.onStart).
				Children(func() {
					ui.Text(c, labelText).FontSize(14).FontWeight(500).TextColor(fg)
				})
		})
	})
}
