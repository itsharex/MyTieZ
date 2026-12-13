package app

import (
	"log"
	"path/filepath"
	"strings"
	"time"
	"unicode/utf8"

	"mytiez/internal/store"
	"mytiez/internal/theme"
	"mytiez/locales"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/transfer"
	"github.com/egoist/mygo/ui"
)

const (
	searchRevealThreshold float32 = 16
	wheelDeltaMin         float32 = 6
	hideScrollOffset      float32 = 4
	atTopEpsilon          float32 = 12
	topSettleDuration             = 72 * time.Millisecond
)

func (a *clipApp) styleHeaderChromeBtn(c *ui.Context, btn ui.Element, active, danger bool) ui.Color {
	t := c.Theme()
	mo := a.themeMotion()
	cs := a.compiledTheme(t)
	bg, border := cs.ChromeRestColors()
	fg := t.Text
	hovered := btn.Hovered()
	solidBorder := active
	if active {
		bg = t.Accent
		border = t.Accent
		fg = t.AccentText
		if hovered {
			bg = t.AccentHover
			border = t.AccentHover
		}
	} else if hovered {
		if danger {
			bg = t.Surface.Mix(t.Danger, 0.14)
			border = t.Danger
			fg = t.Danger
			solidBorder = true
		} else {
			bg, border = cs.ChromeHoverColors()
		}
	}
	if btn.Pressed() {
		btn.AnimatePose(ui.Pose{Scale: 0.92}, ui.Snappy)
	} else {
		btn.AnimatePose(ui.Pose{}, ui.Snappy)
	}
	sa := shadowAlpha(t, 0.06, 0.22)
	btn.Background(bg).
		Shadow(0, 1, 3, 0, ui.RGBA(0, 0, 0, sa)).
		Transition(mo.Color)
	cs.ApplyChromeDecorations(btn, cs.ChromeBorderWidth(), border, active, hovered, solidBorder)
	return fg
}

func (a *clipApp) renderHeaderIconBtn(c *ui.Context, icon *ui.SVG, label string, active, danger bool, onClick func()) ui.Element {
	m := a.themeMetrics()
	btn := ui.ButtonBase(c).Size(m.HeaderBtnSize, m.HeaderBtnSize).Center().Radius(m.HeaderBtnRadius).Label(label)
	a.attachTooltip(c, btn, label)
	fg := a.styleHeaderChromeBtn(c, btn, active, danger)
	btn.OnClick(onClick).
		Children(func() { ui.Icon(c, icon).FontSize(16).TextColor(fg) })
	return btn
}

func (a *clipApp) renderWindowActionButtons(c *ui.Context) {
	msgs := locales.In(c.Locale())
	a.renderHeaderIconBtn(c, iconPin, msgs.HeaderPin(), a.panelWin.pinned, false, func() {
		a.toggleWindowPin()
	})
	a.renderHeaderIconBtn(c, iconClear, msgs.HeaderHide(), false, true, func() {
		a.hidePanel()
	})
}

type historyListUIState struct {
	list   ui.ListState
	handle ui.Handle
	scroll ui.ScrollState
}

type scrollRevealState struct {
	controlsCollapsed bool
	atTop             bool
	topReachedAt      time.Time
	upScrollAccum     float32
	listResetPending  bool
	snapNextFrame     bool
}

type confirmDialogState struct {
	clearUnpinned bool
	clearAll      bool
	resetSettings bool
	lanOverwrite  bool
	clear         clearDialogState
}

func (s *confirmDialogState) anyOpen() bool {
	return s.clearUnpinned || s.clearAll || s.resetSettings || s.lanOverwrite
}

func (s *confirmDialogState) closeAll() {
	*s = confirmDialogState{}
}

func (a *clipApp) hasBlockingModal() bool {
	return a.confirm.anyOpen() || a.backup.open || a.textEditor.open
}

func (a *clipApp) view(c *ui.Context) {
	c.SetZoom(a.effectiveUIScale(c))
	a.cardMenu.contextSeenID = 0
	defer func() {
		a.cardMenu.contextOpenID = a.cardMenu.contextSeenID
		a.cardMenu.closeContext = false
	}()
	if a.scrollUI.snapNextFrame {
		c.DisableAnimations()
		a.scrollUI.snapNextFrame = false
	}
	c.SetTheme(a.resolveTheme(c))
	t := c.Theme()
	cs := a.compiledTheme(t)
	c.Root().Background(a.rootBackground(c, t)).HandleInput(a.handleCardMenuScrollDismiss)
	if !a.settings.DisableEffects && cs.HasGround() {
		c.Root().Draw(func(p *ui.Painter, r ui.Rect) {
			cs.PaintGround(p, r)
		})
	}

	ui.Box(c.Key("app-pages")).Fill().Clip().Children(func() {
		if a.settingsPage.open {
			if !a.hotkeyRec.recording && !a.hasBlockingModal() {
				if c.Shortcut(ui.Ctrl, ui.KeyF) {
					a.openSettingsSearch()
				} else if c.Shortcut(0, ui.KeyEscape) {
					if a.lanSync.editAliasPeerID != "" {
						a.cancelPeerAliasEdit()
					} else if a.settingsSearch.query != "" {
						a.clearSettingsSearch()
					} else if a.settingsSearch.open {
						a.closeSettingsSearch()
					} else {
						a.closeSettings()
					}
				}
			}
		}
		if a.settingsPage.open {
			a.settingsView(c)
		} else {
			a.mainView(c)
		}
		if !a.settings.DisableEffects && cs.HasOverlay() {
			ui.Box(c.Key("theme-overlay")).Absolute().Top(0).Right(0).Bottom(0).Left(0).PassThrough().Draw(func(p *ui.Painter, r ui.Rect) {
				cs.PaintOverlay(p, r)
			})
		}
	})

	msgs := locales.In(c.Locale())
	a.renderClearHistoryDialog(c)
	switch ui.AlertDialogWith(c, &a.confirm.clearAll, msgs.ConfirmClearAllTitle(), msgs.ConfirmClearAllMsg(),
		ui.AlertButton{Label: msgs.DialogCancel()},
		ui.AlertButton{Label: msgs.SettingsClearAllConfirm(), Destructive: true},
	) {
	case 1:
		a.clearAll()
	}
	switch ui.AlertDialogWith(c, &a.confirm.resetSettings, msgs.ConfirmResetSettingsTitle(), msgs.ConfirmResetSettingsMsg(),
		ui.AlertButton{Label: msgs.DialogCancel()},
		ui.AlertButton{Label: msgs.SettingsResetAllConfirm(), Destructive: true},
	) {
	case 1:
		a.resetSettings()
	}
	if snap := a.lanSync.pendingSnap; snap != nil {
		originName := a.lanOriginDisplayName(snap.OriginDeviceID, snap.OriginName)
		switch ui.AlertDialogWith(c, &a.confirm.lanOverwrite, msgs.LanSnapConfirmOverwriteTitle(), msgs.LanSnapConfirmOverwriteMsg(originName, snap.ItemCount),
			ui.AlertButton{Label: msgs.DialogCancel()},
			ui.AlertButton{Label: msgs.LanSnapOverwrite(), Destructive: true},
		) {
		case 1:
			a.applyPendingLanSnapshot(true)
		}
	} else {
		a.confirm.lanOverwrite = false
	}
	a.renderTextEditorDialog(c)
	a.flushPendingToast(c)
}

