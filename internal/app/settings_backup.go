package app

import (
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	"mytiez/internal/store"
	"mytiez/locales"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
)

type backupDialogState struct {
	open       bool
	mode       string // "export" | "import"
	password   string
	importPath string
	busy       bool
	passHandle ui.Handle
}

func (a *clipApp) startExportBackup() {
	if a.backup.busy || a.store == nil {
		return
	}
	a.backup.mode = "export"
	a.backup.password = ""
	a.backup.importPath = ""
	a.backup.open = true
}

func (a *clipApp) startImportBackup() {
	if a.backup.busy || a.store == nil || a.panelWin.pickingApp {
		return
	}
	panel := a.panel
	a.panelWin.pickingApp = true
	go func() {
		paths, err := mygo.Dialog.Open(mygo.OpenDialogOptions{
			Parent: panel,
			Title:  locales.SettingsImportDialogTitle(),
			Filters: []mygo.FileFilter{
				{Name: locales.SettingsBackupFilterZip(), Extensions: []string{"zip"}},
			},
		})
		if panel == nil {
			return
		}
		panel.Update(func() {
			a.panelWin.pickingApp = false
			if err != nil {
				a.setStatus(locales.SettingsImportErr(err.Error()))
				return
			}
			if len(paths) == 0 || strings.TrimSpace(paths[0]) == "" {
				return
			}
			zipPath := paths[0]
			manifest, inspectErr := store.InspectBackupZip(zipPath)
			if inspectErr != nil {
				a.setStatus(locales.SettingsImportErr(inspectErr.Error()))
				return
			}
			if manifest.Encrypted {
				a.backup.mode = "import"
				a.backup.importPath = zipPath
				a.backup.password = ""
				a.backup.open = true
				return
			}
			a.runImportBackup(zipPath, "")
		})
	}()
}

func (a *clipApp) confirmBackupDialog() {
	if a.backup.busy {
		return
	}
	pw := a.backup.password
	mode := a.backup.mode
	importPath := a.backup.importPath
	if mode == "export" {
		a.backup.open = false
		a.backup.password = ""
		a.pickAndExportBackup(pw)
		return
	}
	if mode == "import" && importPath != "" {
		a.runImportBackup(importPath, pw)
	}
}

func (a *clipApp) pickAndExportBackup(password string) {
	if a.backup.busy || a.store == nil || a.panelWin.pickingApp {
		return
	}
	panel := a.panel
	a.panelWin.pickingApp = true
	defaultName := fmt.Sprintf("mytiez-backup-%s.zip", time.Now().Format("20060102-150405"))
	go func() {
		dstPath, err := mygo.Dialog.Save(mygo.SaveDialogOptions{
			Parent:      panel,
			Title:       locales.SettingsExportDialogTitle(),
			DefaultPath: defaultName,
			Filters: []mygo.FileFilter{
				{Name: locales.SettingsBackupFilterZip(), Extensions: []string{"zip"}},
			},
		})
		if panel == nil {
			return
		}
		if err != nil {
			panel.Update(func() {
				a.panelWin.pickingApp = false
				a.setStatus(locales.SettingsExportErr(err.Error()))
			})
			return
		}
		if strings.TrimSpace(dstPath) == "" {
			panel.Update(func() {
				a.panelWin.pickingApp = false
			})
			return
		}
		panel.Update(func() {
			a.panelWin.pickingApp = false
			a.backup.busy = true
		})

		res, exportErr := a.store.ExportBackupZip(dstPath, password)
		panel.Update(func() {
			a.backup.busy = false
			if exportErr != nil {
				a.setStatus(locales.SettingsExportErr(exportErr.Error()))
				return
			}
			a.setStatus(locales.SettingsExportDone(strconv.Itoa(res.ItemCount), strconv.Itoa(res.ImageCount)))
		})
	}()
}

