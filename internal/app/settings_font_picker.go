package app

import (
	"slices"
	"strings"

	"mytiez/internal/store"
	"mytiez/internal/sys"
	"mytiez/locales"

	"github.com/egoist/mygo/ui"
)

type fontPickerState struct {
	query     string
	fonts     []ui.FontFamily
	localized map[string]string
	loaded    bool
	list      ui.ListState
}

var (
	fontFamiliesFn       = ui.FontFamilies
	localizedFontNamesFn = sys.LocalizedFontNames
)

const defaultUIFont = "Microsoft YaHei UI"

var preferredFontOrderWindows = []string{
	"HarmonyOS Sans SC",
	"PingFang SC",
	"MiSans",
	"Noto Sans SC",
	"Source Han Sans SC",
	"Alibaba PuHuiTi",
	"Sarasa Gothic SC",
	"Segoe UI Variable",
	"Segoe UI",
	"Microsoft YaHei UI",
	"Microsoft YaHei",
	"SimHei",
	"Consolas",
	"JetBrains Mono",
}

var preferredFontOrderDarwin = []string{
	"PingFang SC",
	"PingFang TC",
	"PingFang HK",
	"Hiragino Sans GB",
	"Hiragino Sans",
	"Heiti SC",
	"Songti SC",
	"Kaiti SC",
	"Yuanti SC",
	"SF Pro",
	"SF Pro Text",
	"SF Pro Display",
	"Helvetica Neue",
	"Avenir Next",
	"SF Mono",
	"Menlo",
	"Monaco",
	"HarmonyOS Sans SC",
	"MiSans",
	"Noto Sans SC",
	"Source Han Sans SC",
	"JetBrains Mono",
}

func preferredFontOrderForOS(goos string) []string {
	if goos == "darwin" {
		return preferredFontOrderDarwin
	}
	return preferredFontOrderWindows
}

// ensureSystemFonts 仅在字体选择器首次展开时按需枚举并缓存系统字体，避免启动耗时。
func (a *clipApp) ensureSystemFonts() {
	if a.fontPicker.loaded {
		return
	}
	a.fontPicker.loaded = true
	raw := fontFamiliesFn()
	if len(raw) == 0 {
		return
	}

	preferred := preferredFontOrderForOS(currentOS)
	rank := make(map[string]int, len(preferred))
	for i, name := range preferred {
		rank[strings.ToLower(name)] = i
	}

	filtered := make([]ui.FontFamily, 0, len(raw))
	names := make([]string, 0, len(raw))
	for _, f := range raw {
		name := strings.TrimSpace(f.Name)
		if name == "" || strings.HasPrefix(name, "@") || strings.HasPrefix(name, ".") {
			continue
		}
		f.Name = name
		filtered = append(filtered, f)
		names = append(names, name)
	}

	slices.SortStableFunc(filtered, func(x, y ui.FontFamily) int {
		rx, okX := rank[strings.ToLower(x.Name)]
		ry, okY := rank[strings.ToLower(y.Name)]
		if okX && okY {
			return rx - ry
		}
		if okX {
			return -1
		}
		if okY {
			return 1
		}
		return strings.Compare(strings.ToLower(x.Name), strings.ToLower(y.Name))
	})
	a.fontPicker.fonts = filtered
	if isDarwin() && len(names) > 0 {
		a.cacheLocalizedFontNames(names)
	}
}

func (a *clipApp) cacheLocalizedFontNames(families []string) {
	if len(families) == 0 {
		return
	}
	if a.fontPicker.localized == nil {
		a.fontPicker.localized = make(map[string]string, len(families))
	}
	resolved := localizedFontNamesFn(families)
	for _, fam := range families {
		key := strings.ToLower(fam)
		if loc, ok := resolved[fam]; ok && !strings.EqualFold(loc, fam) {
			a.fontPicker.localized[key] = loc
		} else if _, cached := a.fontPicker.localized[key]; !cached {
			// Cache empty misses too so unlocalized fonts are not re-queried every frame.
			a.fontPicker.localized[key] = ""
		}
	}
}

func (a *clipApp) localizedFontAlias(family string) string {
	family = strings.TrimSpace(family)
	if !isDarwin() || family == "" {
		return ""
	}
	key := strings.ToLower(family)
	if a.fontPicker.localized != nil {
		if loc, ok := a.fontPicker.localized[key]; ok {
			return loc
		}
	}
	if a.fontPicker.loaded {
		return ""
	}
	a.cacheLocalizedFontNames([]string{family})
	return a.fontPicker.localized[key]
}

