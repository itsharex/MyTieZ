package app

import (
	"fmt"
	"log"
	"strings"

	"mytiez/internal/store"
	"mytiez/internal/theme"
	"mytiez/locales"

	"github.com/egoist/mygo/ui"
)

type clearScope uint8

const (
	clearScopeAll clearScope = iota
	clearScopeCurrent
	clearScopeImages
	clearScopeText
	clearScopeFiles
)

type clearScopeCounts struct {
	all     int
	current int
	images  int
	text    int
	files   int
}

type clearDialogState struct {
	scope     clearScope
	hasFilter bool
	query     string
	kind      store.ClipKind
	counts    clearScopeCounts
	scroll    ui.ScrollState
}

type clearUndoState struct {
	gen          uint64
	batch        *store.ClearUndoBatch
	count        int
	pendingToast bool
	closeToast   bool
}

type clearDialogOption struct {
	scope  clearScope
	key    string
	title  string
	filter string
	count  int
}

func (s *clearDialogState) countFor(scope clearScope) int {
	switch scope {
	case clearScopeCurrent:
		return s.counts.current
	case clearScopeImages:
		return s.counts.images
	case clearScopeText:
		return s.counts.text
	case clearScopeFiles:
		return s.counts.files
	default:
		return s.counts.all
	}
}

func kindDisplayName(msgs locales.Messages, kind store.ClipKind) string {
	switch kind {
	case store.KindText:
		return msgs.TabText()
	case store.KindImage:
		return msgs.TabImage()
	case store.KindFile:
		return msgs.TabFile()
	case store.KindURL:
		return msgs.TabURL()
	case store.KindCode:
		return msgs.TabCode()
	case store.KindRichText:
		return msgs.TabRichText()
	default:
		return ""
	}
}

func (s *clearDialogState) currentFilterSummary(msgs locales.Messages) string {
	kindName := kindDisplayName(msgs, s.kind)
	switch {
	case kindName != "" && s.query != "":
		return fmt.Sprintf("%s · %s", kindName, s.query)
	case kindName != "":
		return kindName
	case s.query != "":
		return s.query
	default:
		return ""
	}
}

func (a *clipApp) openClearModal() {
	a.closeFileMenus()
	a.closeTextEditor()
	a.stopKeyRouting()

	trimmedQuery := strings.TrimSpace(a.search.query)
	kind := a.currentKind()
	hasFilter := trimmedQuery != "" || kind != ""

	var counts clearScopeCounts
	if a.store != nil {
		if byKind, err := a.store.CountClearableByKind(); err == nil {
			for _, n := range byKind {
				counts.all += n
			}
			counts.images = byKind[store.KindImage]
			for _, tk := range store.TextKinds {
				counts.text += byKind[tk]
			}
			counts.files = byKind[store.KindFile]
			if hasFilter {
				if trimmedQuery == "" && kind != "" {
					counts.current = byKind[kind]
				} else if cur, err := a.store.CountClearableFiltered(trimmedQuery, kind); err == nil {
					counts.current = cur
				} else {
					log.Printf("count filtered clearable items: %v", err)
				}
			} else {
				counts.current = counts.all
			}
		} else {
			log.Printf("count clearable items: %v", err)
		}
	}

	defaultScope := clearScopeAll
	if hasFilter {
		defaultScope = clearScopeCurrent
	}
	a.confirm.clear = clearDialogState{
		scope:     defaultScope,
		hasFilter: hasFilter,
		query:     trimmedQuery,
		kind:      kind,
		counts:    counts,
	}
	a.confirm.clearUnpinned = true
}

func (a *clipApp) confirmClearModal() {
	scope := a.confirm.clear.scope
	a.confirm.clearUnpinned = false
	batch, ok := a.clearByScopeForUndo(scope)
	if !ok || batch.Count() == 0 {
		return
	}
	a.discardClearUndo()
	a.clearUndo.gen++
	a.clearUndo.batch = batch
	a.clearUndo.count = batch.Count()
	a.clearUndo.pendingToast = true
	a.clearUndo.closeToast = false
}

