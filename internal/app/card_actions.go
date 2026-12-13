package app

import (
	"fmt"
	"log"
	"os"
	"slices"
	"strings"
	"time"

	"mytiez/internal/store"
	"mytiez/locales"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
)

var saveImageDialogFn = mygo.Dialog.Save

func isEditableTextKind(kind store.ClipKind) bool {
	return kind == store.KindText || kind == store.KindURL || kind == store.KindCode
}

func (a *clipApp) updateTextOptions() store.UpdateTextOptions {
	return store.UpdateTextOptions{
		PrivacyProtection:  a.settings.PrivacyProtection,
		PrivacyKinds:       slices.Clone(a.settings.PrivacyKinds),
		PrivacyCustomRules: a.settings.PrivacyCustomRules,
	}
}

func (a *clipApp) copyFilePaths(item store.ClipItem) {
	files := nonEmptyPaths(item.Files)
	if len(files) == 0 {
		a.setStatus(locales.StatusFileMissing())
		return
	}
	joined := strings.Join(files, "\n")
	clip := store.ClipItem{
		Kind: store.KindText,
		Text: joined,
		Hash: store.TextContentHash(joined, ""),
	}
	a.clipWatch.markSelfCopyHash(clip.Hash)
	if mygo.App.IsReady() || writeClipItemFn != nil {
		if err := writeClipItemFn(clip, true); err != nil {
			log.Printf("copy file paths: %v", err)
			return
		}
		a.clipWatch.captureIgnoreSeq()
	}
	a.setQuickStatus(locales.StatusPathsCopied())
}

func defaultSavedImageName(item store.ClipItem) string {
	ts := item.CreatedAt
	if ts.IsZero() {
		ts = time.Now()
	}
	return fmt.Sprintf("mytiez-image-%s.png", ts.Format("20060102-150405"))
}

func copyFileBytes(src, dst string) error {
	data, err := os.ReadFile(src)
	if err != nil {
		return err
	}
	return os.WriteFile(dst, data, 0o644)
}

func (a *clipApp) saveImageAs(item store.ClipItem) {
	if item.ImagePath == "" {
		a.setStatus(locales.StatusImgMissing())
		return
	}
	if _, err := os.Stat(item.ImagePath); err != nil {
		a.setStatus(locales.StatusImgMissing())
		return
	}
	if a.panelWin.pickingApp {
		return
	}
	opts := mygo.SaveDialogOptions{
		Parent:      a.panel,
		Title:       locales.CardMenuSaveImageTitle(),
		DefaultPath: defaultSavedImageName(item),
		Filters: []mygo.FileFilter{
			{Name: locales.CardMenuSaveImageFilterPNG(), Extensions: []string{"png"}},
		},
	}
	srcPath := item.ImagePath
	panel := a.panel
	a.panelWin.pickingApp = true

	if panel == nil {
		defer func() { a.panelWin.pickingApp = false }()
		dstPath, err := saveImageDialogFn(opts)
		if err != nil {
			a.setStatus(locales.StatusSaveImageErr(err.Error()))
			return
		}
		if strings.TrimSpace(dstPath) == "" {
			return
		}
		if err := copyFileBytes(srcPath, dstPath); err != nil {
			a.setStatus(locales.StatusSaveImageErr(err.Error()))
			return
		}
		a.setQuickStatus(locales.StatusImageSaved())
		return
	}

	go func() {
		dstPath, err := saveImageDialogFn(opts)
		if err != nil {
			panel.Update(func() {
				a.panelWin.pickingApp = false
				a.setStatus(locales.StatusSaveImageErr(err.Error()))
			})
			return
		}
		if strings.TrimSpace(dstPath) == "" {
			panel.Update(func() {
				a.panelWin.pickingApp = false
			})
			return
		}
		copyErr := copyFileBytes(srcPath, dstPath)
		panel.Update(func() {
			a.panelWin.pickingApp = false
			if copyErr != nil {
				a.setStatus(locales.StatusSaveImageErr(copyErr.Error()))
				return
			}
			a.setQuickStatus(locales.StatusImageSaved())
		})
	}()
}

type textEditorState struct {
	open    bool
	itemID  int64 // item ID currently being edited
	content string
	handle  ui.Handle
}

func (a *clipApp) openEditTextEditor(item store.ClipItem) {
	if !isEditableTextKind(item.Kind) {
		return
	}
	full := a.hydrateItem(item)
	a.closeFileMenus()
	a.tags.closeEditor()
	a.textEditor.itemID = full.ID
	a.textEditor.content = full.Text
	a.textEditor.open = true
	a.widePreview.setActiveID(full.ID)
	a.stopKeyRouting()
	a.activatePanelForInput()
}

func (a *clipApp) closeTextEditor() {
	a.textEditor.open = false
	a.textEditor.itemID = 0
	a.textEditor.content = ""
}

