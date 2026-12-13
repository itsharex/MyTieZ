package app

import (
	"fmt"
	"image"
	"os"
	"path/filepath"
	"strings"
	"time"

	"mytiez/internal/store"
	"mytiez/locales"

	"github.com/egoist/mygo/ui"
)

const (
	widePreviewThreshold float32 = 550
	wideListDefaultWidth float32 = 300
	wideListMinWidth     float32 = 240
	wideListMaxWidth     float32 = 480
	widePreviewMinWidth  float32 = 280

	widePreviewImgMaxCount = 2
	widePreviewImgMaxBytes = 16 << 20
	widePreviewImgMaxW     = 2400
	widePreviewImgMaxH     = 4800
	widePreviewImgDimCap   = 64
)

type widePreviewState struct {
	listWidth       float32
	activeID        int64
	scroll          ui.ScrollState
	hydratedID      int64
	hydratedUpdated time.Time
	hydratedItem    store.ClipItem
	imgDims         map[string]image.Point
	imgDimLoading   map[string]bool
	imgDimGen       uint64
	images          *bitmapCache
	selectedItemID  int64
	selectedText    string
}

func (s *widePreviewState) clearImageCache() {
	if s.images != nil {
		s.images.clear()
	}
	s.imgDimGen++
	s.imgDims = nil
	s.imgDimLoading = nil
}

func (s *widePreviewState) clearSelection() {
	s.selectedItemID = 0
	s.selectedText = ""
}

func (s *widePreviewState) invalidateHydrated(id int64) {
	if id == 0 || s.hydratedID == id {
		s.hydratedID = 0
		s.hydratedUpdated = time.Time{}
		s.hydratedItem = store.ClipItem{}
	}
}

func (a *clipApp) getOrLoadWidePreviewImage(path string) *ui.Bitmap {
	if path == "" {
		return nil
	}
	if a.widePreview.images == nil {
		a.widePreview.images = newBitmapCacheWithBudget(1, widePreviewImgMaxBytes)
	}
	a.widePreview.images.setActiveKeys(map[string]struct{}{path: {}})
	if bmp := a.widePreview.images.getBitmap(a.panel, path, widePreviewImgMaxCount, func() (*ui.Bitmap, error) {
		return decodeThumbBitmapFile(path, widePreviewImgMaxW, widePreviewImgMaxH)
	}); bmp != nil {
		return bmp
	}
	// 高清图异步解码完成前先用已加载的缩略图平滑过渡
	return a.getOrLoadThumb(path)
}

func (s *widePreviewState) ensureListWidth() {
	if s.listWidth <= 0 {
		s.listWidth = wideListDefaultWidth
	}
}

func (s *widePreviewState) setActiveID(id int64) {
	if id == s.activeID {
		return
	}
	s.activeID = id
	s.scroll = ui.ScrollState{}
	s.clearSelection()
}

func activeSelectedText(selBox ui.Element) string {
	if !selBox.FocusWithin() {
		return ""
	}
	return extractSelectedText(selBox.SelectedTexts())
}

func extractSelectedText(parts []ui.SelectedText) string {
	if len(parts) == 0 {
		return ""
	}
	var b strings.Builder
	for _, p := range parts {
		runes := []rune(p.Text)
		start := max(0, min(p.Start, len(runes)))
		end := max(start, min(p.End, len(runes)))
		if start >= end {
			continue
		}
		if b.Len() > 0 {
			b.WriteByte('\n')
		}
		b.WriteString(string(runes[start:end]))
	}
	return b.String()
}

func (a *clipApp) pasteSelectedSnippet(snippet string) {
	if snippet == "" {
		return
	}
	a.pasteItemWithOptions(store.ClipItem{
		Kind: store.KindText,
		Text: snippet,
		Hash: store.TextContentHash(snippet, ""),
	}, pasteOptions{plainText: true})
}

func (a *clipApp) windowContentWidth(c *ui.Context) float32 {
	if c != nil {
		if w, _ := c.Size(); w > 0 {
			return w
		}
	}
	return a.panelWidth()
}