func (a *clipApp) mainView(c *ui.Context) {
	t := c.Theme()
	m := a.themeMetrics()
	mo := a.themeMotion()
	var enterPressed bool
	if !a.hasBlockingModal() && !a.hasOpenFileMenu() && !a.sortMenu.open && !a.lanSync.menuOpen {
		if a.tags.editingID != 0 && c.Shortcut(0, ui.KeyEscape) {
			a.tags.closeEditor()
		} else if a.multiSelect.active && c.Shortcut(0, ui.KeyEscape) {
			a.exitMultiSelect()
		} else if a.search.query != "" && c.Shortcut(0, ui.KeyEscape) {
			a.clearSearch(c)
		} else if a.selected >= 0 && c.Shortcut(0, ui.KeyEscape) {
			a.selected = -1
		} else if c.Shortcut(0, ui.KeyEscape) && a.panel != nil {
			a.hidePanel()
		}
		if c.Shortcut(ui.Ctrl, ui.KeyF) {
			a.scrollUI.controlsCollapsed = false
			a.scrollUI.upScrollAccum = 0
			if a.noActivate.active {
				a.onSearchBoxPointerDown()
			} else {
				a.search.handle.Focus(c)
			}
		}
		if c.Shortcut(0, ui.KeyDown) {
			a.moveSelection(1)
		}
		if c.Shortcut(0, ui.KeyUp) {
			a.moveSelection(-1)
		}
		enterPressed = c.Shortcut(0, ui.KeyEnter)
	}

	msgs := locales.In(c.Locale())
	page := ui.Column(c.Key("main-page")).Fill()
	a.updateControlsCollapse(c)
	targetCtrl := float32(1)
	if a.scrollUI.controlsCollapsed {
		targetCtrl = 0
	}
	p := page.Animate("controls-open", targetCtrl, 180*time.Millisecond)
	page.Children(func() {
		// 顶部标题栏（常驻固定；搜索栏展开时收紧下边距，收起时保持 10px 平衡高度）
		ui.Column(c).Padding(8, 16, 10-5*p, 16).Children(func() {
			ui.Row(c).Height(m.HeaderBtnSize).AlignItems(ui.Center).Gap(5).DragWindow().Children(func() {
				ui.Text(c, "MyTieZ").FontSize(18).Bold().TextColor(t.Text)
				ui.Box(c).Grow(1)

				a.renderHeaderIconBtn(c, iconPin, msgs.HeaderPin(), a.panelWin.pinned, false, func() {
					a.toggleWindowPin()
				})
				a.renderHeaderLanSyncMenuBtn(c, msgs)
				a.renderHeaderIconBtn(c, iconTrash, msgs.HeaderClearUnpinned(), false, false, func() {
					a.openClearModal()
				})
				a.renderHeaderIconBtn(c, iconSettings, msgs.HeaderSettings(), false, false, func() {
					a.closeFileMenus()
					a.closeTextEditor()
					a.settingsPage.open = true
					a.stopKeyRouting()
				})
				a.renderHeaderIconBtn(c, iconClear, msgs.HeaderHide(), false, true, func() {
					a.hidePanel()
				})
			})
		})

		// 搜索框与分类筛选栏（离开顶部时收起，滚回最顶部再向上滚展开）
		ctrlWrap := ui.Column(c.Key("header-controls")).FillWidth()
		if p < 1 {
			controlsFullHeight := 2 + (m.SearchBoxHeight + 2) + 8 + m.FilterPillHeight + 8
			ctrlWrap.ClipY().Height(p * controlsFullHeight).Opacity(p)
		}
		if p > 0 {
			ctrlWrap.Padding(2, 16, 8, 16).Gap(8).Children(func() {
				cs := a.compiledTheme(t)
				searchFocused := (!a.noActivate.active && a.search.handle.Focused(c)) || (a.noActivate.active && a.noActivate.routedSearch)
				searchBg, searchBorder := cs.ChromeSearchColors(searchFocused)
				searchBox := ui.Row(c).Height(m.SearchBoxHeight).Padding(0, 9, 0, 12).Gap(6).AlignItems(ui.Center).Radius(m.SearchRadius()).
					Background(searchBg).Transition(mo.Color).
					Children(func() {
						ui.Row(c).Grow(1).AlignItems(ui.Center).Gap(8).
							ObserveInput(func(ev ui.InputEvent) {
								if ev.Kind == ui.InputPointerDown {
									a.onSearchBoxPointerDown()
								}
							}).
							Children(func() {
								ui.Icon(c, iconSearch).FontSize(18).TextColor(t.TextMuted)
								searchIn := ui.TextInputBase(c, &a.search.query).Bind(&a.search.handle).
									Grow(1).FontSize(14).FontWeight(500).
									Placeholder(msgs.SearchPlaceholder()).Label(msgs.SearchLabel())
								if a.noActivate.routedCaret {
									a.noActivate.routedCaret = false
									n := utf8.RuneCountInString(a.search.query)
									searchIn.SetTextSelection(n, n)
								}
								if searchIn.Changed() && !searchIn.Composing() {
									a.scheduleSearchReload()
								}
							})
						if a.search.query != "" {
							ui.ButtonBase(c).Size(24, 24).Center().Radius(m.RadiusMicro).Label(msgs.SearchClear()).OnClick(func() {
								a.clearSearch(c)
							}).Children(func() {
								ui.Icon(c, iconClear).FontSize(16).TextColor(t.TextMuted)
							})
						}
						a.renderSearchSortButton(c, t, msgs)
					})
				cs.ApplyChromeDecorations(searchBox, cs.ChromeBorderWidth(), searchBorder, searchFocused, false, searchFocused)

				ui.ScrollHorizontal(c).FillWidth().Scrollbars(false).Children(func() {
					tabLabels := [6]string{
						msgs.TabText(),
						msgs.TabImage(),
						msgs.TabFile(),
						msgs.TabURL(),
						msgs.TabCode(),
						msgs.TabRichText(),
					}
					ui.Row(c).Gap(6).AlignItems(ui.Center).Children(func() {
						for i, label := range tabLabels {
							tabIdx := i + 1
							active := a.filterIdx == tabIdx
							tab := ui.ButtonBase(c).Height(m.FilterPillHeight).Padding(0, 9).Radius(m.FilterRadius()).Label(label)
							tabHovered := tab.Hovered()
							tabBg, tabBorder := cs.ChromeRestColors()
							tabText := t.TextMuted
							tabWeight := 400
							if active {
								tabBg = t.Accent
								tabBorder = t.Accent
								tabText = t.AccentText
								tabWeight = 500
							} else if tabHovered {
								tabBg, tabBorder = cs.ChromeHoverColors()
								tabText = t.Text
							}
							tab.Background(tabBg).Transition(mo.Color).
								OnClick(func() {
									if a.filterIdx == tabIdx {
										a.filterIdx = 0
									} else {
										a.filterIdx = tabIdx
									}
									a.onTabChanged()
								}).
								Children(func() {
									ui.Text(c, label).FontSize(12).FontWeight(tabWeight).TextColor(tabText).SingleLine()
								})
							cs.ApplyChromeDecorations(tab, cs.ChromeBorderWidth(), tabBorder, active, tabHovered, active)
						}
					})
				})
			})
		}

		ui.Divider(c)

		// 中部虚拟列表（直接铺满到底，无常驻底栏）
		a.consumePendingListReset()
		// Snapshot a.items for this frame so in-row actions (e.g. untagging under a #tag filter or deleting)
		// that call reload() mid-pass cannot shrink the slice before ui.List finishes iterating.
		items := a.items
		pinnedCount := 0
		for pinnedCount < len(items) && items[pinnedCount].Pinned {
			pinnedCount++
		}
		a.listUI.list.Selected = nil
		a.listUI.list.KeepOffset = true
		a.listUI.list.MoveAnimation = mo.ListMove
		a.listUI.list.Reorder = nil
		a.listUI.list.Key = func(i int) any { return items[i].ID }
		a.listUI.list.Label = func(i int) string {
			it := items[i]
			if store.HasSensitiveTag(it.Tags) && !a.sensitive.isRevealed(it.ID) {
				return msgs.CardSensitiveHidden()
			}
			return it.Preview
		}

		wideMode := a.isWideLayout(c)
		winW := a.windowContentWidth(c)
		listPaneW := a.effectiveListPaneWidth(c, wideMode)

		if wideMode {
			a.widePreview.ensureListWidth()
			previewPaneW := max(widePreviewMinWidth, winW-listPaneW)
			ui.Split(c.Key("wide-split"), &a.widePreview.listWidth,
				func() {
					a.renderHistoryListPane(c, t, msgs, items, pinnedCount, enterPressed, true, listPaneW)
				},
				func() {
					a.renderWidePreviewPane(c, items, previewPaneW)
				},
			).SplitLimits(ui.SplitLimits{
				FirstMin:  wideListMinWidth,
				FirstMax:  wideListMaxWidth,
				SecondMin: widePreviewMinWidth,
			}).SplitReset(wideListDefaultWidth).Grow(1)
		} else {
			a.renderHistoryListPane(c, t, msgs, items, pinnedCount, enterPressed, false, listPaneW)
		}

		a.renderSearchTagPopover(c, t)
	})
}

type cardOverflowKey struct {
	itemID    int64
	hash      string
	textSig   uint64
	textLen   int
	contentW  int32
	font      string
	bodySize  float32
	spanCount int
	rich      bool
	masked    bool
}