func (a *clipApp) saveTextEditor() {
	if a.store == nil || a.textEditor.itemID <= 0 {
		return
	}
	if strings.TrimSpace(a.textEditor.content) == "" {
		a.setStatus(locales.TextEditorEmptyErr())
		return
	}

	id := a.textEditor.itemID
	newText := a.textEditor.content
	oldItem, hasOld := a.lanSyncSnapshotForEvent(id)
	if _, err := a.store.UpdateText(id, newText, a.updateTextOptions()); err != nil {
		a.setStatus(locales.TextEditorSaveErr(err.Error()))
		return
	}
	if hasOld {
		a.pushLanSyncItemEvent(oldItem, "edit", false, nil, newText)
	}
	a.richCache.invalidate(id)
	a.widePreview.invalidateHydrated(id)
	a.closeTextEditor()
	a.reload()
}

func (a *clipApp) renderTextEditorDialog(c *ui.Context) {
	if !a.textEditor.open || a.textEditor.itemID <= 0 {
		if a.textEditor.open || a.textEditor.itemID != 0 || a.textEditor.content != "" {
			a.closeTextEditor()
		}
		return
	}
	// 宽屏主视图下由右侧预览区直接内联编辑，不再弹出遮挡小框
	if !a.settingsPage.open && a.isWideLayout(c) && a.widePreview.activeID == a.textEditor.itemID {
		return
	}
	msgs := locales.In(c.Locale())
	t := c.Theme()
	title := msgs.TextEditorEditTitle()

	ui.DialogBase(c, &a.textEditor.open, func(backdrop, panel ui.Element) {
		backdrop.Background(ui.Transparent)
		if backdrop.OverlayShortcut(0, ui.KeyEscape) {
			a.closeTextEditor()
			return
		}
		if backdrop.OverlayShortcut(ui.Ctrl, ui.KeyEnter) {
			a.saveTextEditor()
			return
		}
		m := a.themeMetrics()
		mo := a.themeMotion()
		winW := a.windowContentWidth(c)
		room := max(float32(280), winW-32)
		dialogMaxW := float32(368)
		editorH := float32(160)
		if a.isWideLayout(c) {
			dialogMaxW = 520
			editorH = 240
		}
		panelBorder := t.Border.Mix(t.TextMuted, 0.22)
		panel.Width(min(dialogMaxW, room)).
			Padding(12, 14, 12, 14).Gap(8).Radius(m.RadiusCard).
			Background(a.floatingSurface(c, t)).Border(1, panelBorder).
			Shadow(0, 8, 24, 0, ui.RGBA(0, 0, 0, shadowAlpha(t, 0.14, 0.38))).
			Children(func() {
				ui.Text(c, title).FontSize(13.5).FontWeight(600).TextColor(t.Text)

				area := ui.TextArea(c.Key("text-editor-area"), &a.textEditor.content).
					Bind(&a.textEditor.handle).
					FillWidth().Height(editorH).Padding(9, 10).Radius(m.RadiusGroup).
					FontSize(13).LineHeight(1.45).
					Background(t.Background).Border(1, t.Border).
					Placeholder(msgs.TextEditorPlaceholder()).
					Label(title).
					AutoFocus().
					ObserveInput(func(ev ui.InputEvent) {
						if ev.Kind == ui.InputPointerDown {
							a.activatePanelForInput()
						}
					})
				if area.Focused() && a.settings.NoFocusMode {
					a.activatePanelForInput()
				}

				ui.Row(c).FillWidth().AlignItems(ui.Center).Gap(6).Margin(2, 0, 0, 0).Children(func() {
					ui.Text(c, msgs.TextEditorHint()).Grow(1).Shrink(1).
						FontSize(11).TextColor(t.TextMuted).SingleLine()

					cancelBtn := ui.ButtonBase(c.Key("text-editor-cancel")).Height(28).Padding(0, 11).Radius(m.ControlRadius(28)).Label(msgs.DialogCancel())
					cancelBg := ui.Transparent
					if cancelBtn.Hovered() {
						cancelBg = t.SurfaceHover
					}
					cancelBtn.Background(cancelBg).Border(1, t.Border.Alpha(0.7)).Transition(mo.Color).
						OnClick(func() {
							a.closeTextEditor()
						}).
						Children(func() {
							ui.Text(c, msgs.DialogCancel()).FontSize(12.5).FontWeight(500).TextColor(t.TextMuted)
						})

					saveBtn := ui.ButtonBase(c.Key("text-editor-save")).Height(28).Padding(0, 13).Radius(m.ControlRadius(28)).Label(msgs.TextEditorSave())
					sBg := t.Accent
					if saveBtn.Hovered() {
						sBg = t.AccentHover
					}
					saveBtn.Background(sBg).Transition(mo.Color).
						OnClick(func() {
							a.saveTextEditor()
						}).
						Children(func() {
							ui.Text(c, msgs.TextEditorSave()).FontSize(12.5).FontWeight(500).TextColor(t.AccentText)
						})
				})
			})
	})
}