func (a *clipApp) runImportBackup(zipPath, password string) {
	if a.backup.busy || a.store == nil {
		return
	}
	panel := a.panel
	a.backup.busy = true
	go func() {
		res, err := a.store.ImportBackupZip(zipPath, password)
		if panel == nil {
			return
		}
		panel.Update(func() {
			a.backup.busy = false
			if err != nil {
				if errors.Is(err, store.ErrBackupInvalidPassword) {
					a.backup.password = ""
					a.setStatus(locales.SettingsBackupWrongPassword())
					return
				}
				a.backup.open = false
				a.backup.password = ""
				a.setStatus(locales.SettingsImportErr(err.Error()))
				return
			}
			a.backup.open = false
			a.backup.password = ""
			a.backup.importPath = ""
			a.syncQuickPasteHotkeys()
			a.reload()
			a.setStatus(locales.SettingsImportDone(strconv.Itoa(res.Imported), strconv.Itoa(res.Skipped)))
		})
	}()
}

func (a *clipApp) renderBackupDialog(c *ui.Context) {
	if !a.backup.open {
		return
	}
	msgs := locales.In(c.Locale())
	t := c.Theme()

	title := msgs.SettingsExportPasswordTitle()
	desc := msgs.SettingsExportPasswordDesc()
	confirmLabel := msgs.SettingsExportNext()
	if a.backup.mode == "import" {
		title = msgs.SettingsImportPasswordTitle()
		desc = msgs.SettingsImportPasswordDesc()
		confirmLabel = msgs.SettingsImportBtn()
	}

	ui.DialogBase(c, &a.backup.open, func(backdrop, panel ui.Element) {
		backdrop.Background(ui.RGBA(0, 0, 0, 0.4))
		if backdrop.OverlayShortcut(0, ui.KeyEscape) {
			a.backup.open = false
			a.backup.password = ""
			return
		}
		m := a.themeMetrics()
		mo := a.themeMotion()
		room := max(float32(260), a.windowContentWidth(c)-48)
		panel.Width(min(float32(320), room)).
			Padding(18).Gap(10).Radius(m.RadiusCard).
			Background(a.floatingSurface(c, t)).Border(1, t.Border).
			Shadow(0, 10, 30, 0, ui.RGBA(0, 0, 0, shadowAlpha(t, 0.16, 0.4))).
			Children(func() {
				ui.Text(c, title).FontSize(15).FontWeight(600).TextColor(t.Text)
				ui.Text(c, desc).FontSize(12.5).TextColor(t.TextMuted).Wrap()

				ui.Row(c).FillWidth().Height(36).Padding(0, 10).Radius(m.RadiusGroup).
					Background(t.Surface).Border(1, t.Border).AlignItems(ui.Center).
					Children(func() {
						inp := ui.TextInputBase(c, &a.backup.password).Bind(&a.backup.passHandle).
							Grow(1).Password().
							Placeholder(msgs.SettingsBackupPasswordPlaceholder()).
							FontSize(13).TextColor(t.Text).
							AutoFocus()
						if inp.Focused() && a.settings.NoFocusMode {
							a.activatePanelForInput()
						}
						if inp.Submitted() {
							a.confirmBackupDialog()
						}
					})

				ui.Row(c).FillWidth().Justify(ui.End).Gap(8).Margin(4, 0, 0, 0).Children(func() {
					cancelBtn := ui.ButtonBase(c).Height(m.PillHeight).Padding(0, 14).Radius(m.ControlRadius(m.PillHeight)).Label(msgs.DialogCancel())
					cBg := t.Surface
					if cancelBtn.Hovered() {
						cBg = t.SurfaceHover
					}
					cancelBtn.Background(cBg).Border(1, t.Border.Alpha(0.7)).Transition(mo.Color).
						OnClick(func() {
							a.backup.open = false
							a.backup.password = ""
						}).
						Children(func() {
							ui.Text(c, msgs.DialogCancel()).FontSize(13).FontWeight(500).TextColor(t.Text)
						})

					okBtn := ui.ButtonBase(c).Height(m.PillHeight).Padding(0, 14).Radius(m.ControlRadius(m.PillHeight)).Label(confirmLabel)
					oBg := t.Accent
					if okBtn.Hovered() {
						oBg = t.AccentHover
					}
					okBtn.Background(oBg).Transition(mo.Color).
						OnClick(func() {
							a.confirmBackupDialog()
						}).
						Children(func() {
							ui.Text(c, confirmLabel).FontSize(13).FontWeight(500).TextColor(t.AccentText)
						})
				})
			})
	})
}
