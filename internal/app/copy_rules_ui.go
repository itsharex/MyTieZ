package app

import (
	"fmt"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"mytiez/internal/store"
	"mytiez/locales"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
)

type copyRulesUIState struct {
	appInput  string
	appHandle ui.Handle
}

var openAppRuleDialogFn = mygo.Dialog.Open

func (a *clipApp) renderCopyRulesSettings(c *ui.Context, msgs locales.Messages, forceExpand bool) {
	t := c.Theme()
	a.renderSwitchRow(c, msgs.SettingsCopyRules(), msgs.SettingsCopyRulesDesc(), &a.settings.CopyRulesEnabled, func(bool) {
		a.persistSettings()
	})
	if !a.settings.CopyRulesEnabled {
		return
	}

	m := a.themeMetrics()
	mo := a.themeMotion()
	ui.Column(c).FillWidth().Padding(0, 14, 6, 18).Children(func() {
		a.renderPrivacySubgroup(c, "copy-apps", msgs.SettingsCopyAppRules(), msgs.SettingsCopyAppRulesDesc(), &a.expanded.copyRulesApps, forceExpand, func() {
			ui.Column(c).FillWidth().Padding(2, 8, 8, 28).Gap(8).Children(func() {
				// 手动输入进程名快速添加
				ui.Row(c).FillWidth().AlignItems(ui.Center).Gap(6).Children(func() {
					inp := ui.TextInput(c.Key("copy-rule-app-input"), &a.copyRulesUI.appInput).
						Bind(&a.copyRulesUI.appHandle).
						Grow(1).Height(m.PillHeight).Padding(0, 10).Radius(m.RadiusControl).
						FontSize(12.5).Background(t.Background).Border(1, t.Border).
						Placeholder(copyAppInputPlaceholder(msgs)).
						Label(msgs.SettingsCopyAppInputLabel()).
						ObserveInput(func(ev ui.InputEvent) {
							if ev.Kind == ui.InputPointerDown {
								a.activatePanelForInput()
							}
						})
					if inp.Submitted() {
						a.addAppCopyRuleByName(a.copyRulesUI.appInput)
					}

					addBtn := ui.ButtonBase(c.Key("copy-rule-add-btn")).Height(m.PillHeight).Padding(0, 10).
						Radius(m.ControlRadius(m.PillHeight)).Center().Label(msgs.SettingsCopyAppAddBtn())
					addBtn.Background(surfaceBg(t, addBtn.Hovered())).Border(1, t.Border.Alpha(0.7)).
						Transition(mo.Color).
						OnClick(func() {
							a.addAppCopyRuleByName(a.copyRulesUI.appInput)
						}).
						Children(func() {
							ui.Text(c, msgs.SettingsCopyAppAddBtn()).FontSize(12.5).FontWeight(500).TextColor(t.Text).SingleLine()
						})
				})

				// 快捷操作行：选择程序 + 添加常见密码管理器
				ui.Row(c).FillWidth().Wrap().AlignItems(ui.Center).Gap(6).Children(func() {
					pickBtn := ui.ButtonBase(c.Key("copy-rule-pick-exe")).Height(26).Padding(0, 10).
						Radius(m.ControlRadius(26)).Center().Label(msgs.SettingsCopyAppPickBtn())
					pickBtn.Background(surfaceBg(t, pickBtn.Hovered())).Border(1, t.Border.Alpha(0.7)).
						Transition(mo.Color).
						OnClick(func() {
							a.pickAppCopyRuleExe()
						}).
						Children(func() {
							ui.Text(c, msgs.SettingsCopyAppPickBtn()).FontSize(12).FontWeight(500).TextColor(t.Text).SingleLine()
						})

					presetBtn := ui.ButtonBase(c.Key("copy-rule-add-pwdmgrs")).Height(26).Padding(0, 10).
						Radius(m.ControlRadius(26)).Center().Label(msgs.SettingsCopyAppPresetPwdMgr())
					presetBtn.Background(surfaceBg(t, presetBtn.Hovered())).Border(1, t.Border.Alpha(0.7)).
						Transition(mo.Color).
						OnClick(func() {
							a.addCommonPasswordManagerRules()
						}).
						Children(func() {
							ui.Text(c, msgs.SettingsCopyAppPresetPwdMgr()).FontSize(12).FontWeight(500).TextColor(t.TextMuted).SingleLine()
						})
				})

				if len(a.settings.AppCopyRules) == 0 {
					ui.Text(c, msgs.SettingsCopyAppEmpty()).FontSize(12).TextColor(t.TextMuted).Wrap()
					return
				}

				for idx := range a.settings.AppCopyRules {
					rule := a.settings.AppCopyRules[idx]
					ruleID := rule.ID
					a.renderAppCopyRuleCard(c, msgs, idx, ruleID)
				}
			})
		})

		a.renderPrivacySubgroup(c, "copy-cleanup", msgs.SettingsCopyCleanupRules(), msgs.SettingsCopyCleanupRulesDesc(), &a.expanded.copyRulesCleanup, forceExpand, func() {
			ui.Column(c).FillWidth().Padding(2, 8, 8, 28).Gap(6).Children(func() {
				rulesBox := ui.TextArea(c.Key("copy-cleanup-global"), &a.settings.CleanupRules).
					FillWidth().Height(84).Padding(8, 10).Radius(m.RadiusControl).
					FontSize(12.5).Background(t.Background).Border(1, t.Border).
					NoWrap().
					Placeholder(msgs.SettingsCopyCleanupPlaceholder()).
					Label(msgs.SettingsCopyCleanupRules()).
					ObserveInput(func(ev ui.InputEvent) {
						if ev.Kind == ui.InputPointerDown {
							a.activatePanelForInput()
						}
					})
				if rulesBox.Changed() {
					a.schedulePersistSettings()
				}
				a.renderCleanupInvalidHint(c, msgs, a.settings.CleanupRules)
			})
		})
	})
}

