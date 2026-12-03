package app

import (
	"log"
	"slices"
	"strconv"
	"strings"
	"time"

	"mytiez/internal/store"
	"mytiez/internal/sys"
	"mytiez/locales"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
)

type pasteQueueState struct {
	items        []int64
	lastWasPaste bool
}

type multiSelectState struct {
	active bool
	items  []int64
}

func (a *clipApp) shouldRegisterSequentialHotkey() bool {
	return strings.TrimSpace(a.settings.SequentialPasteHotkey) != "" &&
		(a.settings.SequentialPasteEnabled || len(a.queue.items) > 0)
}

func (a *clipApp) activeSequentialPasteHotkey() string {
	hk := strings.TrimSpace(a.settings.SequentialPasteHotkey)
	if hk == "" || a.conflictsWithGlobalHotkey(recordTargetSeqPaste, hk) {
		return ""
	}
	if mygo.App.IsReady() {
		return a.seqPasteShortcut
	}
	return hk
}

// onItemSaved hooks newly persisted clipboard entries into auto-sequential mode.
func (a *clipApp) onItemSaved(id int64) {
	if id == 0 || !a.settings.SequentialPasteEnabled {
		return
	}
	a.enqueueAutoSequentialItem(id)
}

func (a *clipApp) enqueueAutoSequentialItem(id int64) {
	if id == 0 {
		return
	}
	if a.queue.lastWasPaste {
		a.queue.items = nil
		a.queue.lastWasPaste = false
	}
	// Keep FIFO order by moving an already-queued ID to the tail.
	if idx := slices.Index(a.queue.items, id); idx >= 0 {
		a.queue.items = slices.Delete(a.queue.items, idx, idx+1)
	}
	a.queue.items = append(a.queue.items, id)
	a.syncSequentialPasteHotkey()
}

func (a *clipApp) startManualPasteQueue(ids []int64) {
	if len(ids) == 0 {
		return
	}
	seen := make(map[int64]struct{}, len(ids))
	queue := make([]int64, 0, len(ids))
	for _, id := range ids {
		if id == 0 {
			continue
		}
		if _, dup := seen[id]; dup {
			continue
		}
		seen[id] = struct{}{}
		queue = append(queue, id)
	}
	if len(queue) == 0 {
		return
	}
	a.queue.items = queue
	a.queue.lastWasPaste = false
	a.exitMultiSelect()
	a.syncSequentialPasteHotkey()

	hk := a.activeSequentialPasteHotkey()
	if hk != "" {
		a.setStatus(locales.QueueStartedToast(len(queue), hk))
	} else {
		a.setStatus(locales.QueueStartedNoHotkeyToast(len(queue)))
	}
	if a.panel != nil && !a.winPinned && hk != "" {
		a.hidePanel()
	}
}

func (a *clipApp) pasteNextInQueue() {
	if len(a.queue.items) == 0 || a.store == nil {
		a.syncSequentialPasteHotkey()
		return
	}
	var nextItem store.ClipItem
	found := false
	for len(a.queue.items) > 0 {
		id := a.queue.items[0]
		a.queue.items = a.queue.items[1:]
		it, err := a.store.GetByID(id)
		if err != nil {
			continue
		}
		nextItem = it
		found = true
		break
	}
	if !found {
		a.queue.lastWasPaste = false
		a.syncSequentialPasteHotkey()
		return
	}
	a.queue.lastWasPaste = true
	if len(a.queue.items) == 0 {
		a.syncSequentialPasteHotkey()
	}
	panelVisible := a.panel != nil && a.panel.IsVisible()
	a.pasteItemWithOptions(nextItem, pasteOptions{
		plainText:      false,
		forcePaste:     true,
		fromBackground: !panelVisible,
	})
}

func (a *clipApp) clearPasteQueue() {
	a.queue.items = nil
	a.queue.lastWasPaste = false
	a.syncSequentialPasteHotkey()
}

func (a *clipApp) queuePositionOf(id int64) int {
	if id == 0 || len(a.queue.items) == 0 {
		return 0
	}
	if idx := slices.Index(a.queue.items, id); idx >= 0 {
		return idx + 1
	}
	return 0
}

func (a *clipApp) toggleMultiSelectMode() {
	if a.multiSelect.active {
		a.exitMultiSelect()
		return
	}
	a.closeFileMenus()
	a.tags.closeEditor()
	a.multiSelect.active = true
	a.multiSelect.items = nil
}

func (a *clipApp) enterMultiSelectWith(id int64) {
	a.closeFileMenus()
	a.tags.closeEditor()
	a.multiSelect.active = true
	if id != 0 && !slices.Contains(a.multiSelect.items, id) {
		a.multiSelect.items = append(a.multiSelect.items, id)
	}
}

func (a *clipApp) exitMultiSelect() {
	a.multiSelect.active = false
	a.multiSelect.items = nil
}

