package app

import (
	"fmt"
	"log"
	"math"
	"strings"
	"unicode/utf16"

	"mytiez/internal/store"
	"mytiez/locales"

	"github.com/egoist/mygo/ui"
)

func hslToColor(hDeg, s, l float64) ui.Color {
	h := math.Mod(hDeg, 360)
	if h < 0 {
		h += 360
	}
	c := (1 - math.Abs(2*l-1)) * s
	x := c * (1 - math.Abs(math.Mod(h/60, 2)-1))
	m := l - c/2
	var r, g, b float64
	switch {
	case h < 60:
		r, g, b = c, x, 0
	case h < 120:
		r, g, b = x, c, 0
	case h < 180:
		r, g, b = 0, c, x
	case h < 240:
		r, g, b = 0, x, c
	case h < 300:
		r, g, b = x, 0, c
	default:
		r, g, b = c, 0, x
	}
	clampByte := func(v float64) uint8 {
		n := math.Round((v + m) * 255)
		if n < 0 {
			return 0
		}
		if n > 255 {
			return 255
		}
		return uint8(n)
	}
	return ui.RGB(clampByte(r), clampByte(g), clampByte(b))
}

func tagAccentColor(tag string, dark bool) ui.Color {
	var hash int32
	for _, code := range utf16.Encode([]rune(tag)) {
		hash = int32(code) + ((hash << 5) - hash)
	}
	// 连续色相映射，跳过偏浅/刺眼的黄色区间 [38°, 74°)
	const yellowStart, yellowSpan = 38.0, 36.0
	hue := math.Mod(math.Abs(float64(hash)*137.508+float64(hash>>3)), 360.0-yellowSpan)
	if hue >= yellowStart {
		hue += yellowSpan
	}
	lightness := 0.56
	if dark {
		lightness = 0.60
	}
	return hslToColor(hue, 0.76, lightness)
}

func tagChipStyle(t *ui.Theme, tag string, hovered bool) (bg, fg, border ui.Color, shadowAlpha, shadowBlur, shadowY float32) {
	border = tagAccentColor(tag, t.Dark)
	fg = t.Text
	if t.Dark {
		base := ui.RGB(t.Surface.R, t.Surface.G, t.Surface.B)
		if hovered {
			bg = base.Mix(t.Text, 0.14).Alpha(0.75)
			return bg, fg, border, 0.28, 12, 4
		}
		bg = base.Mix(t.Text, 0.07).Alpha(0.65)
		return bg, fg, border, 0.20, 8, 2
	}
	if hovered {
		bg = t.SurfaceHover
		return bg, fg, border, 0.14, 14, 5
	}
	bg = t.Surface.Mix(t.Border, 0.25)
	return bg, fg, border, 0.08, 8, 2
}

func tagChipAppliedStyle(t *ui.Theme, tag string, hovered bool) (bg, fg, border ui.Color, shadowAlpha, shadowBlur, shadowY float32) {
	border = tagAccentColor(tag, t.Dark)
	fg = t.Text
	base := ui.RGB(t.Surface.R, t.Surface.G, t.Surface.B)
	if t.Dark {
		mixRatio := float32(0.32)
		if hovered {
			mixRatio = 0.42
		}
		bg = base.Mix(border, mixRatio)
		return bg, fg, border, 0.26, 10, 3
	}
	mixRatio := float32(0.20)
	if hovered {
		mixRatio = 0.28
	}
	bg = base.Mix(border, mixRatio)
	return bg, fg, border, 0.12, 10, 3
}

type tagState struct {
	editingID    int64
	input        string
	inputHandle  ui.Handle
	focusPending bool
	all          []string
	editingOrder []string
}

func (s *tagState) closeEditor() {
	s.editingID = 0
	s.input = ""
	s.focusPending = false
	s.editingOrder = nil
}

func (a *clipApp) toggleTagEditor(id int64) {
	if a.tags.editingID == id {
		a.tags.closeEditor()
		return
	}
	a.openTagEditor(id)
}