func (a *clipApp) isWideLayout(c *ui.Context) bool {
	return a.windowContentWidth(c) >= widePreviewThreshold
}

func (a *clipApp) effectiveListPaneWidth(c *ui.Context, wideMode bool) float32 {
	winW := a.windowContentWidth(c)
	if !wideMode {
		return winW
	}
	a.widePreview.ensureListWidth()
	maxLeft := min(wideListMaxWidth, max(wideListMinWidth, winW-widePreviewMinWidth))
	return min(maxLeft, max(wideListMinWidth, a.widePreview.listWidth))
}

func (a *clipApp) resolveWidePreviewItem(items []store.ClipItem) (store.ClipItem, bool) {
	if len(items) == 0 {
		a.widePreview.activeID = 0
		return store.ClipItem{}, false
	}
	if a.widePreview.activeID != 0 {
		for _, it := range items {
			if it.ID == a.widePreview.activeID {
				return it, true
			}
		}
	}
	if a.selected >= 0 && a.selected < len(items) {
		it := items[a.selected]
		a.widePreview.setActiveID(it.ID)
		return it, true
	}
	it := items[0]
	a.widePreview.setActiveID(it.ID)
	return it, true
}

func (a *clipApp) hydratedPreviewItem(item store.ClipItem) store.ClipItem {
	if item.ID == 0 {
		return item
	}
	if a.widePreview.hydratedID == item.ID && a.widePreview.hydratedUpdated.Equal(item.UpdatedAt) {
		a.widePreview.hydratedItem.Pinned = item.Pinned
		a.widePreview.hydratedItem.Tags = item.Tags
		a.widePreview.hydratedItem.UseCount = item.UseCount
		a.widePreview.hydratedItem.LastUsedAt = item.LastUsedAt
		if item.Preview != "" {
			a.widePreview.hydratedItem.Preview = item.Preview
		}
		return a.widePreview.hydratedItem
	}
	full := a.hydrateItem(item)
	a.widePreview.hydratedID = item.ID
	a.widePreview.hydratedUpdated = item.UpdatedAt
	a.widePreview.hydratedItem = full
	return full
}

func readImageDimensionsFile(path string) image.Point {
	f, err := os.Open(path)
	if err != nil {
		return image.Point{}
	}
	defer f.Close()
	cfg, _, err := image.DecodeConfig(f)
	if err != nil || cfg.Width <= 0 || cfg.Height <= 0 {
		return image.Point{}
	}
	return image.Point{X: cfg.Width, Y: cfg.Height}
}

func (s *widePreviewState) cacheImageDimensions(path string, dim image.Point) {
	if len(s.imgDims) >= widePreviewImgDimCap {
		s.imgDims = make(map[string]image.Point, widePreviewImgDimCap)
	}
	if s.imgDims == nil {
		s.imgDims = make(map[string]image.Point, 8)
	}
	s.imgDims[path] = dim
}

func (a *clipApp) previewImageDimensions(path string, bmp *ui.Bitmap) (int, int) {
	if path != "" {
		if dim, ok := a.widePreview.imgDims[path]; ok {
			if dim.X > 0 && dim.Y > 0 {
				return dim.X, dim.Y
			}
			if bmp != nil {
				return bmp.Size()
			}
			return 0, 0
		}
		if a.panel == nil {
			dim := readImageDimensionsFile(path)
			a.widePreview.cacheImageDimensions(path, dim)
			if dim.X > 0 && dim.Y > 0 {
				return dim.X, dim.Y
			}
		} else if !a.widePreview.imgDimLoading[path] {
			if a.widePreview.imgDimLoading == nil {
				a.widePreview.imgDimLoading = make(map[string]bool, 4)
			}
			a.widePreview.imgDimLoading[path] = true
			panel := a.panel
			gen := a.widePreview.imgDimGen
			p := path
			go func() {
				dim := readImageDimensionsFile(p)
				panel.Update(func() {
					delete(a.widePreview.imgDimLoading, p)
					if a.widePreview.imgDimGen != gen {
						return
					}
					a.widePreview.cacheImageDimensions(p, dim)
				})
			}()
		}
	}
	if bmp != nil {
		return bmp.Size()
	}
	return 0, 0
}