func (a *clipApp) renderAppCopyRuleCard(c *ui.Context, msgs locales.Messages, idx int, ruleID string) {
	t := c.Theme()
	m := a.themeMetrics()
	mo := a.themeMotion()
	r := &a.settings.AppCopyRules[idx]
	displayName := r.AppName
	if displayName == "" && r.AppPath != "" {
		displayName = filepath.Base(r.AppPath)
	}

	ui.Column(c.Key("copy-rule-"+ruleID)).FillWidth().Padding(8, 10).Gap(6).Radius(m.RadiusControl).
		Background(t.Background.Alpha(0.7)).Border(1, t.Border.Alpha(0.5)).
		Children(func() {
			ui.Row(c).FillWidth().AlignItems(ui.Center).Gap(6).Children(func() {
				if ui.Checkbox(c.Key("en"), &r.Enabled, "").Label(msgs.SettingsCopyAppToggleA11y(displayName)).Changed() {
					a.persistSettings()
				}

				nameText := ui.Text(c, displayName).Grow(1).Shrink(1).FontSize(12.5).FontWeight(500).
					TextColor(t.Text).SingleLine()
				if r.AppPath != "" {
					a.attachTooltip(c, nameText, r.AppPath)
				} else {
					a.attachTruncatedTooltip(c, nameText, displayName)
				}

				// 动作切换：不记录 / 清洗文本
				isIgnore := r.Action != store.AppCopyActionClean
				actionLabel := msgs.SettingsCopyActionIgnore()
				if !isIgnore {
					actionLabel = msgs.SettingsCopyActionClean()
				}
				actBtn := ui.ButtonBase(c.Key("act")).Height(24).Padding(0, 8).Radius(m.RadiusMicro).Center().
					Label(msgs.SettingsCopyActionToggleA11y(displayName))
				actBg, actBorder, actFg := t.Surface, t.Border.Alpha(0.7), t.Text
				if isIgnore {
					actBg = t.Danger.Alpha(0.12)
					actBorder = t.Danger.Alpha(0.4)
					actFg = t.Danger
				} else {
					actBg = t.Accent.Alpha(0.12)
					actBorder = t.Accent.Alpha(0.4)
					actFg = t.Accent
				}
				if actBtn.Hovered() {
					actBg = actBg.Mix(t.SurfaceHover, 0.25)
				}
				actBtn.Background(actBg).Border(1, actBorder).Transition(mo.Color).
					OnClick(func() {
						a.toggleAppCopyRuleAction(ruleID)
					}).
					Children(func() {
						ui.Text(c, actionLabel).FontSize(11.5).FontWeight(500).TextColor(actFg).SingleLine()
					})

				delBtn := ui.ButtonBase(c.Key("del")).Size(24, 24).Radius(m.RadiusMicro).Center().
					Label(msgs.SettingsCopyAppDeleteA11y(displayName))
				a.attachTooltip(c, delBtn, msgs.CardActionDelete())
				delFg := t.TextMuted
				if delBtn.Hovered() {
					delFg = t.Danger
					delBtn.Background(t.Danger.Alpha(0.1))
				}
				delBtn.Transition(mo.Color).
					OnClick(func() {
						a.deleteAppCopyRule(ruleID)
					}).
					Children(func() {
						ui.Icon(c, iconTrash).FontSize(13).TextColor(delFg)
					})
			})

			if r.Action == store.AppCopyActionClean {
				area := ui.TextArea(c.Key("rules"), &r.CleanupRules).
					FillWidth().Height(62).Padding(6, 8).Radius(m.RadiusMicro).
					FontSize(12).Background(t.Surface).Border(1, t.Border.Alpha(0.7)).
					NoWrap().
					Placeholder(msgs.SettingsCopyCleanupPlaceholder()).
					Label(msgs.SettingsCopyAppCleanupA11y(displayName)).
					ObserveInput(func(ev ui.InputEvent) {
						if ev.Kind == ui.InputPointerDown {
							a.activatePanelForInput()
						}
					})
				if area.Changed() {
					a.schedulePersistSettings()
				}
				a.renderCleanupInvalidHint(c, msgs, r.CleanupRules)
			}
		})
}