func (a *clipApp) openTagEditor(id int64) {
	if a.tags.editingID != id {
		a.tags.editingID = id
		a.tags.input = ""
		a.tags.editingOrder = append([]string(nil), a.tags.all...)
	}
	a.widePreview.setActiveID(id)
	a.tags.focusPending = true
	a.activatePanelForInput()
}

func (a *clipApp) addTagToItem(item store.ClipItem, raw string) {
	if a.store == nil {
		return
	}
	tag := strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(raw), "#"))
	if tag == "" {
		return
	}
	for _, existing := range item.Tags {
		if existing == tag {
			a.tags.input = ""
			return
		}
	}
	next := append(append([]string{}, item.Tags...), tag)
	if _, err := a.store.UpdateTags(item.ID, next); err != nil {
		log.Printf("update tags: %v", err)
		return
	}
	a.tags.input = ""
	if a.tags.editingID != 0 {
		found := false
		for _, t := range a.tags.editingOrder {
			if t == tag {
				found = true
				break
			}
		}
		if !found {
			a.tags.editingOrder = append(a.tags.editingOrder, tag)
		}
	}
	a.widePreview.invalidateHydrated(item.ID)
	a.reload()
}

func (a *clipApp) removeTagFromItem(item store.ClipItem, target string) {
	if a.store == nil {
		return
	}
	next := make([]string, 0, len(item.Tags))
	for _, existing := range item.Tags {
		if existing != target {
			next = append(next, existing)
		}
	}
	if _, err := a.store.UpdateTags(item.ID, next); err != nil {
		log.Printf("update tags: %v", err)
		return
	}
	a.widePreview.invalidateHydrated(item.ID)
	a.reload()
}

func (a *clipApp) filterByTag(tag string) {
	a.stopSearchTimer()
	target := "#" + tag
	if strings.TrimSpace(a.query) == target {
		a.query = ""
	} else {
		a.query = target
	}
	a.selected = -1
	a.resetScrollToTop()
	a.reload()
	a.scrollListToTop()
}

func (a *clipApp) pickableTagSuggestions(_ store.ClipItem) []string {
	source := a.tags.all
	if len(a.tags.editingOrder) > 0 {
		source = a.tags.editingOrder
	}
	if len(source) == 0 {
		return nil
	}
	limit := min(len(source), 12)
	return append([]string(nil), source[:limit]...)
}

func (a *clipApp) fitOverlayTags(c *ui.Context, t *ui.Theme, tags []string) (visible []string, hidden int) {
	if len(tags) == 0 {
		return nil, 0
	}
	const (
		maxShow      = 3
		maxChipTextW = float32(88)
		chipPadX     = float32(20)
		gapW         = float32(4)
		moreReserveW = float32(34)
	)
	budget := max(140, (a.windowContentWidth(c)-58)*0.55)

	used := float32(0)
	for i, tag := range tags {
		if i >= maxShow {
			break
		}
		tw, _ := c.MeasureText(0, ui.Span{Text: tag, Font: t.Font, Size: 11})
		chipW := min(tw, maxChipTextW) + chipPadX
		need := chipW
		if i > 0 {
			need += gapW
		}
		reserve := float32(0)
		if i+1 < len(tags) {
			reserve = gapW + moreReserveW
		}
		if i > 0 && used+need+reserve > budget {
			break
		}
		used += need
		visible = append(visible, tag)
	}
	return visible, len(tags) - len(visible)
}

func (a *clipApp) renderCardTags(c *ui.Context, t *ui.Theme, item store.ClipItem) {
	a.renderCardTagsWithEditor(c, t, item, true)
}