func formatPreviewTimestamp(locale string, t time.Time) string {
	if t.IsZero() {
		return ""
	}
	local := t.Local()
	if strings.HasPrefix(strings.ToLower(locale), "zh") {
		return fmt.Sprintf("%d月%d日 %02d:%02d", int(local.Month()), local.Day(), local.Hour(), local.Minute())
	}
	return local.Format("Jan 2, 15:04")
}

func (a *clipApp) renderWidePreviewPane(c *ui.Context, items []store.ClipItem, previewPaneWidth float32) {
	t := c.Theme()
	msgs := locales.In(c.Locale())

	pane := ui.Column(c.Key("wide-preview-pane")).Fill().Padding(14, 18, 14, 18).Gap(12)
	item, ok := a.resolveWidePreviewItem(items)
	if !ok {
		pane.Center().Children(func() {
			ui.Column(c).Center().Gap(6).Children(func() {
				ui.Text(c, msgs.EmptyTitle()).FontSize(15).TextColor(t.TextMuted)
				ui.Text(c, msgs.PreviewEmptyHint()).FontSize(13).TextColor(t.TextMuted)
			})
		})
		return
	}

	fullItem := a.hydratedPreviewItem(item)
	var previewBmp *ui.Bitmap
	if fullItem.Kind == store.KindImage && fullItem.ImagePath != "" {
		previewBmp = a.getOrLoadWidePreviewImage(fullItem.ImagePath)
	}
	imgW, imgH := 0, 0
	if fullItem.Kind == store.KindImage {
		imgW, imgH = a.previewImageDimensions(fullItem.ImagePath, previewBmp)
	}

	pane.Children(func() {
		// 顶部元数据栏：来源图标 + 应用名 · 类型（含图片尺寸） + 右侧时间
		ui.Row(c.Key("wide-preview-meta")).FillWidth().MinHeight(24).AlignItems(ui.Center).Gap(6).Children(func() {
			kindIcon, kindLabel := kindMeta(msgs, fullItem.Kind)
			originName := a.lanOriginDisplayName(fullItem.OriginDeviceID, fullItem.OriginDeviceName)
			if originName != "" {
				ui.Icon(c, kindIcon).FontSize(15).TextColor(t.TextMuted)
			} else if a.settings.ShowSourceIcon {
				if appBmp := a.getOrLoadAppIcon(fullItem.SourcePath); appBmp != nil {
					ui.Image(c, appBmp).Size(16, 16).Fit(ui.Contain).Radius(3)
				} else {
					ui.Icon(c, kindIcon).FontSize(15).TextColor(t.TextMuted)
				}
			} else {
				ui.Icon(c, kindIcon).FontSize(15).TextColor(t.TextMuted)
			}

			sourceName := originName
			if sourceName == "" {
				sourceName = fullItem.SourceApp
			}
			if sourceName == "" {
				sourceName = "Unknown"
			}
			metaText := sourceName + " · " + kindLabel
			if fullItem.Kind == store.KindImage && imgW > 0 && imgH > 0 {
				metaText = fmt.Sprintf("%s  %d × %d", metaText, imgW, imgH)
			}
			ui.Text(c, metaText).FontSize(12.5).FontWeight(500).TextColor(t.TextMuted).SingleLine().Grow(1)

			if ts := formatPreviewTimestamp(c.Locale(), fullItem.UpdatedAt); ts != "" {
				ui.Text(c, ts).FontSize(12).TextColor(t.TextMuted).SingleLine()
			}
		})

		inlineEditing := a.textEditor.open && a.textEditor.itemID == fullItem.ID
		if inlineEditing {
			if c.Shortcut(0, ui.KeyEscape) {
				a.closeTextEditor()
			} else if c.Shortcut(ui.Ctrl, ui.KeyEnter) {
				a.saveTextEditor()
			}
		}

		if inlineEditing {
			m := a.themeMetrics()
			ui.TextArea(c.Key("wide-inline-text-editor"), &a.textEditor.content).
				Bind(&a.textEditor.handle).
				FillWidth().Grow(1).Padding(12, 14).Radius(m.RadiusCard).
				FontSize(14).LineHeight(1.55).
				Background(t.Surface).Border(1, t.Accent.Alpha(0.65)).
				Placeholder(msgs.TextEditorPlaceholder()).
				Label(msgs.TextEditorEditTitle()).
				AutoFocus().
				ObserveInput(func(ev ui.InputEvent) {
					if ev.Kind == ui.InputPointerDown {
						a.activatePanelForInput()
					}
				})
			if a.textEditor.handle.Focused(c) && a.settings.NoFocusMode {
				a.activatePanelForInput()
			}
			a.renderWidePreviewEditToolbar(c)
			return
		}

		// 中间可滚动预览区
		var currentSelectedText string
		ui.Scroll(c.Key("wide-preview-scroll")).TrackScroll(&a.widePreview.scroll).Grow(1).FillWidth().Children(func() {
			ui.Column(c).FillWidth().Padding(4, 2, 8, 2).Gap(10).Children(func() {
				isHiddenSensitive := store.HasSensitiveTag(fullItem.Tags) && !a.sensitive.isRevealed(fullItem.ID)
				if isHiddenSensitive {
					a.widePreview.clearSelection()
					if fullItem.Kind == store.KindImage {
						a.renderSensitiveImageMask(c, t, msgs)
					} else {
						masked := store.MaskSensitiveText(fullItem.Preview, a.settings.SensitiveMaskPrefix, a.settings.SensitiveMaskSuffix, a.settings.SensitiveMaskEmailDomain)
						ui.Text(c, masked).FontSize(14).LineHeight(1.6).TextColor(t.TextMuted)
					}
				} else {
					currentSelectedText = a.renderWidePreviewContent(c, fullItem, previewBmp, imgW, imgH, previewPaneWidth)
				}
			})
		})

		// 右侧标签芯片或内联标签编辑器
		a.renderWidePreviewTags(c, t, fullItem)

		// 底部悬浮卡片式操作栏
		a.renderWidePreviewToolbar(c, fullItem, currentSelectedText)
	})
}