type maskedTextKey struct {
	itemID          int64
	hash            string
	textSig         uint64
	textLen         int
	prefix          int
	suffix          int
	maskEmailDomain bool
}

type compactTextKey struct {
	itemID  int64
	hash    string
	textSig uint64
	textLen int
	masked  bool
}

type compactSpansKey struct {
	itemID    int64
	hash      string
	textSig   uint64
	spanCount int
}

type thumbSyncSignature struct {
	valid        bool
	itemsLen     int
	firstVisible int
	lastVisible  int
	visFirst     int
	visLast      int
	firstID      int64
	lastID       int64
	loadedRev    uint64
	revealedVer  uint64
	thumbsMutGen uint64
}

const (
	maxCardOverflowCacheEntries     = 256
	maxCardTextCacheEntries         = 256
	maxCardCompactSpansCacheEntries = 128
)

type relTimeKey struct {
	locale string
	unit   uint8 // 0=justNow, 1=min, 2=hour, 3=day
	value  int
}

type cardRenderCacheState struct {
	overflow          map[cardOverflowKey]bool
	maskedText        map[maskedTextKey]string
	compactText       map[compactTextKey]string
	compactSpansTheme richSpanThemeKey
	compactSpans      map[compactSpansKey][]ui.Span
	relTime           map[relTimeKey]string
	thumbSync         thumbSyncSignature
	frame             cardFrameStyle
}

func (s *cardRenderCacheState) clear() {
	s.overflow = nil
	s.maskedText = nil
	s.compactText = nil
	s.compactSpansTheme = richSpanThemeKey{}
	s.compactSpans = nil
	s.relTime = nil
	s.thumbSync = thumbSyncSignature{}
	s.frame = cardFrameStyle{}
}

func fnv64aString(s string) uint64 {
	const (
		offset64 = 14695981039346656037
		prime64  = 1099511628211
	)
	var h uint64 = offset64
	for i := 0; i < len(s); i++ {
		h ^= uint64(s[i])
		h *= prime64
	}
	return h
}

func fnv64aSpans(spans []ui.Span) uint64 {
	const (
		offset64 = 14695981039346656037
		prime64  = 1099511628211
	)
	var h uint64 = offset64
	for _, sp := range spans {
		for i := 0; i < len(sp.Text); i++ {
			h ^= uint64(sp.Text[i])
			h *= prime64
		}
		h ^= 0xff
		h *= prime64
	}
	return h
}

func hasMultipleNonEmptyPaths(files []string) bool {
	count := 0
	for _, p := range files {
		if p != "" {
			count++
			if count > 1 {
				return true
			}
		}
	}
	return false
}

type cardFrameStyle struct {
	theme    *ui.Theme
	compiled *theme.CompiledStyle
	metrics  theme.Metrics
	motion   theme.Motion
	actions  theme.CardActionStyle
	msgs     locales.Messages
	locale   string
	contentW float32
	frameNow time.Time
}

func (a *clipApp) renderHistoryListPane(c *ui.Context, t *ui.Theme, msgs locales.Messages, items []store.ClipItem, pinnedCount int, enterPressed, wideMode bool, paneWidth float32) {
	m := a.themeMetrics()
	a.renderCache.frame = cardFrameStyle{
		theme:    t,
		compiled: a.compiledTheme(t),
		metrics:  m,
		motion:   a.themeMotion(),
		actions:  a.themeCardActions(),
		msgs:     msgs,
		locale:   c.Locale(),
		contentW: a.cardContentWidthForMetrics(paneWidth, m),
		frameNow: time.Now(),
	}
	ui.Column(c).Grow(1).Fill().HandleInput(a.handleListWheel).Children(func() {
		firstVisible, lastVisible := len(items), -1
		list := ui.List(c, &a.listUI.list, len(items)).Bind(&a.listUI.handle).TrackScroll(&a.listUI.scroll).
			Grow(1).Padding(10, 16, 12, 16).Gap(4).
			Rows(func(row ui.ListRow) {
				if row.Index < firstVisible {
					firstVisible = row.Index
				}
				if row.Index > lastVisible {
					lastVisible = row.Index
				}
				a.renderCard(row, &items[row.Index], items, pinnedCount, wideMode, &a.renderCache.frame)
			}).
			Children(func() {
				if len(items) == 0 {
					ui.Column(c).Fill().Center().Padding(32).Gap(6).Children(func() {
						ui.Text(c, msgs.EmptyTitle()).FontSize(15).TextColor(t.TextMuted)
						ui.Text(c, msgs.EmptySubtitle()).FontSize(13).TextColor(t.TextMuted)
					})
				}
			})
		a.syncThumbWindowIfNeeded(items, firstVisible, lastVisible)

		if (enterPressed || list.Submitted()) && !a.multiSelect.active {
			a.pasteSelected()
		}
		a.renderFloatingQueueOrMultiBar(c, t)
		a.renderScrollTopButton(c, t)
	})
}

const (
	clearUndoToastID          = "clear-undo"
	accessibilityToastID      = "accessibility-guide"
	quickToastDuration        = 1500 * time.Millisecond
	statusToastDuration       = 3 * time.Second
	clearUndoToastDuration    = 4 * time.Second
	accessibilityToastTimeout = 6 * time.Second
)

type toastState struct {
	id       string
	message  string
	timeout  time.Duration
	action   string
	onAction func()
}

func (a *clipApp) flushPendingToast(c *ui.Context) {
	if a.toast.message != "" {
		timeout := a.toast.timeout
		if timeout <= 0 {
			timeout = statusToastDuration
		}
		id := a.toast.id
		if id == "" {
			id = a.toast.message
		}
		c.AddToast(ui.Toast{
			ID:       id,
			Title:    a.toast.message,
			Timeout:  timeout,
			Action:   a.toast.action,
			OnAction: a.toast.onAction,
		})
		a.toast = toastState{}
	}
	if a.clearUndo.closeToast {
		a.clearUndo.closeToast = false
		c.CloseToast(clearUndoToastID)
	}
	msgs := locales.In(c.Locale())
	if a.clearUndo.pendingToast {
		a.clearUndo.pendingToast = false
		gen := a.clearUndo.gen
		c.AddToast(ui.Toast{
			ID:      clearUndoToastID,
			Title:   msgs.StatusClearedCount(a.clearUndo.count),
			Timeout: clearUndoToastDuration,
			Action:  msgs.ToastUndo(),
			OnAction: func() {
				a.undoClear(gen)
			},
			OnClose: func() {
				a.discardClearUndoIf(gen)
			},
		})
	}
	t := c.Theme()
	m := a.themeMetrics()
	mo := a.themeMotion()
	sa := shadowAlpha(t, 0.12, 0.32)
	ui.ToastViewportBase(c, func(viewport ui.Element, toasts []ui.Toast) {
		viewport.Top(52).Justify(ui.Start).AlignItems(ui.Center).Gap(6).ZIndex(1000)
		maxW := max(240, a.windowContentWidth(c)-48)
		for _, ts := range toasts {
			p := ui.ToastBase(c, ts)
			op := p.Root.Animate("toast-opacity", 1, 150*time.Millisecond)
			row := p.Root.Row().Justify(ui.Center).AlignItems(ui.Center).Gap(10).
				MinWidth(140).MaxWidth(maxW).
				Radius(m.RadiusCard).
				Background(a.floatingSurface(c, t)).Border(1, t.Border).
				Shadow(0, 6, 18, 0, ui.RGBA(0, 0, 0, sa)).
				Opacity(op)
			if ts.Action != "" {
				row.Padding(7, 10, 7, 16)
			} else {
				row.Padding(11, 20)
			}
			row.Children(func() {
				ui.Text(c, ts.Title).FontSize(13.5).FontWeight(500).TextColor(t.Text).Wrap().Shrink(1)
				if ts.Action != "" {
					act := p.ActionButton().
						Height(26).Padding(0, 10).Radius(m.RadiusMicro).
						Label(ts.Action)
					actBg := t.Accent.Alpha(0.12)
					if act.Pressed() {
						actBg = t.Accent.Alpha(0.24)
					} else if act.Hovered() {
						actBg = t.Accent.Alpha(0.18)
					}
					act.Background(actBg).Transition(mo.Color).
						Children(func() {
							ui.Text(c, ts.Action).FontSize(12.5).FontWeight(600).TextColor(t.Accent).SingleLine()
						})
				}
			})
		}
	})
}