func (a *clipApp) setFontFamily(family string) {
	a.settings.FontFamily = strings.TrimSpace(family)
	a.invalidateStickers()
	a.persistSettings()
}

func (a *clipApp) renderFontPickerSection(c *ui.Context, msgs locales.Messages) {
	t := c.Theme()
	m := a.themeMetrics()
	mo := a.themeMotion()
	curFont := strings.TrimSpace(a.settings.FontFamily)
	displayLabel := a.fontDisplayLabel(c.Locale(), curFont)
	if displayLabel == "" {
		displayLabel = fmtDefaultFontLabel(msgs)
	}

	ui.Column(c).FillWidth().Padding(8, 16).Gap(8).Children(func() {
		// 触发行：左侧标题 + 右侧胶囊按钮
		ui.Row(c).FillWidth().MinHeight(36).AlignItems(ui.Center).Justify(ui.SpaceBetween).Gap(12).Children(func() {
			a.renderSettingTitle(c, msgs.SettingsFont(), "").Shrink(0)
			trig := ui.ButtonBase(c).Height(m.PillHeight).MaxWidth(210).Padding(0, 12).Radius(m.ControlRadius(m.PillHeight)).
				Justify(ui.SpaceBetween).AlignItems(ui.Center).Gap(8).
				Label(msgs.SettingsFontPickerA11y())
			bg := t.Surface
			border := t.Border.Alpha(0.7)
			if a.expanded.fontPicker {
				bg = t.Accent.Alpha(0.10)
				border = t.Accent.Alpha(0.55)
			} else if trig.Hovered() {
				bg = t.SurfaceHover
				border = t.Border
			}
			trig.Background(bg).Border(1, border).Transition(mo.Color).
				OnClick(func() {
					a.expanded.fontPicker = !a.expanded.fontPicker
					if a.expanded.fontPicker {
						a.ensureSystemFonts()
					}
				}).
				Children(func() {
					ui.Text(c, displayLabel).FontSize(13.5).FontWeight(500).TextColor(t.Text).SingleLine().Shrink(1)
					rot := float32(0)
					if a.expanded.fontPicker {
						rot = 180
					}
					ui.Icon(c, iconChevronDown).FontSize(14).TextColor(t.TextMuted).Shrink(0).Rotate(rot)
				})
		})

		if !a.expanded.fontPicker {
			return
		}
		a.ensureSystemFonts()

		// 展开面板：搜索框 + 可滚动字体预览列表
		ui.Column(c).FillWidth().Padding(10).Gap(8).Radius(m.RadiusGroup).
			Background(t.Surface).Border(1, t.Border.Alpha(0.65)).
			Children(func() {
				ui.Row(c).FillWidth().Gap(6).AlignItems(ui.Center).Children(func() {
					searchWrap := ui.Row(c).Grow(1).Height(30).Padding(0, 8).Gap(6).AlignItems(ui.Center).
						Radius(m.RadiusMicro).Background(t.SurfaceHover).Border(1, t.Border.Alpha(0.65)).
						ObserveInput(func(ev ui.InputEvent) {
							if ev.Kind == ui.InputPointerDown {
								a.activatePanelForInput()
							}
						})
					searchWrap.Children(func() {
						ui.Icon(c, iconSearch).FontSize(13).TextColor(t.TextMuted).Shrink(0)
						inp := ui.TextInputBase(c.Key("font-search"), &a.fontPicker.query).
							Grow(1).FontSize(12.5).TextColor(t.Text).
							Placeholder(msgs.SettingsFontSearch()).Label(msgs.SettingsFontSearch())
						if inp.Changed() {
							a.fontPicker.list = ui.ListState{}
						}
						if inp.Focused() {
							searchWrap.Border(1.5, t.Accent)
						}
						if a.fontPicker.query != "" {
							clr := ui.ButtonBase(c).Size(20, 20).Radius(10).Center().Label(msgs.SearchClear())
							if clr.Hovered() {
								clr.Background(t.SurfacePressed)
							}
							clr.OnClick(func() {
								a.fontPicker.query = ""
								a.fontPicker.list = ui.ListState{}
							}).Children(func() {
								ui.Icon(c, iconClear).FontSize(11).TextColor(t.TextMuted)
							})
						}
					})

					if curFont != "" {
						resetBtn := ui.ButtonBase(c).Height(30).Padding(0, 8).Radius(m.RadiusMicro).Center().
							Label(msgs.SettingsFontReset())
						bg := t.SurfaceHover
						if resetBtn.Hovered() {
							bg = t.SurfacePressed
						}
						resetBtn.Background(bg).Transition(mo.Color).
							OnClick(func() {
								a.setFontFamily("")
							}).
							Children(func() {
								ui.Text(c, msgs.SettingsFontReset()).FontSize(12).FontWeight(500).TextColor(t.TextMuted).SingleLine()
							})
					}
				})

				q := strings.TrimSpace(a.fontPicker.query)
				defaultLabel := fmtDefaultFontLabel(msgs)
				showDefault := q == "" || store.MatchText(defaultLabel+" "+defaultFontSearchAliases(msgs), q)

				type fontPickerRow struct {
					family   string
					label    string
					mono     bool
					selected bool
				}
				rows := make([]fontPickerRow, 0, len(a.fontPicker.fonts)+1)
				if showDefault {
					rows = append(rows, fontPickerRow{
						family:   "",
						label:    defaultLabel,
						selected: curFont == "",
					})
				}
				locale := c.Locale()
				for _, f := range a.fontPicker.fonts {
					if q == "" || store.MatchText(a.fontSearchText(f.Name), q) {
						rows = append(rows, fontPickerRow{
							family:   f.Name,
							label:    a.fontDisplayLabel(locale, f.Name),
							mono:     f.Monospaced,
							selected: strings.EqualFold(curFont, f.Name),
						})
					}
				}

				if len(rows) == 0 {
					ui.Column(c).FillWidth().Height(120).Center().Children(func() {
						ui.Text(c, msgs.SettingsFontEmpty()).FontSize(12.5).TextColor(t.TextMuted)
					})
				} else {
					ui.List(c.Key("font-picker-list"), &a.fontPicker.list, len(rows)).
						FillWidth().Height(184).Gap(2).
						ItemKey(func(i int) any { return rows[i].family }).
						Rows(func(row ui.ListRow) {
							r := rows[row.Index]
							a.renderFontOptionRow(row.Context, r.family, r.label, r.mono, r.selected)
						})
				}
			})
	})
}