func (a *clipApp) renderWidePreviewEditToolbar(c *ui.Context) {
	t := c.Theme()
	m := a.themeMetrics()
	mo := a.themeMotion()
	msgs := locales.In(c.Locale())
	sa := shadowAlpha(t, 0.08, 0.28)

	ui.Row(c.Key("wide-preview-edit-toolbar")).FillWidth().Padding(8, 12).Gap(8).AlignItems(ui.Center).
		Radius(m.RadiusCard).Background(t.Surface).Border(1, t.Border).
		Shadow(0, 4, 12, 0, ui.RGBA(0, 0, 0, sa)).
		Children(func() {
			ui.Text(c, msgs.TextEditorHint()).Grow(1).Shrink(1).
				FontSize(12).TextColor(t.TextMuted).SingleLine()

			cancelBtn := ui.ButtonBase(c.Key("wide-editor-cancel")).Height(32).Padding(0, 14).Radius(m.RadiusControl).Label(msgs.DialogCancel())
			cancelBg := ui.Transparent
			if cancelBtn.Hovered() {
				cancelBg = t.SurfaceHover
			}
			cancelBtn.Background(cancelBg).Border(1, t.Border.Alpha(0.75)).Transition(mo.Color).
				OnClick(func() {
					a.closeTextEditor()
				}).
				Children(func() {
					ui.Text(c, msgs.DialogCancel()).FontSize(13).FontWeight(500).TextColor(t.TextMuted).SingleLine()
				})

			saveBtn := ui.ButtonBase(c.Key("wide-editor-save")).Height(32).Padding(0, 16).Radius(m.RadiusControl).Label(msgs.TextEditorSave())
			saveBg := t.Accent
			if saveBtn.Pressed() {
				saveBg = t.Accent.Mix(ui.RGB(0, 0, 0), 0.14)
			} else if saveBtn.Hovered() {
				saveBg = t.AccentHover
			}
			saveBtn.Background(saveBg).Transition(mo.Color).
				OnClick(func() {
					a.saveTextEditor()
				}).
				Children(func() {
					ui.Text(c, msgs.TextEditorSave()).FontSize(13).FontWeight(600).TextColor(t.AccentText).SingleLine()
				})
		})
}