func (a *clipApp) reorderPinnedRows(items []store.ClipItem, pinnedCount int, rows []int, to int) {
	if a.store == nil || len(rows) != 1 || pinnedCount < 2 {
		return
	}
	from := rows[0]
	if from < 0 || from >= pinnedCount {
		// Ignore drags initiated from unpinned items.
		return
	}
	if to < 0 {
		to = 0
	} else if to > pinnedCount {
		to = pinnedCount
	}
	if to == from || to == from+1 {
		return
	}

	pinnedIDs := make([]int64, pinnedCount)
	for i := 0; i < pinnedCount; i++ {
		pinnedIDs[i] = items[i].ID
	}
	moved := pinnedIDs[from]
	pinnedIDs = append(pinnedIDs[:from], pinnedIDs[from+1:]...)
	if to > from {
		to--
	}
	pinnedIDs = append(pinnedIDs, 0)
	copy(pinnedIDs[to+1:], pinnedIDs[to:])
	pinnedIDs[to] = moved

	if err := a.store.ReorderPinned(pinnedIDs); err != nil {
		log.Printf("reorder pinned: %v", err)
		return
	}
	a.reload()
}

type pinnedCardDrag struct {
	index int
}

func (a *clipApp) renderCard(row ui.ListRow, item *store.ClipItem, items []store.ClipItem, pinnedCount int, wideMode bool, frame *cardFrameStyle) {
	c := row.Context
	t := frame.theme
	msgs := frame.msgs
	cs := frame.compiled
	m := frame.metrics
	mo := frame.motion
	hovered := row.Hovered()
	pressed := row.Pressed()
	if wideMode && hovered && !a.hasBlockingModal() && a.tags.editingID == 0 && !a.hasOpenCardMenu() {
		a.widePreview.setActiveID(item.ID)
	}
	multiPos := a.multiSelectPositionOf(item.ID)
	queuePos := a.queuePositionOf(item.ID)
	previewActive := wideMode && a.widePreview.activeID == item.ID
	selected := (a.selected >= 0 && a.selected == row.Index) || previewActive || (a.multiSelect.active && multiPos > 0) || (!a.multiSelect.active && queuePos == 1)
	bg := t.Surface
	borderColor := t.Border
	var translateY float32
	switch {
	case pressed:
		bg = t.SurfacePressed
		borderColor = t.Border.Mix(t.TextMuted, 0.35)
	case selected:
		bg = t.Surface.Mix(t.Accent, 0.08)
		borderColor = t.Accent
	case hovered:
		borderColor = t.Border.Mix(t.TextMuted, 0.28)
		translateY = mo.CardHoverLift
	}

	padTop, padX, padBottom := m.CardPadTop, m.CardPadX, m.CardPadBottom
	var gap float32
	bodySize := float32(14)
	if a.settings.CompactMode {
		padTop, padX, padBottom, gap = 6, max(8, m.CardPadX-2), 6, 2
		bodySize = 13
	}

	canDragPinned := item.Pinned && pinnedCount >= 2 && !a.multiSelect.active
	canDragOut := !a.multiSelect.active && canDragOutItem(*item)
	card := ui.Column(c).Padding(padTop, padX, padBottom, padX).Gap(gap).Radius(m.RadiusCard).
		AnimatePose(ui.Pose{Y: translateY}, mo.CardPose).
		Transition(mo.Card)
	dragOver := false
	if canDragPinned {
		card.Drag(pinnedCardDrag{index: row.Index})
		if over, ok := ui.DragOver[pinnedCardDrag](card); ok && over.index != row.Index {
			dragOver = true
		}
	}
	cs.ApplyCard(card, t, bg, borderColor, hovered, pressed, selected, dragOver)
	if canDragOut {
		card.DragDataFrom(func() transfer.Data {
			return a.beginCardDrag(*item)
		}, transfer.DragOptions{
			Operations: transfer.Copy,
			Done: func(res transfer.Result) {
				a.onCardDragDone(*item, res)
			},
		})
	}
	if (canDragPinned || canDragOut) && card.Dragging() {
		card.Opacity(0.45)
	}
	card.
		Children(func() {
			isSensitive := store.HasSensitiveTag(item.Tags)
			isRevealed := isSensitive && a.sensitive.isRevealed(item.ID)
			ui.Row(c).MinHeight(m.CardActionSize).AlignItems(ui.Center).Gap(4).Children(func() {
				if a.multiSelect.active {
					a.renderCardOrderBadge(c, t, multiPos, multiPos > 0)
				} else if queuePos > 0 {
					a.renderCardOrderBadge(c, t, queuePos, queuePos == 1)
				}
				kindIcon, _ := kindMeta(msgs, item.Kind)
				if originName := a.lanOriginDisplayName(item.OriginDeviceID, item.OriginDeviceName); originName != "" {
					ui.Icon(c, kindIcon).FontSize(13).TextColor(t.TextMuted)
					ui.Text(c, originName).FontSize(11.5).FontWeight(700).TextColor(t.TextMuted).SingleLine()
				} else {
					if a.settings.ShowSourceIcon {
						if appBmp := a.getOrLoadAppIcon(item.SourcePath); appBmp != nil {
							ui.Image(c, appBmp).Size(14, 14).Fit(ui.Contain).Radius(3)
						} else {
							ui.Icon(c, kindIcon).FontSize(13).TextColor(t.TextMuted)
						}
					} else {
						ui.Icon(c, kindIcon).FontSize(13).TextColor(t.TextMuted)
					}
					sourceName := item.SourceApp
					if sourceName == "" {
						sourceName = "Unknown"
					}
					ui.Text(c, sourceName).FontSize(11.5).FontWeight(700).TextColor(t.TextMuted).SingleLine()
				}

				ui.Box(c).Grow(1)

				showAllActions := a.settings.ShowAllCardActions
				isMultiFile := showAllActions && item.Kind == store.KindFile && hasMultipleNonEmptyPaths(item.Files)
				fileMenuOpen := isMultiFile && a.isFileMenuOpen(item.ID)
				showSensitiveBtn := !wideMode && isSensitive && (!a.settings.HideCardActions || hovered || isRevealed)
				showActionBtns := !wideMode && (!a.settings.HideCardActions || hovered || fileMenuOpen)
				if showSensitiveBtn || showActionBtns {
					ca := frame.actions
					ui.Row(c).AlignItems(ui.Center).Gap(ca.Gap).Shrink(0).Children(func() {
						if showSensitiveBtn {
							eyeIcon := iconEye
							eyeLabel := msgs.CardSensitiveShow()
							if isRevealed {
								eyeIcon = iconEyeOff
								eyeLabel = msgs.CardSensitiveHide()
							}
							a.renderCardActionBtnWithStyle(c, frame, eyeIcon, eyeLabel, isRevealed, false, func() {
								a.toggleSensitiveReveal(item.ID)
							})
						}

						if showActionBtns {
							if item.Kind == store.KindRichText {
								plainLabel := msgs.RichMenuPastePlain()
								if a.settings.ClickCopyOnly {
									plainLabel = msgs.RichMenuCopyPlain()
								}
								a.renderCardActionBtnWithStyle(c, frame, iconPlainPaste, plainLabel, false, false, func() {
									a.pasteItem(*item, true)
								})
							}
							if item.Kind == store.KindImage && item.ImagePath != "" {
								a.renderCardActionBtnWithStyle(c, frame, iconSticker, msgs.CardActionPinSticker(), false, false, func() {
									a.openImageSticker(*item)
								})
							}
							if showAllActions {
								if isMultiFile {
									a.renderFileOpenMenuBtn(c, *item, fileMenuOpen)
								} else {
									a.renderCardActionBtnWithStyle(c, frame, iconOpen, msgs.CardActionOpen(), false, false, func() {
										a.openItem(*item)
									})
								}
								a.renderCardActionBtnWithStyle(c, frame, iconTag, msgs.CardActionTag(), len(item.Tags) > 0 || a.tags.editingID == item.ID, false, func() {
									a.toggleTagEditor(item.ID)
								})
							}
							a.renderCardActionBtnWithStyle(c, frame, iconPin, msgs.CardActionPin(), item.Pinned, false, func() {
								a.togglePin(item.ID)
							})
							a.renderCardActionBtnWithStyle(c, frame, iconClear, msgs.CardActionDelete(), false, true, func() {
								a.deleteItem(item.ID)
							})
						}
					})
				}

				ui.Text(c, a.relativeTimeCached(frame.locale, msgs, item.UpdatedAt, frame.frameNow)).Width(48).TextAlign(ui.End).
					FontSize(11).FontWeight(400).TextColor(t.TextMuted).SingleLine()
			})

			if !a.settings.CompactMode {
				ui.Box(c).FillWidth().Height(1).Background(t.Text.Alpha(0.045))
				ui.Box(c).Height(3)
			}

			var fadeColor ui.Color
			if a.settings.PreviewFade {
				fadeColor = cs.CardFadeColor(t, bg, hovered, pressed, selected)
			}
			if isSensitive && !isRevealed {
				if item.Kind == store.KindImage {
					a.renderSensitiveImageMask(c, t, msgs)
				} else {
					masked := a.maskedPreviewCached(item)
					a.renderCardTextPreview(c, frame, item, masked, t.TextMuted, nil, bodySize, false, true, fadeColor)
				}
			} else {
				switch item.Kind {
				case store.KindText, store.KindCode:
					a.renderCardTextPreview(c, frame, item, item.Preview, t.Text, nil, bodySize, false, false, fadeColor)
				case store.KindURL:
					a.renderCardTextPreview(c, frame, item, item.Preview, t.Accent, nil, bodySize, false, false, fadeColor)
				case store.KindRichText:
					if spans := a.getRichPreviewSpans(*item, t); len(spans) > 0 {
						a.renderCardTextPreview(c, frame, item, item.Preview, t.Text, spans, bodySize, true, false, fadeColor)
					} else {
						a.renderCardTextPreview(c, frame, item, item.Preview, t.Text, nil, bodySize, false, false, fadeColor)
					}
				case store.KindImage:
					a.renderImagePreview(c, frame, item)
				case store.KindFile:
					a.renderFilesPreview(c, frame, item)
				}
			}

			a.renderCardTagsWithEditor(c, t, *item, !wideMode)
		})

	a.attachCardContextMenu(c, card, *item)

	clicked := false
	if canDragPinned {
		if dragged, ok := ui.Drop[pinnedCardDrag](card); ok && dragged.index != row.Index {
			to := row.Index
			if dragged.index < row.Index {
				to = row.Index + 1
			}
			a.reorderPinnedRows(items, pinnedCount, []int{dragged.index}, to)
		}
	}
	if canDragPinned || canDragOut {
		clicked = card.Clicked()
	} else {
		clicked = card.RowClicked()
	}
	if clicked {
		if a.textEditor.open {
			return
		}
		if a.multiSelect.active {
			a.toggleMultiSelectItem(item.ID)
			return
		}
		a.selected = row.Index
		a.pasteSelected()
		a.selected = -1
	}
}