func (a *clipApp) undoClear(gen uint64) {
	if a.store == nil || a.clearUndo.batch == nil || a.clearUndo.gen != gen {
		return
	}
	batch := a.clearUndo.batch
	a.clearUndo.batch = nil
	a.clearUndo.count = 0
	a.clearUndo.pendingToast = false
	if err := a.store.RestoreUndoBatch(batch); err != nil {
		log.Printf("undo clear: %v", err)
		a.discardUndoBatch(batch)
		return
	}
	a.reload()
}

func (a *clipApp) discardClearUndoIf(gen uint64) {
	if a.clearUndo.gen != gen {
		return
	}
	a.discardClearUndo()
}

func (a *clipApp) discardClearUndo() {
	a.clearUndo.pendingToast = false
	a.clearUndo.count = 0
	batch := a.clearUndo.batch
	a.clearUndo.batch = nil
	a.discardUndoBatch(batch)
}

func (a *clipApp) discardUndoBatch(batch *store.ClearUndoBatch) {
	if batch == nil || a.store == nil {
		return
	}
	st := a.store
	if a.panel == nil || a.quitting {
		st.DiscardUndoBatch(batch)
		return
	}
	go st.DiscardUndoBatch(batch)
}

func (a *clipApp) clearModalOptions(msgs locales.Messages) []clearDialogOption {
	c := a.confirm.clear.counts
	opts := make([]clearDialogOption, 0, 5)
	if a.confirm.clear.hasFilter {
		opts = append(opts, clearDialogOption{
			scope:  clearScopeCurrent,
			key:    "current",
			title:  msgs.ClearScopeCurrentTitle(),
			filter: a.confirm.clear.currentFilterSummary(msgs),
			count:  c.current,
		})
	}
	opts = append(opts,
		clearDialogOption{
			scope: clearScopeAll,
			key:   "all",
			title: msgs.ClearScopeAllTitle(),
			count: c.all,
		},
		clearDialogOption{
			scope: clearScopeImages,
			key:   "images",
			title: msgs.ClearScopeImagesTitle(),
			count: c.images,
		},
		clearDialogOption{
			scope: clearScopeText,
			key:   "text",
			title: msgs.ClearScopeTextTitle(),
			count: c.text,
		},
		clearDialogOption{
			scope: clearScopeFiles,
			key:   "files",
			title: msgs.ClearScopeFilesTitle(),
			count: c.files,
		},
	)
	return opts
}

func (a *clipApp) renderClearHistoryDialog(c *ui.Context) {
	if !a.confirm.clearUnpinned {
		return
	}
	msgs := locales.In(c.Locale())
	t := c.Theme()

	ui.DialogBase(c, &a.confirm.clearUnpinned, func(backdrop, panel ui.Element) {
		backdrop.Background(ui.RGBA(0, 0, 0, 0.4))
		m := a.themeMetrics()
		mo := a.themeMotion()
		room := max(float32(260), a.windowContentWidth(c)-48)
		_, winH := c.Size()
		panel.Width(min(float32(340), room)).
			Padding(18).Gap(12).Radius(m.RadiusCard).
			Background(a.floatingSurface(c, t)).Border(1, t.Border).
			Shadow(0, 10, 30, 0, ui.RGBA(0, 0, 0, shadowAlpha(t, 0.16, 0.4))).
			Role(ui.RoleAlertDialog).Label(msgs.ConfirmClearUnpinnedTitle()).
			Children(func() {
				ui.Column(c).FillWidth().Gap(3).Children(func() {
					ui.Text(c, msgs.ConfirmClearUnpinnedTitle()).FontSize(15).FontWeight(600).TextColor(t.Text)
					ui.Text(c, msgs.ClearModalKeepHint()).FontSize(12).TextColor(t.TextMuted).Wrap()
				})

				opts := a.clearModalOptions(msgs)
				listBox := ui.Scroll(c.Key("clear-scope-scroll")).TrackScroll(&a.confirm.clear.scroll).FillWidth()
				if winH > 0 {
					listBox.MaxHeight(max(float32(110), winH-175))
				}
				listBox.Children(func() {
					ui.Column(c.Key("clear-scope-group")).FillWidth().Gap(6).
						Role(ui.RoleRadioGroup).FocusGroup(ui.Vertical).Label(msgs.ConfirmClearUnpinnedTitle()).
						Children(func() {
							for _, opt := range opts {
								a.renderClearScopeOption(c, t, m, mo, msgs, opt)
							}
						})
				})

				selectedCount := a.confirm.clear.countFor(a.confirm.clear.scope)
				ui.Row(c).FillWidth().Justify(ui.End).Gap(8).Margin(2, 0, 0, 0).Children(func() {
					cancelBtn := ui.ButtonBase(c.Key("clear-dialog-cancel")).
						Height(m.PillHeight).Padding(0, 14).Radius(m.ControlRadius(m.PillHeight)).
						Label(msgs.DialogCancel()).AutoFocus()
					cBg := t.Surface
					if cancelBtn.Hovered() {
						cBg = t.SurfaceHover
					}
					cancelBtn.Background(cBg).Border(1, t.Border.Alpha(0.7)).Transition(mo.Color).
						OnClick(func() {
							a.confirm.clearUnpinned = false
						}).
						Children(func() {
							ui.Text(c, msgs.DialogCancel()).FontSize(13).FontWeight(500).TextColor(t.Text)
						})

					clearBtn := ui.ButtonBase(c.Key("clear-dialog-confirm")).
						Height(m.PillHeight).Padding(0, 14).Radius(m.ControlRadius(m.PillHeight)).
						Label(msgs.SettingsClearBtn())
					if selectedCount <= 0 {
						clearBtn.Disabled(true).Opacity(0.5).
							Background(t.Surface).Border(1, t.Border.Alpha(0.5)).
							Children(func() {
								ui.Text(c, msgs.SettingsClearBtn()).FontSize(13).FontWeight(500).TextColor(t.TextMuted)
							})
					} else {
						dBg := t.Surface
						if clearBtn.Pressed() {
							dBg = t.Danger.Alpha(0.18)
						} else if clearBtn.Hovered() {
							dBg = t.Danger.Alpha(0.10)
						}
						clearBtn.Background(dBg).Border(1, t.Danger.Alpha(0.45)).Transition(mo.Color).
							OnClick(a.confirmClearModal).
							Children(func() {
								ui.Text(c, msgs.SettingsClearBtn()).FontSize(13).FontWeight(500).TextColor(t.Danger)
							})
					}
				})
			})
	})
}