func fitImageWidth(imgW, imgH int, bmp *ui.Bitmap, maxW float32) (float32, float32) {
	if (imgW <= 0 || imgH <= 0) && bmp != nil {
		imgW, imgH = bmp.Size()
	}
	if imgW <= 0 || imgH <= 0 {
		return min(220, maxW), 160
	}
	w, h := float32(imgW), float32(imgH)
	if maxW > 0 && w > maxW {
		scale := maxW / w
		w = maxW
		h *= scale
	}
	return max(24, w), max(24, h)
}

func (a *clipApp) renderWidePreviewContent(c *ui.Context, item store.ClipItem, bmp *ui.Bitmap, imgW, imgH int, previewPaneWidth float32) string {
	t := c.Theme()
	m := a.themeMetrics()

	switch item.Kind {
	case store.KindImage:
		maxW := max(180, previewPaneWidth-40)
		ui.Column(c).FillWidth().Center().Children(func() {
			if bmp != nil {
				w, h := fitImageWidth(imgW, imgH, bmp, maxW)
				ui.Image(c, bmp).Size(w, h).Fit(ui.Contain).
					Radius(m.RadiusCard).Border(1, t.Border)
			} else {
				w, h := fitImageWidth(imgW, imgH, nil, maxW)
				ui.Box(c).Size(w, h).Radius(m.RadiusCard).Background(t.SurfaceHover)
			}
		})
		return ""

	case store.KindFile:
		selBox := ui.Column(c.Key(fmt.Sprintf("wide-preview-files-%d", item.ID))).FillWidth().Gap(6).
			Selectable().
			ObserveInput(func(ev ui.InputEvent) {
				if ev.Kind == ui.InputPointerDown {
					a.activatePanelForInput()
				}
			}).
			Children(func() {
				for _, p := range item.Files {
					if p == "" {
						continue
					}
					base := filepath.Base(p)
					dir := filepath.Dir(p)
					ui.Row(c).FillWidth().Padding(8, 10).Gap(8).AlignItems(ui.Center).
						Radius(m.RadiusControl).Background(t.Surface).Border(1, t.Border).Children(func() {
						ui.Icon(c, iconFile).FontSize(16).TextColor(t.TextMuted)
						ui.Column(c).Grow(1).Gap(2).Children(func() {
							ui.Text(c, base).FontSize(13.5).FontWeight(500).TextColor(t.Text).SingleLine()
							ui.Text(c, dir).FontSize(12).TextColor(t.TextMuted).SingleLine()
						})
					})
				}
			})
		return activeSelectedText(selBox)

	case store.KindURL, store.KindRichText, store.KindText, store.KindCode:
		selBox := ui.Column(c.Key(fmt.Sprintf("wide-preview-text-%d", item.ID))).FillWidth().
			Selectable().
			ObserveInput(func(ev ui.InputEvent) {
				if ev.Kind == ui.InputPointerDown {
					a.activatePanelForInput()
				}
			}).
			Children(func() {
				switch item.Kind {
				case store.KindURL:
					fullText := item.Text
					if fullText == "" {
						fullText = item.Preview
					}
					ui.Text(c, fullText).FontSize(14).LineHeight(1.6).TextColor(t.Accent)
				case store.KindRichText:
					if spans := a.getRichPreviewSpans(item, t); len(spans) > 0 {
						ui.RichText(c, spans...).FontSize(14).LineHeight(1.6)
					} else {
						fullText := item.Text
						if fullText == "" {
							fullText = item.Preview
						}
						ui.Text(c, fullText).FontSize(14).LineHeight(1.6).TextColor(t.Text)
					}
				default:
					fullText := item.Text
					if fullText == "" {
						fullText = item.Preview
					}
					txt := ui.Text(c, fullText).FontSize(14).LineHeight(1.6).TextColor(t.Text)
					if item.Kind == store.KindCode {
						txt.FontSize(13).LineHeight(1.55)
					}
				}
			})
		return activeSelectedText(selBox)
	}
	return ""
}