func (a *clipApp) maskedPreviewCached(item *store.ClipItem) string {
	var textSig uint64
	if item.Hash == "" {
		textSig = fnv64aString(item.Preview)
	}
	key := maskedTextKey{
		itemID:          item.ID,
		hash:            item.Hash,
		textSig:         textSig,
		textLen:         len(item.Preview),
		prefix:          a.settings.SensitiveMaskPrefix,
		suffix:          a.settings.SensitiveMaskSuffix,
		maskEmailDomain: a.settings.SensitiveMaskEmailDomain,
	}
	if s, ok := a.renderCache.maskedText[key]; ok {
		return s
	}
	masked := store.MaskSensitiveText(item.Preview, a.settings.SensitiveMaskPrefix, a.settings.SensitiveMaskSuffix, a.settings.SensitiveMaskEmailDomain)
	if a.renderCache.maskedText == nil || len(a.renderCache.maskedText) >= maxCardTextCacheEntries {
		a.renderCache.maskedText = make(map[maskedTextKey]string, 32)
	}
	a.renderCache.maskedText[key] = masked
	return masked
}

func (a *clipApp) compactTextCached(item *store.ClipItem, text string, masked bool) string {
	if strings.IndexByte(text, '\n') < 0 {
		return text
	}
	var textSig uint64
	if item.Hash == "" || masked {
		textSig = fnv64aString(text)
	}
	key := compactTextKey{
		itemID:  item.ID,
		hash:    item.Hash,
		textSig: textSig,
		textLen: len(text),
		masked:  masked,
	}
	if s, ok := a.renderCache.compactText[key]; ok {
		return s
	}
	compact := strings.ReplaceAll(text, "\n", " ")
	if a.renderCache.compactText == nil || len(a.renderCache.compactText) >= maxCardTextCacheEntries {
		a.renderCache.compactText = make(map[compactTextKey]string, 64)
	}
	a.renderCache.compactText[key] = compact
	return compact
}

func (a *clipApp) compactSpansCached(item *store.ClipItem, spans []ui.Span, t *ui.Theme) []ui.Span {
	hasNewline := false
	for _, sp := range spans {
		if strings.IndexByte(sp.Text, '\n') >= 0 {
			hasNewline = true
			break
		}
	}
	if !hasNewline {
		return spans
	}
	themeKey := richSpanThemeKey{
		dark:      t.Dark,
		text:      t.Text,
		textMuted: t.TextMuted,
		accent:    t.Accent,
	}
	var textSig uint64
	if item.Hash == "" {
		textSig = fnv64aSpans(spans)
	}
	key := compactSpansKey{
		itemID:    item.ID,
		hash:      item.Hash,
		textSig:   textSig,
		spanCount: len(spans),
	}
	if a.renderCache.compactSpans == nil || a.renderCache.compactSpansTheme != themeKey {
		a.renderCache.compactSpans = make(map[compactSpansKey][]ui.Span, 32)
		a.renderCache.compactSpansTheme = themeKey
	} else if cached, ok := a.renderCache.compactSpans[key]; ok {
		return cached
	}
	compact := make([]ui.Span, len(spans))
	for i, sp := range spans {
		if strings.IndexByte(sp.Text, '\n') >= 0 {
			sp.Text = strings.ReplaceAll(sp.Text, "\n", " ")
		}
		compact[i] = sp
	}
	if len(a.renderCache.compactSpans) >= maxCardCompactSpansCacheEntries {
		a.renderCache.compactSpans = make(map[compactSpansKey][]ui.Span, 32)
	}
	a.renderCache.compactSpans[key] = compact
	return compact
}