func (a *clipApp) toggleMultiSelectItem(id int64) {
	if id == 0 {
		return
	}
	if idx := slices.Index(a.multiSelect.items, id); idx >= 0 {
		a.multiSelect.items = slices.Delete(a.multiSelect.items, idx, idx+1)
		return
	}
	a.multiSelect.items = append(a.multiSelect.items, id)
}

func (a *clipApp) multiSelectPositionOf(id int64) int {
	if id == 0 || len(a.multiSelect.items) == 0 {
		return 0
	}
	if idx := slices.Index(a.multiSelect.items, id); idx >= 0 {
		return idx + 1
	}
	return 0
}

func (a *clipApp) removeIDFromQueueAndSelection(id int64) {
	if idx := slices.Index(a.queue.items, id); idx >= 0 {
		a.queue.items = slices.Delete(a.queue.items, idx, idx+1)
		if len(a.queue.items) == 0 {
			a.queue.lastWasPaste = false
			a.syncSequentialPasteHotkey()
		}
	}
	if idx := slices.Index(a.multiSelect.items, id); idx >= 0 {
		a.multiSelect.items = slices.Delete(a.multiSelect.items, idx, idx+1)
	}
}

func (a *clipApp) pruneDeletedQueueItems() {
	if a.store == nil || len(a.queue.items) == 0 {
		return
	}
	kept := a.queue.items[:0]
	for _, id := range a.queue.items {
		if _, err := a.store.GetByID(id); err == nil {
			kept = append(kept, id)
		}
	}
	if len(kept) == len(a.queue.items) {
		return
	}
	if len(kept) == 0 {
		a.queue.items = nil
		a.queue.lastWasPaste = false
		a.syncSequentialPasteHotkey()
		return
	}
	a.queue.items = kept
}

func (a *clipApp) copyMultiSelected() {
	if len(a.multiSelect.items) == 0 || a.store == nil {
		return
	}
	var texts []string
	var files []string
	var fileItemCount int
	var singleImage *store.ClipItem
	var totalItems int
	for _, id := range a.multiSelect.items {
		it, err := a.store.GetByID(id)
		if err != nil {
			continue
		}
		totalItems++
		switch it.Kind {
		case store.KindText, store.KindRichText, store.KindURL, store.KindCode:
			if it.Text != "" {
				texts = append(texts, it.Text)
			}
		case store.KindFile:
			if paths := nonEmptyPaths(it.Files); len(paths) > 0 {
				files = append(files, paths...)
				fileItemCount++
			}
		case store.KindImage:
			if singleImage == nil {
				cp := it
				singleImage = &cp
			}
		}
	}

	var combined store.ClipItem
	var copiedItems int
	switch {
	case len(texts) > 0:
		joined := strings.Join(texts, "\n")
		combined = store.ClipItem{
			Kind: store.KindText,
			Text: joined,
			Hash: store.TextContentHash(joined, ""),
		}
		copiedItems = len(texts)
	case len(files) > 0:
		h, _ := store.FilesContentHash(files)
		combined = store.ClipItem{
			Kind:  store.KindFile,
			Files: files,
			Hash:  h,
		}
		copiedItems = fileItemCount
	case singleImage != nil:
		combined = *singleImage
		copiedItems = 1
	default:
		return
	}

	a.ignoreHash = combined.Hash
	a.ignoreUntil = time.Now().Add(1500 * time.Millisecond)
	if mygo.App.IsReady() || writeClipItemFn != nil {
		if err := writeClipItemFn(combined, true); err != nil {
			log.Printf("copy multi selected: %v", err)
			return
		}
		if seq := sys.ClipboardSequenceNumber(); seq != 0 {
			a.ignoreClipSeq = seq
		}
	}
	a.exitMultiSelect()
	if copiedItems < totalItems {
		a.setStatus(locales.MultiSelectCopiedPartial(copiedItems, totalItems))
	} else {
		a.setStatus(locales.StatusCopied())
	}
}

func (a *clipApp) deleteMultiSelected() {
	if len(a.multiSelect.items) == 0 || a.store == nil {
		return
	}
	ids := slices.Clone(a.multiSelect.items)
	a.closeFileMenus()
	for _, id := range ids {
		if err := a.store.Delete(id); err != nil {
			log.Printf("batch delete item %d: %v", id, err)
			continue
		}
		a.removeTempFilesForID(id)
		a.removeIDFromQueueAndSelection(id)
	}
	a.exitMultiSelect()
	a.reload()
}

func (a *clipApp) hasFloatingBottomBar() bool {
	return a.multiSelect.active || len(a.queue.items) > 0
}