func (a *clipApp) renderCleanupInvalidHint(c *ui.Context, msgs locales.Messages, raw string) {
	invalid := store.InvalidCleanupRuleLines(raw)
	if len(invalid) == 0 {
		return
	}
	lineStrs := make([]string, len(invalid))
	for i, ln := range invalid {
		lineStrs[i] = strconv.Itoa(ln)
	}
	ui.Text(c, msgs.SettingsCopyCleanupInvalid(strings.Join(lineStrs, ", "))).
		FontSize(11.5).TextColor(c.Theme().Danger).Wrap()
}

func (a *clipApp) addAppCopyRuleByName(raw string) {
	name := strings.TrimSpace(raw)
	if name == "" {
		return
	}
	a.copyRulesUI.appInput = ""
	a.addAppCopyRule(name, "")
}

func (a *clipApp) addAppCopyRule(appName, appPath string) {
	appName = strings.TrimSpace(appName)
	appPath = strings.TrimSpace(appPath)
	if appName == "" && appPath != "" {
		appName = filepath.Base(appPath)
	}
	if appName == "" && appPath == "" {
		return
	}
	// 避免重复添加同一应用规则
	for _, existing := range a.settings.AppCopyRules {
		if appPath != "" && existing.AppPath != "" && strings.EqualFold(filepath.Clean(existing.AppPath), filepath.Clean(appPath)) {
			return
		}
		if appPath == "" && existing.AppPath == "" && store.SameAppCopyRuleName(existing.AppName, appName) {
			return
		}
	}
	a.settings.AppCopyRules = append(a.settings.AppCopyRules, store.AppCopyRule{
		ID:      fmt.Sprintf("app-%d", time.Now().UnixNano()),
		Enabled: true,
		AppName: appName,
		AppPath: appPath,
		Action:  store.AppCopyActionIgnore,
	})
	a.settings.AppCopyRules = store.NormalizeAppCopyRules(a.settings.AppCopyRules)
	a.persistSettings()
}