func (a *clipApp) renderCardTextPreview(c *ui.Context, frame *cardFrameStyle, item *store.ClipItem, text string, textColor ui.Color, spans []ui.Span, bodySize float32, rich, masked bool, fadeColor ui.Color) {
	const lineHeight = 1.45
	t := frame.theme
	if a.settings.CompactMode {
		if len(spans) > 0 {
			compactSpans := a.compactSpansCached(item, spans, t)
			ui.RichText(c, compactSpans...).FontSize(bodySize).LineHeight(lineHeight).TextColor(textColor).Wrap().MaxLines(1)
		} else {
			compact := a.compactTextCached(item, text, masked)
			ui.Text(c, compact).FontSize(bodySize).LineHeight(lineHeight).FontWeight(400).TextColor(textColor).Wrap().MaxLines(1)
		}
		return
	}

	renderLines := func(lines int) {
		if len(spans) > 0 {
			ui.RichText(c, spans...).FontSize(bodySize).LineHeight(lineHeight).TextColor(textColor).Wrap().MaxLines(lines)
		} else {
			ui.Text(c, text).FontSize(bodySize).LineHeight(lineHeight).FontWeight(400).TextColor(textColor).Wrap().MaxLines(lines)
		}
	}
	if !a.settings.PreviewFade {
		// 底部渐隐关闭时不按小数行裁剪高度，直接保留 3 行完整文本，避免第 4 行被半截裁断
		renderLines(3)
		return
	}

	// 普通卡片约 3.55 行高度；富文本卡片适度放宽至 4.55 行（约 92px，仍小于图片卡片 100px 上限）以保持整体视觉和谐
	previewLines := float32(3.55)
	displayMaxLines := 5
	isRichPreview := rich && len(spans) > 0
	if isRichPreview {
		previewLines = 4.55
		displayMaxLines = 6
	}
	maxPreviewH := bodySize * lineHeight * previewLines
	contentW := frame.contentW

	var overflows bool
	if !rich && len(spans) == 0 && len(text) < 40 && contentW >= 160 && strings.IndexByte(text, '\n') < 0 {
		overflows = false
	} else {
		var textSig uint64
		if item.Hash == "" || masked {
			textSig = fnv64aString(text)
		}
		key := cardOverflowKey{
			itemID:    item.ID,
			hash:      item.Hash,
			textSig:   textSig,
			textLen:   len(text),
			contentW:  int32(contentW + 0.5),
			font:      t.Font,
			bodySize:  bodySize,
			spanCount: len(spans),
			rich:      isRichPreview,
			masked:    masked,
		}
		if cached, ok := a.renderCache.overflow[key]; ok {
			overflows = cached
		} else {
			var measureSpans []ui.Span
			if len(spans) > 0 {
				measureSpans = make([]ui.Span, len(spans))
				for i, sp := range spans {
					if sp.Size == 0 {
						sp.Size = bodySize
					}
					if sp.Font == "" {
						sp.Font = t.Font
					}
					measureSpans[i] = sp
				}
			} else {
				measureSpans = []ui.Span{{Text: text, Font: t.Font, Size: bodySize}}
			}
			_, measuredH := c.MeasureText(contentW, measureSpans...)
			// MeasureText uses default line height (~1.2x) because ui.Span has no LineHeight,
			// while rendering applies LineHeight(1.45); scale the threshold accordingly so
			// clipped previews still receive the bottom fade mask.
			overflows = measuredH > bodySize*previewLines*1.12
			if a.renderCache.overflow == nil || len(a.renderCache.overflow) >= maxCardOverflowCacheEntries {
				a.renderCache.overflow = make(map[cardOverflowKey]bool, 64)
			}
			a.renderCache.overflow[key] = overflows
		}
	}

	box := ui.Box(c).FillWidth().MaxHeight(maxPreviewH).Clip()
	box.Children(func() {
		renderLines(displayMaxLines)
		if overflows {
			fadeH := maxPreviewH * 0.32
			if isRichPreview {
				fadeH = maxPreviewH * 0.26
			}
			ui.Box(c).Absolute().Bottom(0).Left(0).Right(0).Height(fadeH).PassThrough().
				LinearGradient(ui.LinearGradient{
					Angle: 180,
					From:  fadeColor.Alpha(0),
					To:    fadeColor,
				}).Transition(frame.motion.Color)
		}
	})
}

func (a *clipApp) clearSearch(c *ui.Context) {
	a.stopSearchTimer()
	a.search.query = ""
	a.selected = -1
	a.resetScrollPosition()
	a.reload()
	a.scrollListToTop()
	if c != nil {
		a.listUI.handle.Focus(c)
	}
}

func (a *clipApp) canAutoCollapseControls() bool {
	return len(a.items) > 0 && strings.TrimSpace(a.search.query) == ""
}

func (a *clipApp) renderScrollTopButton(c *ui.Context, t *ui.Theme) {
	if !a.settings.ScrollTopButton || a.listUI.scroll.Y <= 120 {
		return
	}
	st := a.themeScrollTop()
	sa := shadowAlpha(t, st.ShadowAlphaLight, st.ShadowAlphaDark)
	scrollTopLabel := locales.In(c.Locale()).ScrollTop()
	bottomOffset := float32(16)
	if a.hasFloatingBottomBar() {
		bottomOffset = 64
	}
	btn := ui.ButtonBase(c.Key("scroll-top-btn")).
		Absolute().Right(16).Bottom(bottomOffset).ZIndex(20).
		Size(st.Size, st.Size).Center().Radius(st.RadiusFor()).Label(scrollTopLabel)
	a.attachTooltip(c, btn, scrollTopLabel)
	bg, border, fg := st.Colors(t, a.floatingSurface(c, t), btn.Hovered(), btn.Pressed())
	btn.Background(bg)
	if st.BorderWidth > 0 {
		btn.Border(st.BorderWidth, border)
	}
	if sa > 0 && st.ShadowBlur > 0 {
		btn.Shadow(0, st.ShadowOffsetY, st.ShadowBlur, 0, ui.RGBA(0, 0, 0, sa))
	}
	btn.Transition(a.themeMotion().Color).
		OnClick(func() {
			a.listUI.scroll.Y = 0
			a.scrollUI.atTop = true
			a.scrollUI.controlsCollapsed = a.defaultControlsCollapsed()
			a.scrollUI.upScrollAccum = 0
			if len(a.items) > 0 {
				a.listUI.list.ScrollTo(0, ui.Start)
			}
		}).
		Children(func() {
			ui.Icon(c, iconArrowUp).FontSize(st.IconSize).TextColor(fg)
		})
}

func (a *clipApp) updateControlsCollapse(c *ui.Context) {
	if !a.canAutoCollapseControls() {
		a.scrollUI.controlsCollapsed = false
		a.scrollUI.atTop = true
		a.scrollUI.upScrollAccum = 0
		return
	}
	offset := a.listUI.scroll.Y
	nowAtTop := offset <= atTopEpsilon
	if !a.scrollUI.atTop && nowAtTop {
		// 刚滑回顶部：记下到达时间进入短暂冷却，避免惯性余波立刻弹出搜索栏
		a.scrollUI.topReachedAt = c.Now()
		a.scrollUI.upScrollAccum = 0
	}
	a.scrollUI.atTop = nowAtTop
	if offset > hideScrollOffset {
		a.scrollUI.controlsCollapsed = true
		a.closeSortMenu()
		a.scrollUI.upScrollAccum = 0
	}
}

func (a *clipApp) handleListWheel(ev ui.InputEvent) bool {
	if a.handleCardMenuScrollDismiss(ev) {
		return true
	}
	if ev.Kind != ui.InputScroll || !a.canAutoCollapseControls() || ev.DY == 0 {
		return false
	}

	offset := a.listUI.scroll.Y
	atTop := offset <= atTopEpsilon
	scrollingDown := ev.DY > 0
	scrollingUp := ev.DY < 0

	// 向下滚动且搜索栏当前展开：立即收起；若还在顶部，拦截本次滚动以免列表同时下跳
	if scrollingDown && !a.scrollUI.controlsCollapsed {
		if !atTop || a.listUI.scroll.MaxY > 0 {
			a.scrollUI.controlsCollapsed = true
			a.closeSortMenu()
			a.scrollUI.upScrollAccum = 0
			if atTop {
				return true
			}
		}
		return false
	}

	absDY := ev.DY
	if absDY < 0 {
		absDY = -absDY
	}
	if absDY <= wheelDeltaMin || ev.Momentum {
		return false
	}

	// 已经在最顶部且冷却期过后，再主动向上滚一下才展开搜索栏
	if scrollingUp && atTop && a.scrollUI.controlsCollapsed {
		if a.scrollUI.topReachedAt.IsZero() || ev.Time.Sub(a.scrollUI.topReachedAt) > topSettleDuration {
			a.scrollUI.upScrollAccum += absDY
			if a.scrollUI.upScrollAccum >= searchRevealThreshold {
				a.scrollUI.controlsCollapsed = false
				a.scrollUI.upScrollAccum = 0
				if offset > 0 {
					a.listUI.scroll.Y = 0
				}
			}
			return true
		}
		a.scrollUI.upScrollAccum = 0
		return false
	}

	if !scrollingUp || !atTop {
		a.scrollUI.upScrollAccum = 0
	}
	return false
}

func (a *clipApp) styleCardActionButton(c *ui.Context, btn ui.Element, icon *ui.SVG, label string, active, danger bool) ui.Element {
	return a.styleCardActionButtonWithStyle(c, c.Theme(), a.themeMetrics(), a.themeMotion(), a.themeCardActions(), btn, icon, label, active, danger)
}

func (a *clipApp) styleCardActionButtonWithStyle(c *ui.Context, t *ui.Theme, m theme.Metrics, mo theme.Motion, ca theme.CardActionStyle, btn ui.Element, icon *ui.SVG, label string, active, danger bool) ui.Element {
	btn.Size(m.CardActionSize, m.CardActionSize).Center().Radius(ca.RadiusFor(m.CardActionSize)).Label(label)
	a.attachTooltip(c, btn, label)
	bg, border, fg := ca.Colors(t, active, btn.Hovered(), btn.Pressed(), danger)
	if ca.BorderWidth > 0 {
		btn.Border(ca.BorderWidth, border)
	}
	return btn.Background(bg).Transition(mo.Color).
		Children(func() {
			ui.Icon(c, icon).FontSize(ca.IconSize).TextColor(fg)
		})
}