func (a *clipApp) renderCardTagsWithEditor(c *ui.Context, t *ui.Theme, item store.ClipItem, allowInlineEditor bool) {
	editing := allowInlineEditor && a.tags.editingID == item.ID
	if len(item.Tags) == 0 && !editing {
		return
	}

	if !editing {
		visible, hidden := a.fitOverlayTags(c, t, item.Tags)
		bottomInset := float32(8)
		if a.settings.CompactMode {
			bottomInset = 5
		}
		ui.Row(c).Absolute().Right(10).Bottom(bottomInset).AlignItems(ui.Center).Gap(4).Children(func() {
			for _, tag := range visible {
				tagName := tag
				chip := ui.ButtonBase(c.Key("card-tag-"+tagName)).Padding(3, 10).Radius(radiusPill).Label("#" + tagName)
				a.attachTruncatedTooltip(c, chip, tagName)
				chipBg, chipFg, chipBorder, sAlpha, sBlur, sY := tagChipStyle(t, tagName, chip.Hovered())
				chip.Background(chipBg).Border(1.25, chipBorder).
					Shadow(0, sY, sBlur, 0, ui.RGBA(15, 23, 42, sAlpha)).
					Transition(a.themeMotion().Color).
					OnClick(func() {
						a.filterByTag(tagName)
					}).
					Children(func() {
						ui.Text(c, tagName).MaxWidth(88).FontSize(10.5).FontWeight(600).TextColor(chipFg).SingleLine()
					})
			}
			if hidden > 0 {
				msgs := locales.In(c.Locale())
				moreText := fmt.Sprintf("+%d", hidden)
				moreBg := t.SurfaceHover
				moreBtn := ui.ButtonBase(c).Padding(3, 8).Radius(radiusPill).Label(msgs.TagsExpandAll())
				if moreBtn.Hovered() {
					moreBg = t.SurfacePressed
				}
				moreBtn.Background(moreBg).Border(1, t.Border).
					Shadow(0, 2, 6, 0, ui.RGBA(15, 23, 42, 0.06)).
					OnClick(func() {
						a.toggleTagEditor(item.ID)
					}).
					Children(func() {
						ui.Text(c, moreText).FontSize(10.5).FontWeight(600).TextColor(t.TextMuted).SingleLine()
					})
			}
		})
		return
	}

	a.renderTagEditorInline(c, t, item)
}

func (a *clipApp) renderWidePreviewTags(c *ui.Context, t *ui.Theme, item store.ClipItem) {
	editing := a.tags.editingID == item.ID
	if len(item.Tags) == 0 && !editing {
		return
	}
	m := a.themeMetrics()
	if editing {
		ui.Column(c.Key("wide-preview-tag-editor")).FillWidth().Padding(10, 12).
			Radius(m.RadiusCard).Background(t.Surface).Border(1, t.Accent.Alpha(0.45)).
			Children(func() {
				a.renderTagEditorInline(c, t, item)
			})
		return
	}

	ui.Row(c.Key("wide-preview-tags")).FillWidth().Wrap().AlignItems(ui.Center).Gap(5).Children(func() {
		for _, tag := range item.Tags {
			tagName := tag
			chip := ui.ButtonBase(c.Key("wide-tag-"+tagName)).Padding(3, 10).Radius(radiusPill).Label("#" + tagName)
			a.attachTruncatedTooltip(c, chip, tagName)
			chipBg, chipFg, chipBorder, sAlpha, sBlur, sY := tagChipStyle(t, tagName, chip.Hovered())
			chip.Background(chipBg).Border(1.25, chipBorder).
				Shadow(0, sY, sBlur, 0, ui.RGBA(15, 23, 42, sAlpha)).
				Transition(a.themeMotion().Color).
				OnClick(func() {
					a.filterByTag(tagName)
				}).
				Children(func() {
					ui.Text(c, tagName).MaxWidth(120).FontSize(11).FontWeight(600).TextColor(chipFg).SingleLine()
				})
		}
	})
}