func (a *clipApp) renderClearScopeOption(c *ui.Context, t *ui.Theme, m theme.Metrics, mo theme.Motion, msgs locales.Messages, opt clearDialogOption) {
	selected := a.confirm.clear.scope == opt.scope
	empty := opt.count <= 0

	btn := ui.ButtonBase(c.Key("clear-scope-"+opt.key)).
		FillWidth().Height(40).Padding(0, 12).Radius(m.RadiusGroup).
		Justify(ui.Start).AlignItems(ui.Center).Gap(10).
		Role(ui.RoleRadio).Label(opt.title).Checked(selected)

	bg := t.Surface.Alpha(0.6)
	border := t.Border.Alpha(0.55)
	titleColor := t.Text
	titleWeight := 500
	countColor := t.TextMuted
	if selected {
		bg = t.Accent.Alpha(0.10)
		border = t.Accent.Alpha(0.65)
		titleWeight = 600
		countColor = t.Accent
	} else if empty {
		titleColor = t.TextMuted
	} else if btn.Hovered() {
		bg = t.SurfaceHover
		border = t.Border
	}

	btn.Background(bg).Border(1, border).Transition(mo.Color).
		OnClick(func() {
			a.confirm.clear.scope = opt.scope
		}).
		Children(func() {
			ringColor := t.Border.Mix(t.TextMuted, 0.3)
			if selected {
				ringColor = t.Accent
			}
			ui.Box(c).Size(16, 16).Radius(8).Center().Border(1.5, ringColor).Shrink(0).Children(func() {
				if selected {
					ui.Box(c).Size(8, 8).Radius(4).Background(t.Accent)
				}
			})

			ui.Row(c).Grow(1).Shrink(1).AlignItems(ui.Center).Gap(6).Children(func() {
				ui.Text(c, opt.title).FontSize(13).FontWeight(titleWeight).TextColor(titleColor).SingleLine().Shrink(0)
				if opt.filter != "" {
					ui.Text(c, opt.filter).FontSize(11.5).TextColor(t.TextMuted).SingleLine().Shrink(1)
				}
			})

			ui.Text(c, msgs.ClearItemCount(opt.count)).FontSize(12).FontWeight(500).TextColor(countColor).TextAlign(ui.End).SingleLine().Shrink(0)
		})
}