func (a *clipApp) renderCardActionBtnWithStyle(c *ui.Context, frame *cardFrameStyle, icon *ui.SVG, label string, active, danger bool, onClick func()) {
	a.styleCardActionButtonWithStyle(c, frame.theme, frame.metrics, frame.motion, frame.actions, ui.ButtonBase(c), icon, label, active, danger).OnClick(onClick)
}

type sensitiveRevealState struct {
	revealed map[int64]bool
	ver      uint64
}

func (s *sensitiveRevealState) isRevealed(id int64) bool {
	return s.revealed[id]
}

func (s *sensitiveRevealState) toggle(id int64) {
	if s.revealed == nil {
		s.revealed = make(map[int64]bool)
	}
	if s.revealed[id] {
		delete(s.revealed, id)
	} else {
		s.revealed[id] = true
	}
	s.ver++
}

func (s *sensitiveRevealState) clear() {
	if len(s.revealed) > 0 {
		s.revealed = nil
		s.ver++
	}
}

func (a *clipApp) toggleSensitiveReveal(id int64) {
	a.sensitive.toggle(id)
}

func (a *clipApp) renderSensitiveImageMask(c *ui.Context, t *ui.Theme, msgs locales.Messages) {
	m := a.themeMetrics()
	h := float32(72)
	if a.settings.CompactMode {
		h = 34
	}
	ui.Row(c).FillWidth().Height(h).Padding(0, 12).Radius(m.RadiusControl).
		Background(t.SurfaceHover).Border(1, t.Border).
		AlignItems(ui.Center).Justify(ui.Center).Gap(6).Children(func() {
		ui.Icon(c, iconEyeOff).FontSize(15).TextColor(t.TextMuted)
		ui.Text(c, msgs.CardSensitiveHidden()).FontSize(12.5).TextColor(t.TextMuted).SingleLine()
	})
}

func (a *clipApp) cardContentWidthFor(paneWidth float32) float32 {
	return a.cardContentWidthForMetrics(paneWidth, a.themeMetrics())
}

func (a *clipApp) cardContentWidthForMetrics(paneWidth float32, m theme.Metrics) float32 {
	if paneWidth <= 0 {
		paneWidth = a.panelWidth()
	}
	// 扣除列表左右 padding(32) + 卡片左右 padding + 卡片与图片边框(4)
	return max(120, paneWidth-36-2*m.CardPadX)
}

func (a *clipApp) renderImagePreview(c *ui.Context, frame *cardFrameStyle, item *store.ClipItem) {
	t := frame.theme
	m := frame.metrics
	maxW, maxH := frame.contentW, float32(100)
	if a.settings.CompactMode {
		maxW, maxH = min(120, maxW), 38
	}
	if bmp := a.getOrLoadThumb(item.ImagePath); bmp != nil {
		iw, ih := bmp.Size()
		// 横宽图使用 FillWidth + Cover 铺满卡片内容宽度，避免 1px 边框或最小高度限制导致左右/上下留白
		if !a.settings.CompactMode && iw > 0 && ih > 0 && float32(iw) >= maxW && float32(iw)*maxH/float32(ih) >= maxW {
			estH := max(float32(28), maxW*float32(ih)/float32(iw))
			ui.Image(c, bmp).FillWidth().MinHeight(28).MaxHeight(maxH).Fit(ui.Cover).
				Radius(imagePreviewRadius(m, estH)).Border(1, t.Border)
			return
		}
		w, h := fitImageSize(bmp, maxW, maxH)
		ui.Image(c, bmp).Size(w, h).Fit(ui.Cover).Radius(imagePreviewRadius(m, min(w, h))).
			Border(1, t.Border)
		return
	}
	// 异步加载完成前保持占位高度，防止列表发生跳动
	ui.Box(c).Size(min(100, maxW), maxH).Radius(m.RadiusControl).Background(t.SurfaceHover)
}

func imagePreviewRadius(m theme.Metrics, shortSide float32) float32 {
	if shortSide >= 56 {
		return m.RadiusControl
	}
	return max(m.RadiusMicro, min(m.RadiusControl, shortSide*0.25))
}

func fitImageSize(bmp *ui.Bitmap, maxW, maxH float32) (float32, float32) {
	iw, ih := bmp.Size()
	if iw <= 0 || ih <= 0 {
		return maxH, maxH
	}
	w, h := float32(iw), float32(ih)
	scale := min(maxH/h, maxW/w)
	if scale > 1 {
		scale = 1
	}
	return max(24, w*scale), max(24, h*scale)
}

func (a *clipApp) renderFilesPreview(c *ui.Context, frame *cardFrameStyle, item *store.ClipItem) {
	t := frame.theme
	maxShow := min(3, len(item.Files))
	if a.settings.CompactMode {
		maxShow = min(1, len(item.Files))
	}
	ui.Column(c).Gap(3).Children(func() {
		for i := 0; i < maxShow; i++ {
			p := item.Files[i]
			base := filepath.Base(p)
			dir := filepath.Dir(p)
			ui.Row(c).Gap(6).AlignItems(ui.Center).Children(func() {
				ui.Text(c, base).FontSize(14.5).TextColor(t.Text).SingleLine()
				ui.Text(c, dir).FontSize(12.5).TextColor(t.TextMuted).SingleLine().Grow(1)
			})
		}
		if len(item.Files) > maxShow {
			ui.Text(c, frame.msgs.CardFilesMore(len(item.Files))).FontSize(12.5).TextColor(t.TextMuted)
		}
	})
}

type richSpanThemeKey struct {
	dark      bool
	text      ui.Color
	textMuted ui.Color
	accent    ui.Color
}

func (a *clipApp) getRichPreviewSpans(item store.ClipItem, t *ui.Theme) []ui.Span {
	if item.HTML == "" {
		return nil
	}
	key := richSpanThemeKey{
		dark:      t.Dark,
		text:      t.Text,
		textMuted: t.TextMuted,
		accent:    t.Accent,
	}
	if a.richCache.spans == nil || a.richCache.theme != key {
		a.richCache.spans = make(map[int64][]ui.Span)
		a.richCache.theme = key
	} else if spans, ok := a.richCache.spans[item.ID]; ok {
		return spans
	}
	if len(a.richCache.spans) >= maxRichSpanCacheEntries {
		a.richCache.spans = make(map[int64][]ui.Span)
	}
	spans := parseHTMLPreviewSpans(item.HTML, t)
	a.richCache.spans[item.ID] = spans
	return spans
}

const (
	maxThumbCacheCount    = 12
	maxThumbCacheBytes    = 8 << 20
	maxAppIconCacheBytes  = 2 << 20
	thumbMaxWidth         = 850
	thumbMaxHeight        = 250
	minThumbPreloadMargin = 1
	maxThumbPreloadMargin = 2
)

func loadThumbFile(path string) (*ui.Bitmap, error) {
	return loadOrCreateThumbBitmap(path, store.ThumbPath(path), thumbMaxWidth, thumbMaxHeight)
}

func (a *clipApp) getOrLoadThumb(path string) *ui.Bitmap {
	a.thumbs.markActive(path)
	return a.thumbs.getBitmap(a.panel, path, maxThumbCacheCount, func() (*ui.Bitmap, error) {
		return loadThumbFile(path)
	})
}

func (a *clipApp) preloadThumb(path string) {
	a.thumbs.preloadBitmap(a.panel, path, maxThumbCacheCount, func() (*ui.Bitmap, error) {
		return loadThumbFile(path)
	})
}

func (a *clipApp) syncThumbWindowIfNeeded(items []store.ClipItem, firstVisible, lastVisible int) {
	if a.thumbs == nil {
		return
	}
	visFirst, visLast := a.listUI.list.Visible()
	var firstID, lastID int64
	if len(items) > 0 {
		firstID = items[0].ID
		lastID = items[len(items)-1].ID
	}
	sig := thumbSyncSignature{
		valid:        true,
		itemsLen:     len(items),
		firstVisible: firstVisible,
		lastVisible:  lastVisible,
		visFirst:     visFirst,
		visLast:      visLast,
		firstID:      firstID,
		lastID:       lastID,
		loadedRev:    a.loaded.revision,
		revealedVer:  a.sensitive.ver,
		thumbsMutGen: a.thumbs.mutGen.Load(),
	}
	if a.renderCache.thumbSync == sig {
		return
	}
	a.syncThumbWindow(items, firstVisible, lastVisible)
	sig.thumbsMutGen = a.thumbs.mutGen.Load()
	a.renderCache.thumbSync = sig
}

