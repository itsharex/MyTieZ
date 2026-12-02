package app

import (
	"fmt"
	"log"
	"os"
	"slices"
	"strings"
	"time"

	"mytiez/internal/store"
	"mytiez/internal/sys"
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
	a.ignoreHash = clip.Hash
	a.ignoreUntil = time.Now().Add(1500 * time.Millisecond)
	if mygo.App.IsReady() || writeClipItemFn != nil {
		if err := writeClipItemFn(clip, true); err != nil {
			log.Printf("copy file paths: %v", err)
			return
		}
		if seq := sys.ClipboardSequenceNumber(); seq != 0 {
			a.ignoreClipSeq = seq
		}
	}
	a.setStatus(locales.StatusPathsCopied())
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
	if a.pickingApp {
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
	a.pickingApp = true

	if panel == nil {
		defer func() { a.pickingApp = false }()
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
		a.setStatus(locales.StatusImageSaved())
		return
	}

	go func() {
		dstPath, err := saveImageDialogFn(opts)
		if err != nil {
			panel.Update(func() {
				a.pickingApp = false
				a.setStatus(locales.StatusSaveImageErr(err.Error()))
			})
			return
		}
		if strings.TrimSpace(dstPath) == "" {
			panel.Update(func() {
				a.pickingApp = false
			})
			return
		}
		copyErr := copyFileBytes(srcPath, dstPath)
		panel.Update(func() {
			a.pickingApp = false
			if copyErr != nil {
				a.setStatus(locales.StatusSaveImageErr(copyErr.Error()))
				return
			}
			a.setStatus(locales.StatusImageSaved())
		})
	}()
}

func (a *clipApp) openNewSnippetEditor() {
	a.closeFileMenus()
	a.editingTagsID = 0
	a.tagInput = ""
	a.textEditorItemID = 0
	a.textEditorContent = ""
	a.textEditorOpen = true
	a.stopKeyRouting()
	a.activatePanelForInput()
}

func (a *clipApp) openEditTextEditor(item store.ClipItem) {
	if !isEditableTextKind(item.Kind) {
		return
	}
	full := a.hydrateItem(item)
	a.closeFileMenus()
	a.editingTagsID = 0
	a.tagInput = ""
	a.textEditorItemID = full.ID
	a.textEditorContent = full.Text
	a.textEditorOpen = true
	a.stopKeyRouting()
	a.activatePanelForInput()
}

func (a *clipApp) closeTextEditor() {
	a.textEditorOpen = false
	a.textEditorItemID = 0
	a.textEditorContent = ""
}

func (a *clipApp) saveTextEditor() {
	if a.store == nil {
		return
	}
	if strings.TrimSpace(a.textEditorContent) == "" {
		a.setStatus(locales.TextEditorEmptyErr())
		return
	}
	if a.textEditorItemID == 0 {
		opts := store.SaveOptions{
			Deduplicate: a.settings.Deduplicate,
			MaxHistory:  a.settings.MaxHistory,
			SourceApp:   "MyTieZ",
		}
		if _, err := a.saveTextWithPrivacy(a.textEditorContent, opts); err != nil {
			a.setStatus(locales.TextEditorSaveErr(err.Error()))
			return
		}
		a.closeTextEditor()
		a.reload()
		a.scrollListToTop()
		return
	}

	id := a.textEditorItemID
	if _, err := a.store.UpdateText(id, a.textEditorContent, a.updateTextOptions()); err != nil {
		a.setStatus(locales.TextEditorSaveErr(err.Error()))
		return
	}
	if a.richSpans != nil {
		delete(a.richSpans, id)
	}
	a.closeTextEditor()
	a.reload()
}

func (a *clipApp) renderTextEditorDialog(c *ui.Context) {
	if !a.textEditorOpen {
		if a.textEditorItemID != 0 || a.textEditorContent != "" {
			a.closeTextEditor()
		}
		return
	}
	msgs := locales.In(c.Locale())
	t := c.Theme()

	title := msgs.TextEditorNewTitle()
	if a.textEditorItemID != 0 {
		title = msgs.TextEditorEditTitle()
	}

	ui.DialogBase(c, &a.textEditorOpen, func(backdrop, panel ui.Element) {
		backdrop.Background(ui.RGBA(0, 0, 0, 0.4))
		if backdrop.OverlayShortcut(0, ui.KeyEscape) {
			a.closeTextEditor()
			return
		}
		if backdrop.OverlayShortcut(ui.Ctrl, ui.KeyEnter) {
			a.saveTextEditor()
			return
		}
		room := max(float32(280), a.panelWidth()-40)
		panel.Width(min(float32(360), room)).
			Padding(16).Gap(10).Radius(radiusCard).
			Background(a.floatingSurface(c, t)).Border(1, t.Border).
			Shadow(0, 10, 30, 0, ui.RGBA(0, 0, 0, shadowAlpha(t, 0.16, 0.4))).
			Children(func() {
				ui.Text(c, title).FontSize(15).FontWeight(600).TextColor(t.Text)

				area := ui.TextArea(c.Key("text-editor-area"), &a.textEditorContent).
					Bind(&a.textEditorHandle).
					FillWidth().Height(180).Padding(10).Radius(radiusGroup).
					FontSize(13).Background(t.Surface).Border(1, t.Border).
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

				ui.Row(c).FillWidth().AlignItems(ui.Center).Gap(8).Margin(2, 0, 0, 0).Children(func() {
					ui.Text(c, msgs.TextEditorHint()).Grow(1).Shrink(1).
						FontSize(11.5).TextColor(t.TextMuted).SingleLine()

					cancelBtn := ui.ButtonBase(c.Key("text-editor-cancel")).Height(pillHeight).Padding(0, 12).Radius(radiusGroup).Label(msgs.DialogCancel())
					cancelBtn.Background(surfaceBg(t, cancelBtn.Hovered())).Border(1, t.Border.Alpha(0.7)).Transition(colorTransition).
						OnClick(func() {
							a.closeTextEditor()
						}).
						Children(func() {
							ui.Text(c, msgs.DialogCancel()).FontSize(13).FontWeight(500).TextColor(t.Text)
						})

					saveBtn := ui.ButtonBase(c.Key("text-editor-save")).Height(pillHeight).Padding(0, 14).Radius(radiusGroup).Label(msgs.TextEditorSave())
					sBg := t.Accent
					if saveBtn.Hovered() {
						sBg = t.AccentHover
					}
					saveBtn.Background(sBg).Transition(colorTransition).
						OnClick(func() {
							a.saveTextEditor()
						}).
						Children(func() {
							ui.Text(c, msgs.TextEditorSave()).FontSize(13).FontWeight(500).TextColor(t.AccentText)
						})
				})
			})
	})
}
