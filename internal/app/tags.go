package app

import (
	"fmt"
	"log"
	"strings"

	"mytiez/internal/store"
	"mytiez/locales"

	"github.com/egoist/mygo/ui"
)

type tagChipMeta struct {
	cardKey string
	wideKey string
	hashLbl string
}

type tagState struct {
	editingID    int64
	input        string
	inputHandle  ui.Handle
	focusPending bool
	all          []string
	editingOrder []string
	widthFont    string
	widthSize    float32
	widthCache   map[string]float32
	metaCache    map[string]tagChipMeta
}

func (s *tagState) clearRenderCache() {
	s.widthFont = ""
	s.widthSize = 0
	s.widthCache = nil
	s.metaCache = nil
}

func (s *tagState) chipMeta(tag string) tagChipMeta {
	if s.metaCache == nil || len(s.metaCache) >= 256 {
		s.metaCache = make(map[string]tagChipMeta, 32)
	}
	if m, ok := s.metaCache[tag]; ok {
		return m
	}
	m := tagChipMeta{
		cardKey: "card-tag-" + tag,
		wideKey: "wide-tag-" + tag,
		hashLbl: "#" + tag,
	}
	s.metaCache[tag] = m
	return m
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
	updated, err := a.store.UpdateTags(item.ID, next)
	if err != nil {
		log.Printf("update tags: %v", err)
		return
	}
	if snap, ok := a.lanSyncSnapshotForEvent(item.ID); ok {
		a.pushLanSyncItemEvent(snap, "tags", false, updated, "")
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
	updated, err := a.store.UpdateTags(item.ID, next)
	if err != nil {
		log.Printf("update tags: %v", err)
		return
	}
	if snap, ok := a.lanSyncSnapshotForEvent(item.ID); ok {
		a.pushLanSyncItemEvent(snap, "tags", false, updated, "")
	}
	a.widePreview.invalidateHydrated(item.ID)
	a.reload()
}

func (a *clipApp) filterByTag(tag string) {
	a.stopSearchTimer()
	target := "#" + tag
	if strings.TrimSpace(a.search.query) == target {
		a.search.query = ""
	} else {
		a.search.query = target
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

func (a *clipApp) measureTagWidth(c *ui.Context, font string, size float32, tag string) float32 {
	if a.tags.widthFont != font || a.tags.widthSize != size || a.tags.widthCache == nil || len(a.tags.widthCache) >= 256 {
		a.tags.widthFont = font
		a.tags.widthSize = size
		a.tags.widthCache = make(map[string]float32, 32)
	}
	if w, ok := a.tags.widthCache[tag]; ok {
		return w
	}
	tw, _ := c.MeasureText(0, ui.Span{Text: tag, Font: font, Size: size})
	a.tags.widthCache[tag] = tw
	return tw
}

func (a *clipApp) fitOverlayTags(c *ui.Context, t *ui.Theme, tags []string) (visible []string, hidden int) {
	if len(tags) == 0 {
		return nil, 0
	}
	ts := a.themeTags()
	const (
		maxShow      = 3
		maxChipTextW = float32(88)
		moreReserveW = float32(34)
	)
	chipPadX := ts.PadX * 2
	gapW := ts.Gap
	measureSize := max(ts.FontSize, ts.WideFontSize)
	budget := max(140, (a.windowContentWidth(c)-58)*0.55)

	used := float32(0)
	fitCount := 0
	for i, tag := range tags {
		if i >= maxShow {
			break
		}
		tw := a.measureTagWidth(c, t.Font, measureSize, tag)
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
		fitCount++
	}
	return tags[:fitCount], len(tags) - fitCount
}

func (a *clipApp) applyTagChipChrome(el ui.Element, bg, border ui.Color, borderW, shadowAlpha, shadowBlur, shadowY float32) {
	el.Background(bg).Border(borderW, border).Transition(a.themeMotion().Color)
	if shadowAlpha > 0 && shadowBlur > 0 {
		el.Shadow(0, shadowY, shadowBlur, 0, ui.RGBA(15, 23, 42, shadowAlpha))
	}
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
		ts := a.themeTags()
		visible, hidden := a.fitOverlayTags(c, t, item.Tags)
		bottomInset := float32(8)
		if a.settings.CompactMode {
			bottomInset = 5
		}
		ui.Row(c).Absolute().Right(10).Bottom(bottomInset).AlignItems(ui.Center).Gap(ts.Gap).Children(func() {
			for _, tag := range visible {
				tagName := tag
				meta := a.tags.chipMeta(tagName)
				chip := ui.ButtonBase(c.Key(meta.cardKey)).Padding(ts.PadY, ts.PadX).Radius(ts.RadiusFor()).Label(meta.hashLbl)
				chipBg, chipFg, chipBorder, sAlpha, sBlur, sY := ts.Colors(t, tagName, chip.Hovered())
				a.applyTagChipChrome(chip, chipBg, chipBorder, ts.BorderWidth, sAlpha, sBlur, sY)
				chip.OnClick(func() {
					a.filterByTag(tagName)
				}).Children(func() {
					ui.Text(c, tagName).MaxWidth(88).FontSize(ts.FontSize).FontWeight(ts.FontWeight).TextColor(chipFg).SingleLine()
				})
			}
			if hidden > 0 {
				msgs := locales.In(c.Locale())
				moreText := fmt.Sprintf("+%d", hidden)
				moreBg := t.SurfaceHover
				moreBtn := ui.ButtonBase(c).Padding(ts.PadY, max(float32(6), ts.PadX-2)).Radius(ts.RadiusFor()).Label(msgs.TagsExpandAll())
				if moreBtn.Hovered() {
					moreBg = t.SurfacePressed
				}
				moreBtn.Background(moreBg).Border(max(float32(1), ts.BorderWidth-0.25), t.Border)
				if ts.ShadowAlphaLight > 0 || ts.ShadowAlphaDark > 0 {
					moreBtn.Shadow(0, ts.ShadowOffsetY, max(float32(4), ts.ShadowBlur-2), 0, ui.RGBA(15, 23, 42, shadowAlpha(t, ts.ShadowAlphaLight*0.75, ts.ShadowAlphaDark*0.75)))
				}
				moreBtn.OnClick(func() {
					a.toggleTagEditor(item.ID)
				}).Children(func() {
					ui.Text(c, moreText).FontSize(ts.FontSize).FontWeight(ts.FontWeight).TextColor(t.TextMuted).SingleLine()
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

	ts := a.themeTags()
	ui.Row(c.Key("wide-preview-tags")).FillWidth().Wrap().AlignItems(ui.Center).Gap(ts.Gap + 1).Children(func() {
		for _, tag := range item.Tags {
			tagName := tag
			meta := a.tags.chipMeta(tagName)
			chip := ui.ButtonBase(c.Key(meta.wideKey)).Padding(ts.PadY, ts.PadX).Radius(ts.RadiusFor()).Label(meta.hashLbl)
			chipBg, chipFg, chipBorder, sAlpha, sBlur, sY := ts.Colors(t, tagName, chip.Hovered())
			a.applyTagChipChrome(chip, chipBg, chipBorder, ts.BorderWidth, sAlpha, sBlur, sY)
			chip.OnClick(func() {
				a.filterByTag(tagName)
			}).Children(func() {
				ui.Text(c, tagName).MaxWidth(120).FontSize(ts.WideFontSize).FontWeight(ts.FontWeight).TextColor(chipFg).SingleLine()
			})
		}
	})
}

func (a *clipApp) renderTagEditorInline(c *ui.Context, t *ui.Theme, item store.ClipItem) {
	msgs := locales.In(c.Locale())
	ts := a.themeTags()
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
			ui.Row(c).FillWidth().Wrap().AlignItems(ui.Center).Gap(ts.Gap + 1).Children(func() {
				for _, tag := range extraApplied {
					tagName := tag
					chip := ui.ButtonBase(c).Padding(ts.PadY, ts.PadX).Radius(ts.RadiusFor()).Label(msgs.TagsRemoveA11y(tagName))
					chipBg, chipFg, chipBorder, sAlpha, sBlur, sY := ts.Colors(t, tagName, chip.Hovered())
					a.applyTagChipChrome(chip, chipBg, chipBorder, ts.BorderWidth, sAlpha, sBlur, sY)
					chip.OnClick(func() {
						a.removeTagFromItem(item, tagName)
					}).Children(func() {
						ui.Row(c).AlignItems(ui.Center).Gap(4).Children(func() {
							ui.Text(c, "×").FontSize(ts.FontSize).FontWeight(ts.AppliedFontWeight).TextColor(chipFg.Alpha(0.75)).SingleLine()
							ui.Text(c, tagName).FontSize(ts.FontSize).FontWeight(ts.FontWeight).TextColor(chipFg).SingleLine()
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
			ui.Row(c).FillWidth().Wrap().AlignItems(ui.Center).Gap(ts.Gap + 1).Children(func() {
				for _, sTag := range suggestions {
					sug := sTag
					_, applied := existingTags[sug]
					a11y := msgs.TagsSelectA11y(sug)
					prefix := "+"
					if applied {
						a11y = msgs.TagsRemoveA11y(sug)
						prefix = "×"
					}
					btn := ui.ButtonBase(c).Padding(ts.PadY, ts.PadX).Radius(ts.RadiusFor()).Label(a11y)
					var sBg, sFg, sBorder ui.Color
					var sAlpha, sBlur, sY float32
					borderWidth := max(float32(1), ts.BorderWidth-0.25)
					fontWeight := ts.FontWeight
					prefixColor := ui.Color{}
					if applied {
						sBg, sFg, sBorder, sAlpha, sBlur, sY = ts.AppliedColors(t, sug, btn.Hovered())
						borderWidth = ts.AppliedBorderWidth
						fontWeight = ts.AppliedFontWeight
						prefixColor = sBorder
					} else {
						sBg, sFg, sBorder, sAlpha, sBlur, sY = ts.Colors(t, sug, btn.Hovered())
						sBorder = sBorder.Alpha(ts.SuggestionBorderAlpha)
						prefixColor = sFg.Alpha(0.75)
					}
					a.applyTagChipChrome(btn, sBg, sBorder, borderWidth, sAlpha, sBlur, sY)
					btn.OnClick(func() {
						if applied {
							a.removeTagFromItem(item, sug)
						} else {
							a.addTagToItem(item, sug)
						}
					}).Children(func() {
						ui.Row(c).AlignItems(ui.Center).Gap(4).Children(func() {
							ui.Text(c, prefix).FontSize(ts.FontSize).FontWeight(ts.AppliedFontWeight).TextColor(prefixColor).SingleLine()
							ui.Text(c, sug).FontSize(ts.FontSize).FontWeight(fontWeight).TextColor(sFg).SingleLine()
						})
					})
				}
			})
		}
	})
}

func (a *clipApp) renderSearchTagPopover(c *ui.Context, t *ui.Theme) {
	if !a.search.handle.Focused(c) || a.scrollUI.controlsCollapsed || a.sortMenu.open || strings.TrimSpace(a.search.query) != "" || len(a.tags.all) == 0 {
		return
	}
	tags := a.tags.all
	if len(tags) > 18 {
		tags = tags[:18]
	}

	ts := a.themeTags()
	m := a.themeMetrics()
	popBg := a.floatingSurface(c, t)
	if !a.usingVibrancy(c) {
		popBg = ui.RGB(popBg.R, popBg.G, popBg.B).Alpha(0.88)
	}
	sa := shadowAlpha(t, 0.08, 0.24)

	msgs := locales.In(c.Locale())
	ui.Column(c).Absolute().Left(16).Right(16).Top(90).ZIndex(30).KeepFocus().
		Padding(10, 12, 12, 12).Gap(8).Radius(m.RadiusControl).
		Background(popBg).Border(1, t.Border.Alpha(0.55)).
		Shadow(0, 8, 20, 0, ui.RGBA(0, 0, 0, sa)).
		Children(func() {
			ui.Text(c, msgs.TagsPopoverTitle()).FontSize(11).FontWeight(700).TextColor(t.TextMuted.Alpha(0.85))
			ui.Row(c).FillWidth().Wrap().AlignItems(ui.Center).Gap(ts.Gap + 2).Children(func() {
				for _, tag := range tags {
					tagName := tag
					btn := ui.ButtonBase(c).Padding(ts.PadY+1, ts.PadX).Radius(ts.RadiusFor()).Label(msgs.TagsFilterA11y(tagName))
					chipBg, chipFg, chipBorder, sAlpha, sBlur, sY := ts.Colors(t, tagName, btn.Hovered())
					a.applyTagChipChrome(btn, chipBg, chipBorder, ts.BorderWidth, sAlpha, sBlur, sY)
					btn.OnClick(func() {
						a.filterByTag(tagName)
					}).Children(func() {
						ui.Text(c, tagName).MaxWidth(110).FontSize(ts.WideFontSize).FontWeight(ts.FontWeight).TextColor(chipFg).SingleLine()
					})
				}
			})
		})
}