func (a *clipApp) renderWidePreviewToolbar(c *ui.Context, item store.ClipItem, currentSelectedText string) {
	t := c.Theme()
	m := a.themeMetrics()
	mo := a.themeMotion()
	msgs := locales.In(c.Locale())
	sa := shadowAlpha(t, 0.08, 0.28)

	ui.Row(c.Key("wide-preview-toolbar")).FillWidth().Padding(8, 12).Gap(4).AlignItems(ui.Center).
		Radius(m.RadiusCard).Background(t.Surface).Border(1, t.Border).
		Shadow(0, 4, 12, 0, ui.RGBA(0, 0, 0, sa)).
		Children(func() {
			pinLabel := msgs.CardActionPin()
			if item.Pinned {
				pinLabel = msgs.CardMenuUnpin()
			}
			a.renderWidePreviewIconBtn(c, "pin", iconPin, pinLabel, item.Pinned, false, func() {
				a.togglePin(item.ID)
			})
			a.renderWidePreviewIconBtn(c, "tag", iconTag, msgs.CardActionTag(), len(item.Tags) > 0 || a.tags.editingID == item.ID, false, func() {
				a.toggleTagEditor(item.ID)
			})

			if isEditableTextKind(item.Kind) {
				a.renderWidePreviewIconBtn(c, "edit", iconEdit, msgs.CardMenuEditContent(), false, false, func() {
					a.openEditTextEditor(item)
				})
			} else if item.Kind == store.KindRichText {
				plainLabel := msgs.RichMenuPastePlain()
				if a.settings.ClickCopyOnly {
					plainLabel = msgs.RichMenuCopyPlain()
				}
				a.renderWidePreviewIconBtn(c, "plain-paste", iconPlainPaste, plainLabel, false, false, func() {
					a.pasteItem(item, true)
				})
			}

			if item.Kind == store.KindFile && len(nonEmptyPaths(item.Files)) > 1 {
				a.renderWidePreviewFileOpenMenuBtn(c, item, a.isFileMenuOpen(item.ID))
			} else {
				a.renderWidePreviewIconBtn(c, "open", iconOpen, msgs.CardActionOpen(), false, false, func() {
					a.openItem(item)
				})
			}

			if item.Kind == store.KindImage && item.ImagePath != "" {
				a.renderWidePreviewIconBtn(c, "sticker", iconSticker, msgs.CardActionPinSticker(), false, false, func() {
					a.openImageSticker(item)
				})
			}

			if store.HasSensitiveTag(item.Tags) {
				isRevealed := a.sensitive.isRevealed(item.ID)
				eyeIcon := iconEye
				eyeLabel := msgs.CardSensitiveShow()
				if isRevealed {
					eyeIcon = iconEyeOff
					eyeLabel = msgs.CardSensitiveHide()
				}
				a.renderWidePreviewIconBtn(c, "sensitive", eyeIcon, eyeLabel, isRevealed, false, func() {
					a.toggleSensitiveReveal(item.ID)
				})
			}

			a.renderWidePreviewIconBtn(c, "delete", iconTrash, msgs.CardActionDelete(), false, true, func() {
				a.deleteItem(item.ID)
			})

			ui.Box(c).Grow(1)

			primaryBtn := ui.ButtonBase(c.Key("wide-preview-paste-btn")).
				Height(34).Padding(0, 14).Radius(m.RadiusControl)
			if currentSelectedText != "" {
				a.widePreview.selectedItemID = item.ID
				a.widePreview.selectedText = currentSelectedText
			} else if !primaryBtn.Hovered() && !primaryBtn.Pressed() {
				a.widePreview.clearSelection()
			}
			activeSelection := ""
			if a.widePreview.selectedItemID == item.ID {
				activeSelection = a.widePreview.selectedText
			}

			actionLabel := msgs.PreviewActionPaste()
			if activeSelection != "" {
				actionLabel = msgs.PreviewActionPasteSelection()
				if a.settings.ClickCopyOnly {
					actionLabel = msgs.PreviewActionCopySelection()
				}
			} else if a.settings.ClickCopyOnly {
				actionLabel = msgs.PreviewActionCopy()
			}
			primaryBtn.Label(actionLabel)
			btnBg := t.Accent
			if primaryBtn.Pressed() {
				btnBg = t.Accent.Mix(ui.RGB(0, 0, 0), 0.14)
			} else if primaryBtn.Hovered() {
				btnBg = t.Accent.Mix(ui.RGB(255, 255, 255), 0.08)
			}
			primaryBtn.Background(btnBg).Transition(mo.Color).
				OnClick(func() {
					if activeSelection != "" {
						snippet := activeSelection
						a.widePreview.clearSelection()
						a.pasteSelectedSnippet(snippet)
						return
					}
					a.pasteItem(item, false)
				}).
				Children(func() {
					ui.Row(c).Gap(6).AlignItems(ui.Center).Children(func() {
						ui.Icon(c, iconClipboard).FontSize(14).TextColor(t.AccentText)
						ui.Text(c, actionLabel).FontSize(13).FontWeight(600).TextColor(t.AccentText).SingleLine()
					})
				})
		})
}