func (a *clipApp) renderTagEditorInline(c *ui.Context, t *ui.Theme, item store.ClipItem) {
	msgs := locales.In(c.Locale())
	existingTags := make(map[string]struct{}, len(item.Tags))
	for _, tag := range item.Tags {
		existingTags[tag] = struct{}{}
	}
	suggestions := a.pickableTagSuggestions(item)
	suggestionSet := make(map[string]struct{}, len(suggestions))
	for _, sug := range suggestions {
		suggestionSet[sug] = struct{}{}
	}
	var extraApplied []string
	for _, tag := range item.Tags {
		if _, shownBelow := suggestionSet[tag]; !shownBelow {
			extraApplied = append(extraApplied, tag)
		}
	}

	ui.Column(c).FillWidth().Padding(5, 0, 0, 0).Gap(6).Children(func() {
		if len(extraApplied) > 0 {
			ui.Row(c).FillWidth().Wrap().AlignItems(ui.Center).Gap(5).Children(func() {
				for _, tag := range extraApplied {
					tagName := tag
					chip := ui.ButtonBase(c).Padding(3, 10).Radius(radiusPill).Label(msgs.TagsRemoveA11y(tagName))
					chipBg, chipFg, chipBorder, sAlpha, sBlur, sY := tagChipStyle(t, tagName, chip.Hovered())
					chip.Background(chipBg).Border(1.25, chipBorder).
						Shadow(0, sY, sBlur, 0, ui.RGBA(15, 23, 42, sAlpha)).
						Transition(a.themeMotion().Color).
						OnClick(func() {
							a.removeTagFromItem(item, tagName)
						}).
						Children(func() {
							ui.Row(c).AlignItems(ui.Center).Gap(4).Children(func() {
								ui.Text(c, "×").FontSize(10.5).FontWeight(700).TextColor(chipFg.Alpha(0.75)).SingleLine()
								ui.Text(c, tagName).FontSize(10.5).FontWeight(600).TextColor(chipFg).SingleLine()
							})
						})
				}
			})
		}

		ui.Row(c).FillWidth().AlignItems(ui.Center).Gap(6).
			ObserveInput(func(ev ui.InputEvent) {
				if ev.Kind == ui.InputPointerDown {
					a.activatePanelForInput()
				}
			}).
			Children(func() {
			m := a.themeMetrics()
			inp := ui.TextInput(c, &a.tags.input).Bind(&a.tags.inputHandle).
				Placeholder(msgs.TagsInputPlaceholder()).
				Grow(1).Height(26).Padding(0, 8).Radius(m.RadiusMicro).
				FontSize(12).Background(t.Background).Border(1, t.Border).Label(msgs.TagsInputLabel())
			if a.tags.focusPending {
				a.tags.focusPending = false
				a.tags.inputHandle.Focus(c)
			}
			if inp.Submitted() {
				a.addTagToItem(item, a.tags.input)
			}

			addBtn := ui.ButtonBase(c).Height(26).Padding(0, 9).Radius(m.RadiusMicro).Label(msgs.TagsAddA11y())
			addBg := t.Accent
			if addBtn.Hovered() {
				addBg = t.AccentHover
			}
			addBtn.Background(addBg).
				OnClick(func() {
					a.addTagToItem(item, a.tags.input)
				}).
				Children(func() {
					ui.Text(c, msgs.TagsAddBtn()).FontSize(11.5).FontWeight(600).TextColor(t.AccentText)
				})

			doneBtn := ui.ButtonBase(c).Height(26).Padding(0, 9).Radius(m.RadiusMicro).Label(msgs.TagsDoneA11y())
			doneBg := t.Surface
			if doneBtn.Hovered() {
				doneBg = t.SurfaceHover
			}
			doneBtn.Background(doneBg).Border(1, t.Border).
				OnClick(func() {
					a.tags.closeEditor()
				}).
				Children(func() {
					ui.Text(c, msgs.TagsDoneBtn()).FontSize(11.5).FontWeight(600).TextColor(t.TextMuted)
				})
		})

		if len(suggestions) > 0 {
			ui.Row(c).FillWidth().Wrap().AlignItems(ui.Center).Gap(5).Children(func() {
				for _, sTag := range suggestions {
					sug := sTag
					_, applied := existingTags[sug]
					a11y := msgs.TagsSelectA11y(sug)
					prefix := "+"
					if applied {
						a11y = msgs.TagsRemoveA11y(sug)
						prefix = "×"
					}
					btn := ui.ButtonBase(c).Padding(3, 10).Radius(radiusPill).Label(a11y)
					var sBg, sFg, sBorder ui.Color
					var sAlpha, sBlur, sY float32
					borderWidth := float32(1)
					fontWeight := 600
					prefixColor := ui.Color{}
					if applied {
						sBg, sFg, sBorder, sAlpha, sBlur, sY = tagChipAppliedStyle(t, sug, btn.Hovered())
						borderWidth = 1.75
						fontWeight = 700
						prefixColor = sBorder
					} else {
						sBg, sFg, sBorder, sAlpha, sBlur, sY = tagChipStyle(t, sug, btn.Hovered())
						sBorder = sBorder.Alpha(0.55)
						prefixColor = sFg.Alpha(0.75)
					}
					btn.Background(sBg).Border(borderWidth, sBorder).
						Shadow(0, sY, sBlur, 0, ui.RGBA(15, 23, 42, sAlpha)).
						Transition(a.themeMotion().Color).
						OnClick(func() {
							if applied {
								a.removeTagFromItem(item, sug)
							} else {
								a.addTagToItem(item, sug)
							}
						}).
						Children(func() {
							ui.Row(c).AlignItems(ui.Center).Gap(4).Children(func() {
								ui.Text(c, prefix).FontSize(10.5).FontWeight(700).TextColor(prefixColor).SingleLine()
								ui.Text(c, sug).FontSize(10.5).FontWeight(fontWeight).TextColor(sFg).SingleLine()
							})
						})
				}
			})
		}
	})
}