func (a *clipApp) renderFloatingQueueOrMultiBar(c *ui.Context, t *ui.Theme) {
	if !a.hasFloatingBottomBar() {
		return
	}
	msgs := locales.In(c.Locale())
	sa := shadowAlpha(t, 0.14, 0.36)

	ui.Row(c.Key("floating-batch-wrap")).
		Absolute().Left(16).Right(16).Bottom(14).ZIndex(25).
		Justify(ui.Center).
		Children(func() {
			bar := ui.Row(c.Key("floating-batch-bar")).
				Height(40).Padding(0, 10).Gap(6).AlignItems(ui.Center).
				Radius(20).Background(a.floatingSurface(c, t)).Border(1, t.Border).
				Shadow(0, 6, 18, 0, ui.RGBA(0, 0, 0, sa))

			if a.multiSelect.active {
				count := len(a.multiSelect.items)
				bar.Children(func() {
					ui.Text(c, msgs.MultiSelectCount(count)).FontSize(12.5).FontWeight(600).
						TextColor(t.Text).Padding(0, 4).SingleLine()

					if count > 0 {
						a.renderFloatingBarActionBtn(c, "start-queue", iconPlay, msgs.MultiSelectStartQueue(), true, false, func() {
							a.startManualPasteQueue(a.multiSelect.items)
						})
						a.renderFloatingBarIconBtn(c, "batch-copy", iconCopy, msgs.MultiSelectCopy(), false, func() {
							a.copyMultiSelected()
						})
						a.renderFloatingBarIconBtn(c, "batch-delete", iconTrash, msgs.MultiSelectDelete(), true, func() {
							a.deleteMultiSelected()
						})
					}
					a.renderFloatingBarIconBtn(c, "exit-multi", iconClear, msgs.MultiSelectCancel(), false, func() {
						a.exitMultiSelect()
					})
				})
				return
			}

			// Active sequential paste queue indicator bar.
			rem := len(a.queue.items)
			hk := a.activeSequentialPasteHotkey()
			label := msgs.QueueRemaining(rem)
			if hk != "" {
				label += " · " + hk
			}
			bar.Children(func() {
				ui.Box(c).Size(8, 8).Radius(4).Background(t.Accent)
				ui.Text(c, label).FontSize(12).FontWeight(500).TextColor(t.Text).SingleLine()

				a.renderFloatingBarActionBtn(c, "paste-next", iconPlay, msgs.QueuePasteNext(), true, false, func() {
					a.pasteNextInQueue()
				})
				a.renderFloatingBarIconBtn(c, "clear-queue", iconClear, msgs.QueueClear(), false, func() {
					a.clearPasteQueue()
				})
			})
		})
}

func (a *clipApp) renderFloatingBarActionBtn(c *ui.Context, key string, icon *ui.SVG, label string, accent, danger bool, onClick func()) {
	t := c.Theme()
	btn := ui.ButtonBase(c.Key("bar-"+key)).Height(28).Padding(0, 10).Radius(14).
		Row().AlignItems(ui.Center).Gap(4).Label(label)
	bg, fg := t.Surface, t.Text
	if accent {
		bg, fg = t.Accent, t.AccentText
		if btn.Hovered() {
			bg = t.AccentHover
		}
	} else if danger {
		if btn.Hovered() {
			bg = t.Danger.Alpha(0.14)
		}
		fg = t.Danger
	} else if btn.Hovered() {
		bg = t.SurfaceHover
	}
	btn.Background(bg).Transition(a.themeMotion().Color).
		OnClick(onClick).
		Children(func() {
			ui.Icon(c, icon).FontSize(12.5).TextColor(fg)
			ui.Text(c, label).FontSize(12).FontWeight(600).TextColor(fg).SingleLine()
		})
}

func (a *clipApp) renderFloatingBarIconBtn(c *ui.Context, key string, icon *ui.SVG, label string, danger bool, onClick func()) {
	t := c.Theme()
	btn := ui.ButtonBase(c.Key("bar-"+key)).Size(28, 28).Center().Radius(14).Label(label)
	a.attachTooltip(c, btn, label)
	bg := ui.Transparent
	fg := t.TextMuted
	if btn.Hovered() {
		if danger {
			bg = t.Danger.Alpha(0.14)
			fg = t.Danger
		} else {
			bg = t.SurfaceHover
			fg = t.Text
		}
	}
	btn.Background(bg).Transition(a.themeMotion().Color).
		OnClick(onClick).
		Children(func() {
			ui.Icon(c, icon).FontSize(14).TextColor(fg)
		})
}

func (a *clipApp) renderCardOrderBadge(c *ui.Context, t *ui.Theme, pos int, highlighted bool) {
	bg := t.SurfaceHover
	border := t.Border
	fg := t.TextMuted
	if highlighted {
		bg = t.Accent
		border = t.Accent
		fg = t.AccentText
	} else if pos > 0 {
		bg = t.Accent.Alpha(0.16)
		border = t.Accent.Alpha(0.45)
		fg = t.Accent
	}
	ui.Box(c).Size(18, 18).Center().Radius(9).Background(bg).Border(1, border).
		Children(func() {
			if pos > 0 {
				ui.Text(c, strconv.Itoa(pos)).FontSize(10.5).Bold().TextColor(fg).SingleLine()
			}
		})
}