func (a *clipApp) renderWidePreviewFileOpenMenuBtn(c *ui.Context, item store.ClipItem, active bool) {
	t := c.Theme()
	m := a.themeMetrics()
	mo := a.themeMotion()
	msgs := locales.In(c.Locale())
	label := msgs.CardActionOpenFiles()
	btn := ui.ButtonBase(c.Key("wide-preview-btn-open-files")).Size(32, 32).Center().Radius(m.RadiusControl).Label(label)
	a.attachTooltip(c, btn, label)
	bg := ui.Transparent
	fg := t.TextMuted
	if active {
		bg = t.Accent.Alpha(0.12)
		fg = t.Accent
	} else if btn.Pressed() {
		bg = t.SurfacePressed
		fg = t.Text
	} else if btn.Hovered() {
		bg = t.SurfaceHover
		fg = t.Text
	}
	btn.Background(bg).Transition(mo.Color).
		Children(func() {
			ui.Icon(c, iconOpen).FontSize(16).TextColor(fg)
		}).
		PopoverMenuButton(func(m *ui.Menu) {
			a.buildMultiFileMenu(c, item, m)
		}, ui.PopoverMenuButtonOptions{
			At:    ui.AnchorTopStart,
			Self:  ui.AnchorBottomStart,
			Open:  a.fileMenuOpenPtr(item.ID),
			Panel: a.cardPopoverPanelStyle(c, t, min(fileMenuMultiMaxWidth, a.windowContentWidth(c)-64)),
			Item:  a.cardPopoverItemStyle,
		})
}

func (a *clipApp) renderWidePreviewIconBtn(c *ui.Context, key string, icon *ui.SVG, label string, active, danger bool, onClick func()) {
	t := c.Theme()
	m := a.themeMetrics()
	mo := a.themeMotion()
	btn := ui.ButtonBase(c.Key("wide-preview-btn-"+key)).Size(32, 32).Center().Radius(m.RadiusControl).Label(label)
	a.attachTooltip(c, btn, label)
	bg := ui.Transparent
	fg := t.TextMuted
	if active {
		bg = t.Accent.Alpha(0.12)
		fg = t.Accent
	} else if btn.Pressed() {
		bg = t.SurfacePressed
		fg = t.Text
	} else if btn.Hovered() {
		bg = t.SurfaceHover
		fg = t.Text
		if danger {
			fg = t.Danger
		}
	}
	btn.Background(bg).Transition(mo.Color).OnClick(onClick).Children(func() {
		ui.Icon(c, icon).FontSize(16).TextColor(fg)
	})
}