func copyAppInputPlaceholder(msgs locales.Messages) string {
	if isDarwin() {
		return msgs.SettingsCopyAppInputPlaceholderMac()
	}
	return msgs.SettingsCopyAppInputPlaceholder()
}

func commonPasswordManagerAppsForOS(goos string) []string {
	if goos == "darwin" {
		return []string{"KeePassXC", "1Password", "Bitwarden", "Passwords"}
	}
	return store.CommonPasswordManagerApps
}

func (a *clipApp) addCommonPasswordManagerRules() {
	changed := false
	for _, name := range commonPasswordManagerAppsForOS(currentOS) {
		exists := false
		for _, existing := range a.settings.AppCopyRules {
			if existing.AppPath == "" && store.SameAppCopyRuleName(existing.AppName, name) {
				exists = true
				break
			}
		}
		if exists {
			continue
		}
		a.settings.AppCopyRules = append(a.settings.AppCopyRules, store.AppCopyRule{
			ID:      fmt.Sprintf("pwd-%s", strings.ToLower(strings.TrimSuffix(name, ".exe"))),
			Enabled: true,
			AppName: name,
			Action:  store.AppCopyActionIgnore,
		})
		changed = true
	}
	if changed {
		a.settings.AppCopyRules = store.NormalizeAppCopyRules(a.settings.AppCopyRules)
		a.persistSettings()
	}
}

func (a *clipApp) toggleAppCopyRuleAction(ruleID string) {
	for i := range a.settings.AppCopyRules {
		if a.settings.AppCopyRules[i].ID == ruleID {
			if a.settings.AppCopyRules[i].Action == store.AppCopyActionClean {
				a.settings.AppCopyRules[i].Action = store.AppCopyActionIgnore
			} else {
				a.settings.AppCopyRules[i].Action = store.AppCopyActionClean
			}
			a.persistSettings()
			return
		}
	}
}

func (a *clipApp) deleteAppCopyRule(ruleID string) {
	for i := range a.settings.AppCopyRules {
		if a.settings.AppCopyRules[i].ID == ruleID {
			a.settings.AppCopyRules = append(a.settings.AppCopyRules[:i], a.settings.AppCopyRules[i+1:]...)
			a.persistSettings()
			return
		}
	}
}

func (a *clipApp) pickAppCopyRuleExe() {
	if a.pickingApp {
		return
	}
	var filters []mygo.FileFilter
	if currentOS == "windows" {
		filters = []mygo.FileFilter{{Name: locales.OpenAppFilterExe(), Extensions: []string{"exe"}}}
	}
	panel := a.panel
	opts := mygo.OpenDialogOptions{
		Parent:  panel,
		Title:   locales.SettingsCopyAppPickTitle(),
		Filters: filters,
	}
	a.pickingApp = true

	apply := func(paths []string, err error) {
		a.pickingApp = false
		if err != nil {
			a.setStatus(locales.OpenAppPickErr(err.Error()))
			return
		}
		if len(paths) == 0 || strings.TrimSpace(paths[0]) == "" {
			return
		}
		p := strings.TrimSpace(paths[0])
		a.addAppCopyRule(filepath.Base(p), p)
	}

	if panel == nil {
		apply(openAppRuleDialogFn(opts))
		return
	}
	go func() {
		paths, err := openAppRuleDialogFn(opts)
		panel.Update(func() { apply(paths, err) })
	}()
}
