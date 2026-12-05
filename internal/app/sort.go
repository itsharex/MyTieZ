package app

import (
	"mytiez/internal/store"
	"mytiez/locales"

	"github.com/egoist/mygo/ui"
)

type sortMenuState struct {
	open bool
}

type sortOption struct {
	mode  store.SortMode
	label string
}

func sortOptions(msgs locales.Messages) []sortOption {
	return []sortOption{
		{mode: store.SortActivity, label: msgs.SortModeActivity()},
		{mode: store.SortCreated, label: msgs.SortModeCreated()},
		{mode: store.SortLastUsed, label: msgs.SortModeLastUsed()},
		{mode: store.SortUsage, label: msgs.SortModeUsage()},
	}
}

func sortModeLabel(msgs locales.Messages, mode store.SortMode) string {
	switch store.NormalizeSortMode(string(mode)) {
	case store.SortCreated:
		return msgs.SortModeCreated()
	case store.SortLastUsed:
		return msgs.SortModeLastUsed()
	case store.SortUsage:
		return msgs.SortModeUsage()
	default:
		return msgs.SortModeActivity()
	}
}

func (a *clipApp) closeSortMenu() {
	a.sortMenu.open = false
}

func (a *clipApp) setSortMode(mode store.SortMode) {
	mode = store.NormalizeSortMode(string(mode))
	a.sortMenu.open = false
	if a.settings.SortMode == mode {
		return
	}
	a.settings.SortMode = mode
	a.selected = -1
	a.resetScrollPosition()
	a.persistSettings()
	a.reload()
	a.scrollListToTop()
}

func (a *clipApp) handleSortMenuScrollDismiss(ev ui.InputEvent) bool {
	if ev.Kind == ui.InputScroll && (ev.DX != 0 || ev.DY != 0) && a.sortMenu.open {
		a.sortMenu.open = false
		return true
	}
	return false
}

func (a *clipApp) sortPopoverPanelStyle(c *ui.Context, t *ui.Theme, maxW float32) func(panel ui.Element) {
	bg := a.floatingSurface(c, t)
	sa := shadowAlpha(t, 0.14, 0.36)
	return func(panel ui.Element) {
		panel.MinWidth(96).MaxWidth(maxW).
			Padding(4).Radius(a.themeMetrics().RadiusGroup).
			Background(bg).Border(1, t.Border).
			NoShadow().Shadow(0, 6, 18, 0, ui.RGBA(0, 0, 0, sa)).
			HandleInput(a.handleSortMenuScrollDismiss)
	}
}

func styleSortMenuItem(it *ui.MenuItem, title string, selected bool, t *ui.Theme) *ui.MenuItem {
	return it.Content(func(mc ui.MenuItemContent) {
		fg := mc.Text
		weight := 400
		if selected {
			weight = 600
			if !mc.Highlighted {
				fg = t.Accent
			}
		}
		ui.Row(mc.Context).FillWidth().AlignItems(ui.Center).Gap(10).Children(func() {
			ui.Text(mc.Context, title).
				Grow(1).
				FontSize(fileMenuTitleFontSize).
				FontWeight(weight).
				TextColor(fg).
				SingleLine()
			ui.Box(mc.Context).Size(12, 12).Center().Shrink(0).Children(func() {
				if selected {
					ui.Icon(mc.Context, iconCheck).FontSize(12).TextColor(fg)
				}
			})
		})
	})
}

func (a *clipApp) renderSearchSortButton(c *ui.Context, t *ui.Theme, msgs locales.Messages) {
	m := a.themeMetrics()
	mo := a.themeMotion()
	activeMode := store.NormalizeSortMode(string(a.settings.SortMode))
	activeLabel := sortModeLabel(msgs, activeMode)
	btnLabel := msgs.SortButtonLabel(activeLabel)
	customSort := activeMode != store.SortActivity

	btn := ui.ButtonBase(c.Key("search-sort-btn")).
		Size(26, 26).Center().Radius(m.RadiusMicro).
		Label(btnLabel)
	a.attachTooltip(c, btn, btnLabel)

	bg := ui.Transparent
	fg := t.TextMuted
	if customSort {
		fg = t.Accent
	}
	if a.sortMenu.open || btn.Hovered() {
		bg = t.Accent.Alpha(0.12)
		if !customSort {
			fg = t.Text
		}
	}
	if btn.Pressed() {
		btn.AnimatePose(ui.Pose{Scale: 0.92}, ui.Snappy)
	} else {
		btn.AnimatePose(ui.Pose{}, ui.Snappy)
	}

	maxW := min(float32(200), a.windowContentWidth(c)-48)
	btn.Background(bg).Transition(mo.Color).
		Children(func() {
			ui.Icon(c, iconArrowUpDown).FontSize(14).TextColor(fg)
		}).
		PopoverMenuButton(func(m *ui.Menu) {
			m.MaxWidth(maxW)
			for _, opt := range sortOptions(msgs) {
				selected := opt.mode == activeMode
				it := m.Item(opt.label).ID("sort-menu:" + string(opt.mode))
				if styleSortMenuItem(it, opt.label, selected, t).Chosen() {
					a.setSortMode(opt.mode)
				}
			}
		}, ui.PopoverMenuButtonOptions{
			At:    ui.AnchorBottomEnd,
			Self:  ui.AnchorTopEnd,
			Open:  &a.sortMenu.open,
			Panel: a.sortPopoverPanelStyle(c, t, maxW),
			Item:  a.cardPopoverItemStyle,
		})
}