func (a *clipApp) renderSearchTagPopover(c *ui.Context, t *ui.Theme) {
	if !a.searchHandle.Focused(c) || a.controlsCollapsed || a.sortMenu.open || strings.TrimSpace(a.query) != "" || len(a.tags.all) == 0 {
		return
	}
	tags := a.tags.all
	if len(tags) > 18 {
		tags = tags[:18]
	}

	popBg := ui.RGB(t.Surface.R, t.Surface.G, t.Surface.B).Alpha(0.88)
	shadowAlpha := float32(0.08)
	if t.Dark {
		shadowAlpha = 0.24
	}

	msgs := locales.In(c.Locale())
	ui.Column(c).Absolute().Left(16).Right(16).Top(90).ZIndex(30).KeepFocus().
		Padding(10, 12, 12, 12).Gap(8).Radius(16).
		Background(popBg).Border(1, t.Border.Alpha(0.55)).
		Shadow(0, 8, 20, 0, ui.RGBA(0, 0, 0, shadowAlpha)).
		Children(func() {
			ui.Text(c, msgs.TagsPopoverTitle()).FontSize(11).FontWeight(700).TextColor(t.TextMuted.Alpha(0.85))
			ui.Row(c).FillWidth().Wrap().AlignItems(ui.Center).Gap(6).Children(func() {
				for _, tag := range tags {
					tagName := tag
					btn := ui.ButtonBase(c).Padding(4, 10).Radius(radiusPill).Label(msgs.TagsFilterA11y(tagName))
					a.attachTruncatedTooltip(c, btn, tagName)
					chipBg, chipFg, chipBorder, sAlpha, sBlur, sY := tagChipStyle(t, tagName, btn.Hovered())
					btn.Background(chipBg).Border(1.25, chipBorder).
						Shadow(0, sY, sBlur, 0, ui.RGBA(15, 23, 42, sAlpha)).
						Transition(a.themeMotion().Color).
						OnClick(func() {
							a.filterByTag(tagName)
						}).
						Children(func() {
							ui.Text(c, tagName).MaxWidth(110).FontSize(11).FontWeight(600).TextColor(chipFg).SingleLine()
						})
				}
			})
		})
}