func defaultUIFontForOS(goos string) string {
	if goos == "windows" {
		return defaultUIFont
	}
	return ""
}

func fmtDefaultFontLabel(msgs locales.Messages) string {
	if f := defaultUIFontForOS(currentOS); f != "" {
		return msgs.SettingsFontDefault() + " (" + f + ")"
	}
	if isDarwin() {
		return msgs.SettingsFontDefault() + " (" + msgs.SettingsFontSystem() + ")"
	}
	return msgs.SettingsFontDefault()
}

func defaultFontSearchAliases(msgs locales.Messages) string {
	if isDarwin() {
		return msgs.SettingsFontSystem() + " system 系统 預設 默認"
	}
	return ""
}

func isEnglishLocale(locale string) bool {
	l := strings.ToLower(strings.TrimSpace(locale))
	return l == "en" || strings.HasPrefix(l, "en-") || strings.HasPrefix(l, "en_")
}

func (a *clipApp) fontDisplayLabel(locale, family string) string {
	if !isDarwin() || family == "" || isEnglishLocale(locale) {
		return family
	}
	alias := a.localizedFontAlias(family)
	if alias == "" {
		return family
	}
	return alias + " (" + family + ")"
}

func (a *clipApp) fontSearchText(family string) string {
	alias := a.localizedFontAlias(family)
	if alias == "" {
		return family
	}
	return family + " " + alias
}

func (a *clipApp) renderFontOptionRow(c *ui.Context, family, label string, mono, selected bool) {
	t := c.Theme()
	m := a.themeMetrics()
	mo := a.themeMotion()
	btn := ui.ButtonBase(c).FillWidth().Height(32).Padding(0, 10).Radius(m.RadiusMicro).
		Justify(ui.SpaceBetween).AlignItems(ui.Center).Gap(8).Label(label)
	bg := ui.Transparent
	if selected {
		bg = t.Accent.Alpha(0.12)
	} else if btn.Hovered() {
		bg = t.SurfaceHover
	}
	fg := t.Text
	weight := 500
	if selected {
		fg = t.Accent
		weight = 600
	}
	btn.Background(bg).Transition(mo.Color).
		OnClick(func() {
			a.setFontFamily(family)
		}).
		Children(func() {
			txt := ui.Text(c, label).FontSize(13).FontWeight(weight).TextColor(fg).SingleLine().Shrink(1)
			if family != "" {
				txt.Font(family)
			}
			ui.Row(c).Gap(6).AlignItems(ui.Center).Shrink(0).Children(func() {
				if mono {
					ui.Text(c, "Mono").FontSize(10.5).TextColor(t.TextMuted).SingleLine()
				}
				if selected {
					ui.Box(c).Size(7, 7).Radius(3.5).Background(t.Accent)
				}
			})
		})
}