// syncThumbWindow preloads thumbnails within [firstVisible - margin, lastVisible + margin],
// evicts hidden sensitive entries immediately, cancels queued decodes outside the window,
// and caps total retained thumbnails by LRU and byte budget.
func (a *clipApp) syncThumbWindow(items []store.ClipItem, firstVisible, lastVisible int) {
	if a.thumbs == nil {
		return
	}
	if len(items) == 0 {
		a.thumbs.setActiveKeys(map[string]struct{}{})
		return
	}
	if firstVisible > lastVisible || lastVisible < 0 || firstVisible >= len(items) {
		return
	}
	firstVisible = max(0, firstVisible)
	lastVisible = min(len(items)-1, lastVisible)
	pageSize := max(1, lastVisible-firstVisible+1)
	margin := min(maxThumbPreloadMargin, max(minThumbPreloadMargin, pageSize/2))
	windowStart := max(0, firstVisible-margin)
	windowEnd := min(len(items)-1, lastVisible+margin)

	activeKeys := make(map[string]struct{}, windowEnd-windowStart+1)
	for i := windowStart; i <= windowEnd; i++ {
		item := items[i]
		if item.Kind != store.KindImage || item.ImagePath == "" {
			continue
		}
		if store.HasSensitiveTag(item.Tags) && !a.sensitive.isRevealed(item.ID) {
			a.thumbs.evict(item.ImagePath)
			continue
		}
		activeKeys[item.ImagePath] = struct{}{}
	}
	touchActive := func(i int) {
		item := items[i]
		if item.Kind != store.KindImage || item.ImagePath == "" {
			return
		}
		if _, active := activeKeys[item.ImagePath]; active {
			a.thumbs.touchIfPresent(item.ImagePath)
		}
	}
	// Touch LRU from coldest active tier to hottest: preload margin -> list overscan -> core visible.
	// When anchored at row 0 (including initial unmeasured frames), touch core rows in reverse so row 0 stays newest.
	for i := windowStart; i < firstVisible; i++ {
		touchActive(i)
	}
	for i := lastVisible + 1; i <= windowEnd; i++ {
		touchActive(i)
	}
	coreStart, coreEnd := firstVisible, lastVisible
	if visFirst, visLast := a.listUI.list.Visible(); visLast >= visFirst && visFirst < len(items) {
		overlapStart := max(firstVisible, visFirst)
		overlapEnd := min(lastVisible, visLast)
		if overlapStart <= overlapEnd {
			coreStart, coreEnd = overlapStart, overlapEnd
			for i := firstVisible; i <= lastVisible; i++ {
				if i < coreStart || i > coreEnd {
					touchActive(i)
				}
			}
		}
	}
	if coreStart == 0 {
		for i := coreEnd; i >= coreStart; i-- {
			touchActive(i)
		}
	} else {
		for i := coreStart; i <= coreEnd; i++ {
			touchActive(i)
		}
	}
	a.thumbs.setActiveKeys(activeKeys)
	pruned := false
	if a.thumbs.len() > maxThumbCacheCount {
		pruned = a.thumbs.pruneTo(maxThumbCacheCount) || pruned
	}
	pruned = a.thumbs.pruneToBytes(maxThumbCacheBytes) || pruned
	for _, path := range a.selectThumbPreloads(items, firstVisible, lastVisible, windowStart, windowEnd, activeKeys, pruned) {
		a.preloadThumb(path)
	}
}

// selectThumbPreloads picks nearby off-screen thumbnails from nearest to farthest
// only while the active window's projected count and byte budget have headroom,
// allowing cold out-of-window entries to be evicted while preventing active thrash.
func (a *clipApp) selectThumbPreloads(items []store.ClipItem, firstVisible, lastVisible, windowStart, windowEnd int, activeKeys map[string]struct{}, pruned bool) []string {
	if pruned || a.thumbs == nil {
		return nil
	}
	activeCached, activeBytes, activeLoading := a.thumbs.activeStats(activeKeys)
	projectedCount := activeCached + activeLoading
	if projectedCount >= maxThumbCacheCount {
		return nil
	}
	const defaultEstThumbBytes int64 = int64(thumbMaxWidth) * int64(thumbMaxHeight) * 4
	estBytes := defaultEstThumbBytes
	if activeCached > 0 && activeBytes > 0 {
		estBytes = max(activeBytes/int64(activeCached), 256<<10)
	} else if n := a.thumbs.len(); n > 0 && a.thumbs.bytes() > 0 {
		estBytes = max(a.thumbs.bytes()/int64(n), 256<<10)
	}
	projectedBytes := activeBytes + int64(activeLoading)*estBytes
	if projectedBytes+estBytes > maxThumbCacheBytes {
		return nil
	}

	var preloadPaths []string
	seen := make(map[string]struct{})
	tryAdd := func(i int) bool {
		if i < windowStart || i > windowEnd {
			return false
		}
		item := items[i]
		p := item.ImagePath
		if p == "" || item.Kind != store.KindImage {
			return false
		}
		if _, active := activeKeys[p]; !active {
			return false
		}
		if _, dup := seen[p]; dup || a.thumbs.hasOrPending(p) {
			return false
		}
		if projectedCount >= maxThumbCacheCount || projectedBytes+estBytes > maxThumbCacheBytes {
			return true
		}
		seen[p] = struct{}{}
		preloadPaths = append(preloadPaths, p)
		projectedCount++
		projectedBytes += estBytes
		return false
	}

	maxDist := max(firstVisible-windowStart, windowEnd-lastVisible)
	for d := 1; d <= maxDist; d++ {
		if tryAdd(lastVisible + d) {
			break
		}
		if tryAdd(firstVisible - d) {
			break
		}
	}
	return preloadPaths
}

func (a *clipApp) getOrLoadAppIcon(path string) *ui.Bitmap {
	if path == "" || !mygo.App.IsReady() {
		return nil
	}
	return a.appIcons.get(a.panel, path, 64, func() ([]byte, error) {
		return mygo.Shell.FileIcon(path, 32)
	})
}

func kindMeta(msgs locales.Messages, kind store.ClipKind) (*ui.SVG, string) {
	switch kind {
	case store.KindRichText:
		return iconRichText, msgs.TabRichText()
	case store.KindURL:
		return iconLink, msgs.TabURL()
	case store.KindCode:
		return iconCode, msgs.TabCode()
	case store.KindImage:
		return iconImage, msgs.TabImage()
	case store.KindFile:
		return iconFile, msgs.TabFile()
	default:
		return iconText, msgs.TabText()
	}
}

func (a *clipApp) relativeTimeCached(locale string, msgs locales.Messages, t, now time.Time) string {
	d := now.Sub(t)
	var key relTimeKey
	key.locale = locale
	switch {
	case d < time.Minute:
		key.unit = 0
	case d < time.Hour:
		key.unit = 1
		key.value = int(d / time.Minute)
	case d < 24*time.Hour:
		key.unit = 2
		key.value = int(d / time.Hour)
	default:
		key.unit = 3
		key.value = int(d / (24 * time.Hour))
	}
	if s, ok := a.renderCache.relTime[key]; ok {
		return s
	}
	var s string
	switch key.unit {
	case 0:
		s = msgs.TimeJustNow()
	case 1:
		s = msgs.TimeMinutesAgo(key.value)
	case 2:
		s = msgs.TimeHoursAgo(key.value)
	default:
		s = msgs.TimeDaysAgo(key.value)
	}
	if a.renderCache.relTime == nil || len(a.renderCache.relTime) >= 128 {
		a.renderCache.relTime = make(map[relTimeKey]string, 32)
	}
	a.renderCache.relTime[key] = s
	return s
}

func relativeTime(msgs locales.Messages, t time.Time) string {
	return relativeTimeAt(msgs, t, time.Now())
}

func relativeTimeAt(msgs locales.Messages, t, now time.Time) string {
	d := now.Sub(t)
	switch {
	case d < time.Minute:
		return msgs.TimeJustNow()
	case d < time.Hour:
		return msgs.TimeMinutesAgo(int(d.Minutes()))
	case d < 24*time.Hour:
		return msgs.TimeHoursAgo(int(d.Hours()))
	default:
		return msgs.TimeDaysAgo(int(d.Hours() / 24))
	}
}
