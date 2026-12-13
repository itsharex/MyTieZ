package app

import (
	"fmt"
	"math"
	"slices"
	"strconv"
	"strings"

	"mytiez/internal/store"
	"mytiez/internal/sys"
	"mytiez/internal/theme"
	"mytiez/locales"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
)

func (a *clipApp) buildSettingsGroups(c *ui.Context, msgs locales.Messages, searching bool) []settingGroupDef {
	dataDir := ""
	if a.store != nil {
		dataDir = a.store.BaseDir()
	}

	groups := []settingGroupDef{
		a.buildGeneralSettingsGroup(c, msgs),
		a.buildWindowSettingsGroup(c, msgs),
		a.buildShortcutsSettingsGroup(c, msgs),
		a.buildClipboardSettingsGroup(c, msgs),
		a.buildLanSyncSettingsGroup(c, msgs),
		a.buildPrivacySettingsGroup(c, msgs, searching),
		a.buildAppearanceSettingsGroup(c, msgs),
		a.buildListLayoutSettingsGroup(c, msgs),
		a.buildOpenAppsSettingsGroup(c, msgs),
		a.buildDataSettingsGroup(c, msgs, dataDir),
	}
	return filterSettingsGroups(groups)
}

func filterSettingsGroups(groups []settingGroupDef) []settingGroupDef {
	visible := make([]settingGroupDef, 0, len(groups))
	for _, g := range groups {
		entries := make([]settingEntry, 0, len(g.entries))
		for _, e := range g.entries {
			if !e.hidden {
				entries = append(entries, e)
			}
		}
		if len(entries) == 0 {
			continue
		}
		g.entries = entries
		visible = append(visible, g)
	}
	return visible
}

func (a *clipApp) restartAsAdmin(msgs locales.Messages) {
	if !supportsRestartAdmin() {
		return
	}
	if a.quitting || a.adminOps.restarting {
		return
	}
	a.adminOps.restarting = true
	if err := sys.RestartAsAdmin(); err != nil {
		a.adminOps.restarting = false
		a.setStatus(msgs.SettingsRestartAdminErr(err.Error()))
		return
	}
	a.quitApp()
}

// 1. 常规与启动
func (a *clipApp) buildGeneralSettingsGroup(c *ui.Context, msgs locales.Messages) settingGroupDef {
	curLocale := c.Locale()
	return settingGroupDef{
		key:      "general",
		title:    msgs.SettingsGroupGeneral(),
		icon:     iconSliders,
		expanded: &a.expanded.general,
		entries: []settingEntry{
			{
				keywords: []string{msgs.SettingsLanguage(), msgs.SettingsLangZh(), msgs.SettingsLangTw(), msgs.SettingsLangEn(), "language locale 中文 英文"},
				render: func() {
					a.renderChoiceGroup(c, msgs.SettingsLanguage(), []choiceOption{
						{label: msgs.SettingsLangZh(), a11y: msgs.SettingsLangZh(), active: curLocale != "zh-Hant" && curLocale != "en", onClick: func() { a.setLanguage("zh-Hans") }},
						{label: msgs.SettingsLangTw(), a11y: msgs.SettingsLangTw(), active: curLocale == "zh-Hant", onClick: func() { a.setLanguage("zh-Hant") }},
						{label: msgs.SettingsLangEn(), a11y: msgs.SettingsLangEn(), active: curLocale == "en", onClick: func() { a.setLanguage("en") }},
					})
				},
			},
			{
				hidden: isDarwin(),
				keywords: []string{
					msgs.SettingsAutostart(),
					msgs.SettingsAutostartDesc(),
					msgs.SettingsAutostartModeDesc(),
					msgs.SettingsElevatedAutostart(),
					msgs.SettingsAutostartStandard(),
					msgs.SettingsAutostartAdmin(),
					"startup autostart login admin 管理员 自启",
				},
				render: func() { a.renderAutoStartSetting(c, msgs) },
			},
			{
				hidden: !isDarwin(),
				keywords: []string{
					msgs.SettingsAutostart(),
					msgs.SettingsAutostartMacDesc(),
					"startup autostart login 登录 自启",
				},
				render: func() {
					a.renderSwitchRow(c, msgs.SettingsAutostart(), msgs.SettingsAutostartMacDesc(), &a.settings.AutoStart, func(on bool) {
						a.setStandardAutoStart(on)
					})
				},
			},
			{
				hidden:   !supportsHideTrayIcon(),
				keywords: []string{msgs.SettingsHideTrayIcon(), msgs.SettingsHideTrayIconDesc(), "tray 托盘"},
				render: func() {
					a.renderSwitchRow(c, msgs.SettingsHideTrayIcon(), msgs.SettingsHideTrayIconDesc(), &a.settings.HideTrayIcon, func(bool) {
						a.syncTray()
						a.persistSettings()
					})
				},
			},
			{
				hidden:   !supportsRestartAdmin(),
				keywords: []string{msgs.SettingsRestartAdmin(), msgs.SettingsRestartAdminDesc(), msgs.SettingsRestartBtn(), "uac admin 提权 重启"},
				render: func() {
					a.renderSettingRow(c, msgs.SettingsRestartAdmin(), msgs.SettingsRestartAdminDesc(), func() {
						a.renderSettingActionBtn(c, msgs.SettingsRestartBtn(), msgs.SettingsRestartAdmin(), func() {
							a.restartAsAdmin(msgs)
						})
					})
				},
			},
		},
	}
}

// 2. 窗口行为
func (a *clipApp) buildWindowSettingsGroup(c *ui.Context, msgs locales.Messages) settingGroupDef {
	return settingGroupDef{
		key:      "window",
		title:    msgs.SettingsGroupWindow(),
		icon:     iconAppWindow,
		expanded: &a.expanded.window,
		entries: []settingEntry{
			{
				keywords: []string{
					msgs.SettingsFollowMouse(),
					msgs.SettingsFollowMouseDesc(),
					msgs.SettingsAnchorDefault(),
					msgs.SettingsAnchorSideCenter(),
					msgs.SettingsAnchorVerticalCenter(),
					"cursor mouse 鼠标 居中",
				},
				render: func() { a.renderFollowMouseGroup(c, msgs) },
			},
			{
				keywords: []string{msgs.SettingsAutoHide(), "blur hide pin 失焦 隐藏 固定"},
				render: func() {
					a.renderSwitchRow(c, msgs.SettingsAutoHide(), "", &a.settings.AutoHideOnBlur, func(on bool) {
						a.applyAutoHide(on)
						a.persistSettings()
					})
				},
			},
			{
				hidden:   !supportsEdgeDocking(),
				keywords: []string{msgs.SettingsEdgeDocking(), msgs.SettingsEdgeDockingDesc(), "dock edge 贴边 收纳"},
				render: func() {
					a.renderSwitchRow(c, msgs.SettingsEdgeDocking(), msgs.SettingsEdgeDockingDesc(), &a.settings.EdgeDocking, func(bool) {
						a.syncEdgeDocking()
						a.persistSettings()
					})
				},
			},
			{
				hidden:   !supportsNoFocusMode(),
				keywords: []string{msgs.SettingsNoFocusMode(), msgs.SettingsNoFocusModeDesc(), "focus noactivate 焦点"},
				render: func() {
					a.renderSwitchRow(c, msgs.SettingsNoFocusMode(), msgs.SettingsNoFocusModeDesc(), &a.settings.NoFocusMode, func(on bool) {
						a.applyNoFocusMode(on)
						a.persistSettings()
					})
				},
			},
		},
	}
}

// 3. 快捷键
func (a *clipApp) buildShortcutsSettingsGroup(c *ui.Context, msgs locales.Messages) settingGroupDef {
	return settingGroupDef{
		key:      "shortcuts",
		title:    msgs.SettingsGroupShortcuts(),
		icon:     iconKeyboard,
		expanded: &a.expanded.shortcuts,
		entries: []settingEntry{
			{
				section:  msgs.SettingsSectionPanelHotkey(),
				hidden:   !supportsWinVOverride(),
				keywords: []string{msgs.SettingsOverrideWinV(), msgs.SettingsOverrideWinVDesc(), "win+v winv"},
				render: func() {
					a.renderSwitchRow(c, msgs.SettingsOverrideWinV(), msgs.SettingsOverrideWinVDesc(), &a.settings.OverrideWinV, func(on bool) {
						if on {
							a.cancelHotkeyRecording()
						}
						a.applyWinVOverride()
						a.persistSettings()
					})
				},
			},
			{
				section:  msgs.SettingsSectionPanelHotkey(),
				keywords: []string{msgs.SettingsHotkey(), msgs.SettingsHotkeyDesc(), a.settings.Hotkey, formatHotkeyDisplay(a.settings.Hotkey), formatHotkeySymbolsForOS(currentOS, a.settings.Hotkey), "hotkey shortcut 热键"},
				render:   func() { a.renderHotkeyRecorder(c) },
			},
			{
				section:  msgs.SettingsSectionPasteHotkey(),
				keywords: quickPasteKeywords(msgs),
				render: func() {
					a.renderChoiceGroupWithDesc(c, msgs.SettingsQuickPaste(), msgs.SettingsQuickPasteDesc(), a.quickPasteOptions(msgs))
				},
			},
			{
				section:  msgs.SettingsSectionPasteHotkey(),
				keywords: []string{msgs.SettingsGlobalPlainPasteHotkey(), msgs.SettingsGlobalPlainPasteDesc(), a.settings.GlobalPlainPasteHotkey, formatHotkeyDisplay(a.settings.GlobalPlainPasteHotkey), formatHotkeySymbolsForOS(currentOS, a.settings.GlobalPlainPasteHotkey), "plain text 纯文本 去格式"},
				render:   func() { a.renderGlobalPlainPasteHotkeyRecorder(c) },
			},
			{
				section:  msgs.SettingsSectionPasteHotkey(),
				keywords: []string{msgs.SettingsSeqPasteHotkey(), msgs.SettingsSeqPasteHotkeyDesc(), a.settings.SequentialPasteHotkey, formatHotkeyDisplay(a.settings.SequentialPasteHotkey), formatHotkeySymbolsForOS(currentOS, a.settings.SequentialPasteHotkey), "sequential queue 顺序 队列"},
				render:   func() { a.renderSeqPasteHotkeyRecorder(c) },
			},
		},
	}
}

// 4. 剪贴板行为
func (a *clipApp) buildClipboardSettingsGroup(c *ui.Context, msgs locales.Messages) settingGroupDef {
	return settingGroupDef{
		key:      "clipboard",
		title:    msgs.SettingsGroupClipboard(),
		icon:     iconClipboard,
		expanded: &a.expanded.clipboard,
		entries: []settingEntry{
			{
				section:  msgs.SettingsSectionCapture(),
				keywords: []string{msgs.SettingsDeduplicate(), "dedup 去重 重复"},
				render: func() {
					a.renderSwitchRow(c, msgs.SettingsDeduplicate(), "", &a.settings.Deduplicate, func(bool) {
						a.persistSettings()
					})
				},
			},
			{
				section:  msgs.SettingsSectionCapture(),
				keywords: []string{msgs.SettingsCaptureFiles(), "file path 文件 路径"},
				render: func() {
					a.renderSwitchRow(c, msgs.SettingsCaptureFiles(), "", &a.settings.CaptureFiles, func(bool) {
						a.persistSettings()
					})
				},
			},
			{
				section:  msgs.SettingsSectionCapture(),
				keywords: []string{msgs.SettingsCaptureRichText(), "rich text html rtf 富文本 格式"},
				render: func() {
					a.renderSwitchRow(c, msgs.SettingsCaptureRichText(), "", &a.settings.CaptureRichText, func(bool) {
						a.persistSettings()
					})
				},
			},
			{
				section:  msgs.SettingsSectionCapture(),
				keywords: []string{msgs.SettingsMaxHistory(), msgs.SettingsUnlimited(), "200 500 1000 history limit 上限 条数"},
				render: func() {
					a.renderChoiceGroup(c, msgs.SettingsMaxHistory(), []choiceOption{
						{label: "200", a11y: msgs.SettingsLimit200(), active: a.settings.MaxHistory == 200, onClick: func() { a.setMaxHistory(200) }},
						{label: "500", a11y: msgs.SettingsLimit500(), active: a.settings.MaxHistory == 500, onClick: func() { a.setMaxHistory(500) }},
						{label: "1000", a11y: msgs.SettingsLimit1000(), active: a.settings.MaxHistory == 1000, onClick: func() { a.setMaxHistory(1000) }},
						{label: msgs.SettingsUnlimited(), a11y: msgs.SettingsLimitUnlimited(), active: a.settings.MaxHistory == 0, onClick: func() { a.setMaxHistory(0) }},
					})
				},
			},
			{
				section:  msgs.SettingsSectionPasteBehavior(),
				keywords: []string{msgs.SettingsClickCopyOnly(), "copy click 复制"},
				render: func() {
					a.renderSwitchRow(c, msgs.SettingsClickCopyOnly(), "", &a.settings.ClickCopyOnly, func(bool) {
						a.persistSettings()
					})
				},
			},
			{
				section:  msgs.SettingsSectionPasteBehavior(),
				keywords: []string{msgs.SettingsMoveToTop(), "top move 置顶 顶部"},
				render: func() {
					a.renderSwitchRow(c, msgs.SettingsMoveToTop(), "", &a.settings.MoveToTopOnPaste, func(bool) {
						a.persistSettings()
					})
				},
			},
			{
				section:  msgs.SettingsSectionPasteBehavior(),
				keywords: []string{msgs.SettingsDeleteAfterPaste(), "delete remove 阅后即焚 删除"},
				render: func() {
					a.renderSwitchRow(c, msgs.SettingsDeleteAfterPaste(), "", &a.settings.DeleteAfterPaste, func(bool) {
						a.persistSettings()
					})
				},
			},
			{
				section: msgs.SettingsSectionPasteBehavior(),
				hidden:  !supportsPasteMethodChoice(),
				keywords: []string{
					msgs.SettingsPasteMethod(),
					msgs.SettingsPasteMethodAuto(),
					msgs.SettingsPasteMethodShiftInsert(),
					msgs.SettingsPasteMethodCtrlV(),
					msgs.SettingsPasteMethodGameMode(),
					msgs.SettingsPasteMethodAutoDesc(),
					msgs.SettingsPasteMethodShiftInsertDesc(),
					msgs.SettingsPasteMethodCtrlVDesc(),
					msgs.SettingsPasteMethodGameModeDesc(),
					"paste method scheme terminal 游戏 终端",
				},
				render: func() { a.renderPasteMethodGroup(c, msgs) },
			},
			{
				section: msgs.SettingsSectionPasteBehavior(),
				hidden:  !supportsAccessibilityGuide(),
				keywords: []string{
					msgs.SettingsAccessibility(),
					msgs.SettingsAccessibilityGrantedDesc(),
					msgs.SettingsAccessibilityRequiredDesc(),
					msgs.ToastOpenSettings(),
					msgs.SettingsAccessibilityOpenBtn(),
					"accessibility permission 辅助功能 权限 授权",
				},
				render: func() {
					desc := msgs.SettingsAccessibilityRequiredDesc()
					btnLabel := msgs.ToastOpenSettings()
					if hasPastePermissionFn() {
						desc = msgs.SettingsAccessibilityGrantedDesc()
						btnLabel = msgs.SettingsAccessibilityOpenBtn()
					}
					a.renderSettingRow(c, msgs.SettingsAccessibility(), desc, func() {
						a.renderSettingActionBtn(c, btnLabel, msgs.SettingsAccessibility(), a.openAccessibilitySettings)
					})
				},
			},
			{
				section:  msgs.SettingsSectionPasteBehavior(),
				keywords: []string{msgs.SettingsSequentialPaste(), msgs.SettingsSequentialPasteDesc(), "sequential queue 顺序 排队"},
				render: func() {
					a.renderSwitchRow(c, msgs.SettingsSequentialPaste(), msgs.SettingsSequentialPasteDesc(), &a.settings.SequentialPasteEnabled, func(on bool) {
						if !on {
							a.queue.lastWasPaste = false
						}
						a.syncSequentialPasteHotkey()
						if on {
							if hk := strings.TrimSpace(a.settings.SequentialPasteHotkey); hk != "" && a.conflictsWithGlobalHotkey(recordTargetSeqPaste, hk) {
								a.setStatus(locales.SettingsHotkeyOccupied(hk))
							}
						}
						a.persistSettings()
					})
				},
			},
		},
	}
}

// 5. 局域网同步（一级目录）
func (a *clipApp) buildLanSyncSettingsGroup(c *ui.Context, msgs locales.Messages) settingGroupDef {
	return settingGroupDef{
		key:      "lan-sync",
		title:    msgs.SettingsGroupLanSync(),
		icon:     iconLanSync,
		expanded: &a.expanded.lanSync,
		entries: []settingEntry{
			{
				keywords: []string{
					msgs.SettingsGroupLanSync(),
					msgs.SettingsLanSync(),
					msgs.SettingsLanSyncDesc(),
					msgs.SettingsLanSyncWriteClip(),
					msgs.SettingsLanSyncImages(),
					msgs.SettingsLanSyncDeviceName(),
					msgs.SettingsLanSyncListen(),
					msgs.SettingsLanSyncPairSection(),
					msgs.SettingsLanSyncTrustedTitle(),
					"lan sync pair device wifi alias name rename 局域网 同步 配对 设备 别名 显示名 备注",
				},
				render: func() { a.renderLanSyncSettings(c, msgs) },
			},
		},
	}
}

// 5. 隐私与规则
func (a *clipApp) buildPrivacySettingsGroup(c *ui.Context, msgs locales.Messages, searching bool) settingGroupDef {
	return settingGroupDef{
		key:      "privacy",
		title:    msgs.SettingsGroupPrivacyRules(),
		icon:     iconShield,
		expanded: &a.expanded.privacy,
		entries: []settingEntry{
			{
				keywords: []string{
					msgs.SettingsPrivacyProtection(),
					msgs.SettingsPrivacyProtectionDesc(),
					msgs.SettingsPrivacyKinds(),
					msgs.SettingsPrivacyCustomRules(),
					msgs.SettingsMaskPreview(),
					msgs.SettingsMaskPrefix(),
					msgs.SettingsMaskSuffix(),
					msgs.SettingsMaskEmailDomain(),
					msgs.PrivacyKindPhone(),
					msgs.PrivacyKindIDCard(),
					msgs.PrivacyKindEmail(),
					msgs.PrivacyKindURL(),
					msgs.PrivacyKindSecret(),
					msgs.PrivacyKindPassword(),
					"privacy mask sensitive regex url 脱敏 掩码 敏感 密码 密钥 链接 正则",
				},
				render: func() { a.renderPrivacySettings(c, msgs, searching) },
			},
			{
				keywords: []string{
					msgs.SettingsCopyRules(),
					msgs.SettingsCopyRulesDesc(),
					msgs.SettingsCopyAppRules(),
					msgs.SettingsCopyCleanupRules(),
					msgs.SettingsCopyAppPresetPwdMgr(),
					"blacklist ignore clean rule regex 黑名单 忽略 清洗 密码管理器 正则",
				},
				render: func() { a.renderCopyRulesSettings(c, msgs, searching) },
			},
		},
	}
}

// 6. 外观与主题
func (a *clipApp) buildAppearanceSettingsGroup(c *ui.Context, msgs locales.Messages) settingGroupDef {
	return settingGroupDef{
		key:      "appearance",
		title:    msgs.SettingsGroupAppearance(),
		icon:     iconPalette,
		expanded: &a.expanded.appearance,
		entries: []settingEntry{
			{
				section:  msgs.SettingsSectionThemeColors(),
				keywords: append(a.themePresetSearchKeywords(msgs), msgs.SettingsImportBtn(), msgs.SettingsExportBtn(), msgs.SettingsThemeImportA11y(), msgs.SettingsThemeExportA11y(), "import export json 导入 导出"),
				render:   func() { a.renderThemePresetSection(c, msgs) },
			},
			{
				section:  msgs.SettingsSectionThemeColors(),
				keywords: []string{msgs.SettingsAccentColor(), msgs.SettingsAccentCustom(), "accent color 颜色 主题色 取色"},
				render:   func() { a.renderAccentColorSection(c, msgs) },
			},
			{
				section:  msgs.SettingsSectionDisplayLayout(),
				keywords: []string{msgs.SettingsColorMode(), msgs.SettingsColorSystem(), msgs.SettingsColorLight(), msgs.SettingsColorDark(), "theme dark light 深色 浅色 暗黑"},
				render: func() {
					a.renderChoiceGroup(c, msgs.SettingsColorMode(), []choiceOption{
						{label: msgs.SettingsColorSystem(), a11y: msgs.SettingsColorSystemA11y(), active: a.settings.ColorMode == "system", onClick: func() { a.setColorMode("system") }},
						{label: msgs.SettingsColorLight(), a11y: msgs.SettingsColorLightA11y(), active: a.settings.ColorMode == "light", onClick: func() { a.setColorMode("light") }},
						{label: msgs.SettingsColorDark(), a11y: msgs.SettingsColorDarkA11y(), active: a.settings.ColorMode == "dark", onClick: func() { a.setColorMode("dark") }},
					})
				},
			},
			{
				section:  msgs.SettingsSectionDisplayLayout(),
				keywords: []string{msgs.SettingsUIScale(), msgs.SettingsUIScaleDesc(), msgs.SettingsUIScaleAuto(), "scale zoom dpi size 缩放 比例 大小 分辨率"},
				render:   func() { a.renderUIScaleSection(c, msgs) },
			},
			{
				section:  msgs.SettingsSectionDisplayLayout(),
				keywords: []string{msgs.SettingsFont(), a.settings.FontFamily, a.fontSearchText(a.settings.FontFamily), "font typography 字体"},
				render:   func() { a.renderFontPickerSection(c, msgs) },
			},
		},
	}
}

// 7. 列表与卡片
func (a *clipApp) buildListLayoutSettingsGroup(c *ui.Context, msgs locales.Messages) settingGroupDef {
	return settingGroupDef{
		key:      "list-layout",
		title:    msgs.SettingsGroupListLayout(),
		icon:     iconLayoutList,
		expanded: &a.expanded.listLayout,
		entries: []settingEntry{
			{
				keywords: []string{msgs.SettingsCompactMode(), "compact density 紧凑 卡片"},
				render: func() {
					a.renderSwitchRow(c, msgs.SettingsCompactMode(), "", &a.settings.CompactMode, func(bool) {
						a.persistSettings()
					})
				},
			},
			{
				keywords: []string{msgs.SettingsPreviewFade(), msgs.SettingsPreviewFadeDesc(), "fade overflow gradient preview 渐隐 渐变 溢出 预览"},
				render: func() {
					a.renderSwitchRow(c, msgs.SettingsPreviewFade(), msgs.SettingsPreviewFadeDesc(), &a.settings.PreviewFade, func(bool) {
						a.persistSettings()
					})
				},
			},
			{
				keywords: []string{msgs.SettingsPinSearchBox(), msgs.SettingsPinSearchBoxDesc(), "search bar 搜索栏"},
				render: func() {
					a.renderSwitchRow(c, msgs.SettingsPinSearchBox(), msgs.SettingsPinSearchBoxDesc(), &a.settings.PinSearchBox, func(on bool) {
						if on {
							a.scrollUI.controlsCollapsed = false
						} else {
							a.scrollUI.controlsCollapsed = a.defaultControlsCollapsed()
						}
						a.persistSettings()
					})
				},
			},
			{
				keywords: []string{msgs.SettingsScrollTopBtn(), "scroll top 顶部 按钮"},
				render: func() {
					a.renderSwitchRow(c, msgs.SettingsScrollTopBtn(), "", &a.settings.ScrollTopButton, func(bool) {
						a.persistSettings()
					})
				},
			},
			{
				keywords: []string{msgs.SettingsShowSourceIcon(), "source app icon 来源 图标"},
				render: func() {
					a.renderSwitchRow(c, msgs.SettingsShowSourceIcon(), "", &a.settings.ShowSourceIcon, func(bool) {
						a.persistSettings()
					})
				},
			},
			{
				keywords: []string{msgs.SettingsShowAllCardActions(), msgs.SettingsShowAllCardActionsDesc(), "card actions 卡片 操作 按钮"},
				render: func() {
					a.renderSwitchRow(c, msgs.SettingsShowAllCardActions(), msgs.SettingsShowAllCardActionsDesc(), &a.settings.ShowAllCardActions, func(bool) {
						a.persistSettings()
					})
				},
			},
			{
				keywords: []string{msgs.SettingsHideCardActions(), "hover card actions 悬停 卡片 操作"},
				render: func() {
					a.renderSwitchRow(c, msgs.SettingsHideCardActions(), "", &a.settings.HideCardActions, func(bool) {
						a.persistSettings()
					})
				},
			},
		},
	}
}

// 8. 默认打开程序
func (a *clipApp) buildOpenAppsSettingsGroup(c *ui.Context, msgs locales.Messages) settingGroupDef {
	return settingGroupDef{
		key:      "open-apps",
		title:    msgs.SettingsGroupOpenApps(),
		icon:     iconOpen,
		expanded: &a.expanded.openApps,
		entries: []settingEntry{
			{
				keywords: []string{msgs.TabText(), a.settings.OpenAppText, "text editor open 文本 打开"},
				render:   func() { a.renderOpenAppRow(c, msgs.TabText(), &a.settings.OpenAppText) },
			},
			{
				keywords: []string{msgs.TabRichText(), a.settings.OpenAppRichText, "rich text html open 富文本 打开"},
				render:   func() { a.renderOpenAppRow(c, msgs.TabRichText(), &a.settings.OpenAppRichText) },
			},
			{
				keywords: []string{msgs.TabImage(), a.settings.OpenAppImage, "image viewer open 图片 打开"},
				render:   func() { a.renderOpenAppRow(c, msgs.TabImage(), &a.settings.OpenAppImage) },
			},
		},
	}
}

// 9. 数据管理
func (a *clipApp) buildDataSettingsGroup(c *ui.Context, msgs locales.Messages, dataDir string) settingGroupDef {
	return settingGroupDef{
		key:      "data",
		title:    msgs.SettingsGroupData(),
		icon:     iconDatabase,
		expanded: &a.expanded.data,
		entries: []settingEntry{
			{
				keywords: []string{msgs.SettingsDataDir(), msgs.SettingsOpenDir(), dataDir, "storage folder db 存储 目录 数据库"},
				render: func() {
					a.renderSettingRow(c, msgs.SettingsDataDir(), dataDir, func() {
						a.renderSettingActionBtn(c, msgs.SettingsOpenDir(), "", func() {
							if dataDir != "" {
								if err := mygo.Shell.OpenPath(dataDir); err != nil {
									a.setStatus(msgs.SettingsOpenDirErr(err.Error()))
								}
							}
						})
					})
				},
			},
			{
				keywords: []string{msgs.SettingsBackup(), msgs.SettingsExportBtn(), msgs.SettingsImportBtn(), "backup export import zip 备份 导出 导入"},
				render: func() {
					a.renderSettingRow(c, msgs.SettingsBackup(), "", func() {
						ui.Row(c).AlignItems(ui.Center).Gap(6).Children(func() {
							a.renderSettingActionBtn(c, msgs.SettingsExportBtn(), "", a.startExportBackup)
							a.renderSettingActionBtn(c, msgs.SettingsImportBtn(), "", a.startImportBackup)
						})
					})
				},
			},
			{
				keywords: []string{msgs.SettingsClearAll(), msgs.SettingsClearAllBtn(), "clear delete wipe 清空 删除"},
				render: func() {
					a.renderSettingRow(c, msgs.SettingsClearAll(), "", func() {
						a.renderSettingActionBtn(c, msgs.SettingsClearAllBtn(), "", func() {
							a.confirm.clearAll = true
						})
					})
				},
			},
		},
	}
}

func (a *clipApp) renderAutoStartSetting(c *ui.Context, msgs locales.Messages) {
	if !elevatedAutoStartSupportedFn() {
		a.renderSwitchRow(c, msgs.SettingsAutostart(), msgs.SettingsAutostartDesc(), &a.settings.AutoStart, func(on bool) {
			a.setStandardAutoStart(on)
		})
		return
	}
	isAdmin := a.settings.ElevatedAutoStart
	isStd := !isAdmin && a.settings.AutoStart
	isOff := !isAdmin && !a.settings.AutoStart
	a.renderChoiceGridWithDesc(c, msgs.SettingsAutostart(), msgs.SettingsAutostartModeDesc(), 3, []choiceOption{
		{label: msgs.SettingsOff(), a11y: msgs.SettingsAutostartOffA11y(), active: isOff, onClick: func() { a.setAutoStartMode("off") }},
		{label: msgs.SettingsAutostartStandard(), a11y: msgs.SettingsAutostartStandardA11y(), active: isStd, onClick: func() { a.setAutoStartMode("standard") }},
		{label: msgs.SettingsAutostartAdmin(), a11y: msgs.SettingsAutostartAdminA11y(), active: isAdmin, onClick: func() { a.setAutoStartMode("admin") }},
	})
}

func (a *clipApp) setMaxHistory(val int) {
	a.settings.MaxHistory = val
	a.persistSettings()
	if a.store != nil && val > 0 {
		_ = a.store.EnforceLimit(val)
		a.reload()
	}
}

func (a *clipApp) renderFollowMouseGroup(c *ui.Context, msgs locales.Messages) {
	active := a.settings.FollowMouseAnchor
	if active == "" {
		active = "top_left"
	}
	pick := func(follow bool, anchor string) func() {
		return func() {
			if a.settings.FollowMouse == follow && (!follow || a.settings.FollowMouseAnchor == anchor) {
				return
			}
			a.settings.FollowMouse = follow
			if follow {
				a.settings.FollowMouseAnchor = anchor
			}
			a.persistSettings()
		}
	}
	a.renderChoiceGridWithDesc(c, msgs.SettingsFollowMouse(), msgs.SettingsFollowMouseDesc(), 2, []choiceOption{
		{label: msgs.SettingsOff(), a11y: msgs.SettingsOff(), active: !a.settings.FollowMouse, onClick: pick(false, "")},
		{label: msgs.SettingsAnchorDefault(), a11y: msgs.SettingsAnchorDefault(), active: a.settings.FollowMouse && active == "top_left", onClick: pick(true, "top_left")},
		{label: msgs.SettingsAnchorSideCenter(), a11y: msgs.SettingsAnchorSideCenter(), active: a.settings.FollowMouse && active == "side_center", onClick: pick(true, "side_center")},
		{label: msgs.SettingsAnchorVerticalCenter(), a11y: msgs.SettingsAnchorVerticalCenter(), active: a.settings.FollowMouse && active == "vertical_center", onClick: pick(true, "vertical_center")},
	})
}

func quickPasteKeywords(msgs locales.Messages) []string {
	if isDarwin() {
		return []string{msgs.SettingsQuickPaste(), msgs.SettingsQuickPasteDesc(), "Option+1~9", "Ctrl+1~9", "⌥+1~9", "⌃+1~9", "number quick paste pinned 数字 置顶 固定"}
	}
	return []string{msgs.SettingsQuickPaste(), msgs.SettingsQuickPasteDesc(), "Alt+1~9", "Ctrl+1~9", "number quick paste pinned 数字 置顶 固定"}
}

func (a *clipApp) quickPasteOptions(msgs locales.Messages) []choiceOption {
	if isDarwin() {
		return []choiceOption{
			{label: msgs.SettingsQuickPasteOff(), a11y: msgs.SettingsQuickPasteOffA11y(), active: a.settings.QuickPasteModifier == "none", onClick: func() { a.setQuickPasteModifier("none") }},
			{label: "⌥+1~9", a11y: msgs.SettingsQuickPasteOptionA11y(), tooltip: "Option+1~9", active: a.settings.QuickPasteModifier == "alt", onClick: func() { a.setQuickPasteModifier("alt") }},
			{label: "⌃+1~9", a11y: msgs.SettingsQuickPasteCtrlA11y(), tooltip: "Ctrl+1~9", active: a.settings.QuickPasteModifier == "ctrl", onClick: func() { a.setQuickPasteModifier("ctrl") }},
		}
	}
	return []choiceOption{
		{label: msgs.SettingsQuickPasteOff(), a11y: msgs.SettingsQuickPasteOffA11y(), active: a.settings.QuickPasteModifier == "none", onClick: func() { a.setQuickPasteModifier("none") }},
		{label: "Alt+1~9", a11y: msgs.SettingsQuickPasteAltA11y(), active: a.settings.QuickPasteModifier == "alt", onClick: func() { a.setQuickPasteModifier("alt") }},
		{label: "Ctrl+1~9", a11y: msgs.SettingsQuickPasteCtrlA11y(), active: a.settings.QuickPasteModifier == "ctrl", onClick: func() { a.setQuickPasteModifier("ctrl") }},
	}
}

func (a *clipApp) setQuickPasteModifier(mod string) {
	a.applyQuickPasteModifier(mod)
}

func (a *clipApp) setPasteMethod(method string) {
	if !supportsPasteMethodChoice() && method != "ctrl_v" {
		return
	}
	a.settings.PasteMethod = method
	a.persistSettings()
}

func (a *clipApp) renderPasteMethodGroup(c *ui.Context, msgs locales.Messages) {
	desc := msgs.SettingsPasteMethodAutoDesc()
	switch a.settings.PasteMethod {
	case "shift_insert":
		desc = msgs.SettingsPasteMethodShiftInsertDesc()
	case "ctrl_v":
		desc = msgs.SettingsPasteMethodCtrlVDesc()
	case "game_mode":
		desc = msgs.SettingsPasteMethodGameModeDesc()
	}
	opts := []choiceOption{
		{label: msgs.SettingsPasteMethodAuto(), a11y: msgs.SettingsPasteMethodAuto(), tooltip: msgs.SettingsPasteMethodAutoDesc(), active: a.settings.PasteMethod == "auto", onClick: func() { a.setPasteMethod("auto") }},
		{label: msgs.SettingsPasteMethodShiftInsert(), a11y: msgs.SettingsPasteMethodShiftInsert(), tooltip: msgs.SettingsPasteMethodShiftInsertDesc(), active: a.settings.PasteMethod == "shift_insert", onClick: func() { a.setPasteMethod("shift_insert") }},
		{label: msgs.SettingsPasteMethodCtrlV(), a11y: msgs.SettingsPasteMethodCtrlV(), tooltip: msgs.SettingsPasteMethodCtrlVDesc(), active: a.settings.PasteMethod == "ctrl_v", onClick: func() { a.setPasteMethod("ctrl_v") }},
		{label: msgs.SettingsPasteMethodGameMode(), a11y: msgs.SettingsPasteMethodGameMode(), tooltip: msgs.SettingsPasteMethodGameModeDesc(), active: a.settings.PasteMethod == "game_mode", onClick: func() { a.setPasteMethod("game_mode") }},
	}
	a.renderChoiceGridWithDesc(c, msgs.SettingsPasteMethod(), desc, 2, opts)
}

func (a *clipApp) renderPrivacySettings(c *ui.Context, msgs locales.Messages, forceExpand bool) {
	t := c.Theme()
	a.renderSwitchRow(c, msgs.SettingsPrivacyProtection(), msgs.SettingsPrivacyProtectionDesc(), &a.settings.PrivacyProtection, func(bool) {
		a.persistSettings()
	})
	if !a.settings.PrivacyProtection {
		return
	}

	kindLabels := map[string]string{
		"phone":    msgs.PrivacyKindPhone(),
		"idcard":   msgs.PrivacyKindIDCard(),
		"email":    msgs.PrivacyKindEmail(),
		"url":      msgs.PrivacyKindURL(),
		"secret":   msgs.PrivacyKindSecret(),
		"password": msgs.PrivacyKindPassword(),
	}

	ui.Column(c).FillWidth().Padding(0, 14, 6, 18).Children(func() {
		a.renderPrivacySubgroup(c, "kinds", msgs.SettingsPrivacyKinds(), "", &a.expanded.privacyKinds, forceExpand, func() {
			ui.Row(c).FillWidth().Padding(2, 8, 8, 28).Gap(12).Wrap().Children(func() {
				for _, k := range store.AllPrivacyKinds {
					kind := k
					label := kindLabels[kind]
					checked := slices.Contains(a.settings.PrivacyKinds, kind)
					ui.ButtonBase(c).Row().AlignItems(ui.Center).Gap(6).Label(label).
						OnClick(func() { a.togglePrivacyKind(kind) }).
						Children(func() {
							boxBg, boxBorder := t.Background, t.Border
							if checked {
								boxBg, boxBorder = t.Accent, t.Accent
							}
							ui.Box(c).Size(15, 15).Center().Radius(4).
								Background(boxBg).Border(1, boxBorder).Transition(a.themeMotion().Color).
								Children(func() {
									if checked {
										ui.Text(c, "✓").FontSize(10).Bold().TextColor(t.AccentText)
									}
								})
							ui.Text(c, label).FontSize(12.5).TextColor(t.Text).SingleLine()
						})
				}
			})
		})

		a.renderPrivacySubgroup(c, "rules", msgs.SettingsPrivacyCustomRules(), msgs.SettingsPrivacyCustomRulesDesc(), &a.expanded.privacyRules, forceExpand, func() {
			ui.Column(c).FillWidth().Padding(2, 8, 8, 28).Gap(6).Children(func() {
				rulesBox := ui.TextArea(c, &a.settings.PrivacyCustomRules).
					FillWidth().Height(72).Padding(8, 10).Radius(a.themeMetrics().RadiusControl).
					FontSize(12.5).Background(t.Background).Border(1, t.Border).
					NoWrap().
					Placeholder(msgs.SettingsPrivacyCustomRulesPlaceholder()).
					Label(msgs.SettingsPrivacyCustomRules()).
					ObserveInput(func(ev ui.InputEvent) {
						if ev.Kind == ui.InputPointerDown {
							a.activatePanelForInput()
						}
					})
				if rulesBox.Changed() {
					a.schedulePersistSettings()
				}
				if invalid := store.InvalidCustomRuleLines(a.settings.PrivacyCustomRules); len(invalid) > 0 {
					lineStrs := make([]string, len(invalid))
					for i, ln := range invalid {
						lineStrs[i] = strconv.Itoa(ln)
					}
					ui.Text(c, msgs.SettingsPrivacyCustomRulesInvalid(strings.Join(lineStrs, ", "))).
						FontSize(11.5).TextColor(t.Danger).Wrap()
				}
			})
		})

		a.renderPrivacySubgroup(c, "masking", msgs.SettingsMaskPreview(), "", &a.expanded.privacyMasking, forceExpand, func() {
			ui.Column(c).FillWidth().Padding(2, 8, 6, 28).Gap(6).Children(func() {
				a.renderNumberStepperRow(c, msgs.SettingsMaskPrefix(), &a.settings.SensitiveMaskPrefix, 0, 12, func() {
					a.persistSettings()
				})
				a.renderNumberStepperRow(c, msgs.SettingsMaskSuffix(), &a.settings.SensitiveMaskSuffix, 0, 12, func() {
					a.persistSettings()
				})
				ui.Row(c).FillWidth().MinHeight(30).AlignItems(ui.Center).Justify(ui.SpaceBetween).Gap(8).Children(func() {
					ui.Text(c, msgs.SettingsMaskEmailDomain()).FontSize(12.5).TextColor(t.Text).SingleLine()
					if ui.Checkbox(c, &a.settings.SensitiveMaskEmailDomain, "").Label(msgs.SettingsMaskEmailDomain()).Changed() {
						a.persistSettings()
					}
				})
			})
		})
	})
}

func (a *clipApp) togglePrivacyKind(kind string) {
	if idx := slices.Index(a.settings.PrivacyKinds, kind); idx >= 0 {
		a.settings.PrivacyKinds = slices.Delete(a.settings.PrivacyKinds, idx, idx+1)
	} else {
		a.settings.PrivacyKinds = append(a.settings.PrivacyKinds, kind)
	}
	a.persistSettings()
}

func (a *clipApp) setLanguage(locale string) {
	if mygo.App.IsReady() {
		mygo.App.SetLocale(locale)
	}
}

func (a *clipApp) setColorMode(mode string) {
	if a.settings.ColorMode == mode {
		return
	}
	a.settings.ColorMode = mode
	a.applyColorMode()
	a.persistSettings()
}

func (a *clipApp) setTheme(id string) {
	p, ok := a.findThemePreset(id)
	if !ok {
		p = theme.All[0]
	}
	if a.settings.Theme == p.ID {
		return
	}
	a.settings.Theme = p.ID
	a.themeCache.presetValid = false
	a.themeCache.metricsValid = false
	a.themeCache.resolvedValid = false
	a.richCache.clear()
	a.tags.clearRenderCache()
	a.applyBackdrop()
	a.invalidateStickers()
	a.persistSettings()
}

type uiScaleSliderState struct {
	dragging     bool
	draft        float64
	autoScale    float32
	stopDisplays func()
}

func (a *clipApp) setUIScale(scale float32) {
	a.settingsWide.activeKey = "appearance"
	if scale > 0 {
		scale = max(0.70, min(scale, 1.30))
	} else {
		scale = 0
	}
	if a.settings.UIScale == scale {
		return
	}
	a.settings.UIScale = scale
	a.persistSettings()
}

func (a *clipApp) renderUIScaleSection(c *ui.Context, msgs locales.Messages) {
	t := c.Theme()
	m := a.themeMetrics()
	mo := a.themeMotion()
	isAuto := a.settings.UIScale <= 0
	if !a.uiScale.dragging {
		a.uiScale.draft = math.Round(float64(a.effectiveUIScale(c)) * 100)
	}
	pct := int(math.Round(a.uiScale.draft))
	badgeText := fmt.Sprintf("%d%%", pct)
	if isAuto && !a.uiScale.dragging {
		badgeText = fmt.Sprintf("%s · %d%%", msgs.SettingsUIScaleAuto(), pct)
	}

	ui.Column(c).FillWidth().Padding(8, 16).Gap(6).Children(func() {
		ui.Row(c).FillWidth().MinHeight(24).AlignItems(ui.Center).Justify(ui.SpaceBetween).Gap(8).Children(func() {
			a.renderSettingTitle(c, msgs.SettingsUIScale(), msgs.SettingsUIScaleDesc())
			ui.Row(c).AlignItems(ui.Center).Gap(6).Children(func() {
				ui.Text(c, badgeText).FontSize(12).FontWeight(600).FontFeatures("tnum").TextColor(t.TextMuted).SingleLine()
				autoBtn := ui.ButtonBase(c.Key("ui-scale-auto")).Height(22).Padding(0, 8).Radius(m.ControlRadius(22)).
					Center().Label(msgs.SettingsUIScaleAuto())
				bg, border, fg := t.Surface, t.Border.Alpha(0.7), t.TextMuted
				if isAuto {
					bg, border, fg = t.Accent, t.Accent, t.AccentText
				} else if autoBtn.Hovered() {
					bg, border, fg = t.SurfaceHover, t.Border, t.Text
				}
				autoBtn.Background(bg).Border(1, border).Transition(mo.Color).
					OnClick(func() {
						a.uiScale.dragging = false
						a.setUIScale(0)
					}).
					Children(func() {
						ui.Text(c, msgs.SettingsUIScaleAuto()).FontSize(11.5).FontWeight(500).TextColor(fg).SingleLine()
					})
			})
		})

		sl := ui.Slider(c.Key("ui-scale-slider"), &a.uiScale.draft, 70, 130).
			FillWidth().Label(msgs.SettingsUIScale())
		if sl.Pressed() {
			a.uiScale.dragging = true
			a.settingsWide.activeKey = "appearance"
		} else if a.uiScale.dragging {
			a.uiScale.dragging = false
			a.setUIScale(float32(math.Round(a.uiScale.draft)) / 100)
		} else if sl.Changed() {
			a.setUIScale(float32(math.Round(a.uiScale.draft)) / 100)
		}

		// 左右两侧使用等宽占位，确保 70%–130% 正中点（100%）与滑块中点严格对齐
		ui.Row(c).FillWidth().AlignItems(ui.Center).Children(func() {
			ui.Row(c).Width(44).Justify(ui.Start).Children(func() {
				ui.Text(c, "70%").FontSize(11).FontFeatures("tnum").TextColor(t.TextMuted)
			})
			ui.Row(c).Grow(1).Center().Children(func() {
				reset100 := ui.ButtonBase(c.Key("ui-scale-100")).Padding(1, 6).Radius(m.RadiusMicro).Label("100%")
				if reset100.Hovered() {
					reset100.Background(t.SurfaceHover)
				}
				reset100.OnClick(func() {
					a.uiScale.dragging = false
					a.setUIScale(1.0)
				}).Children(func() {
					ui.Text(c, "100%").FontSize(11).FontFeatures("tnum").TextColor(t.TextMuted)
				})
			})
			ui.Row(c).Width(44).Justify(ui.End).Children(func() {
				ui.Text(c, "130%").FontSize(11).FontFeatures("tnum").TextColor(t.TextMuted)
			})
		})
	})
}

func (a *clipApp) themePresetSearchKeywords(msgs locales.Messages) []string {
	themes := a.allThemes()
	kw := make([]string, 0, len(themes)*3+2)
	kw = append(kw, msgs.SettingsTheme(), "theme preset style skin 主题 皮肤 配色")
	for _, p := range themes {
		kw = append(kw, p.Name(msgs), p.ID, p.Keywords)
	}
	return kw
}

func (a *clipApp) renderCompactSectionBtn(c *ui.Context, text, a11y string, onClick func()) {
	t := c.Theme()
	m := a.themeMetrics()
	mo := a.themeMotion()
	if a11y == "" {
		a11y = text
	}
	btn := ui.ButtonBase(c).Height(22).Padding(0, 8).Radius(m.ControlRadius(22)).Center().Label(a11y)
	if a11y != text {
		a.attachTooltip(c, btn, a11y)
	}
	bg, border, fg := t.Surface, t.Border.Alpha(0.7), t.TextMuted
	if btn.Hovered() {
		bg, border, fg = t.SurfaceHover, t.Border, t.Text
	}
	btn.Background(bg).Border(1, border).Transition(mo.Color).
		OnClick(onClick).
		Children(func() {
			ui.Text(c, text).FontSize(11.5).FontWeight(500).TextColor(fg).SingleLine()
		})
}

func (a *clipApp) renderThemePresetSection(c *ui.Context, msgs locales.Messages) {
	t := c.Theme()
	curID := a.activePreset().ID
	themes := a.allThemes()
	ui.Column(c).FillWidth().Padding(8, 16).Gap(8).Children(func() {
		ui.Row(c).FillWidth().MinHeight(24).AlignItems(ui.Center).Justify(ui.SpaceBetween).Gap(8).Children(func() {
			a.renderSettingTitle(c, msgs.SettingsTheme(), "")
			ui.Row(c).AlignItems(ui.Center).Gap(6).Children(func() {
				a.renderCompactSectionBtn(c, msgs.SettingsImportBtn(), msgs.SettingsThemeImportA11y(), func() {
					a.startImportTheme(msgs)
				})
				a.renderCompactSectionBtn(c, msgs.SettingsExportBtn(), msgs.SettingsThemeExportA11y(), func() {
					a.startExportTheme(msgs)
				})
			})
		})
		ui.Column(c).FillWidth().Gap(8).Children(func() {
			for start := 0; start < len(themes); start += 2 {
				end := min(start+2, len(themes))
				ui.Row(c).FillWidth().Gap(8).Children(func() {
					for _, p := range themes[start:end] {
						preset := p
						ui.Box(c).Grow(1).Shrink(0).Basis(0).MinWidth(0).Children(func() {
							a.renderThemePresetCard(c, msgs, t, preset, curID == preset.ID)
						})
					}
					for empty := end - start; empty < 2; empty++ {
						ui.Box(c).Grow(1).Shrink(0).Basis(0).MinWidth(0).Height(62)
					}
				})
			}
		})
	})
}

func (a *clipApp) renderThemePresetCard(c *ui.Context, msgs locales.Messages, t *ui.Theme, preset theme.Preset, active bool) {
	name := preset.Name(msgs)
	preview := preset.ThemeFor(t.Dark)
	mo := a.themeMotion()
	wrap := ui.Box(c.Key("theme-card-wrap-" + preset.ID)).FillWidth().MinWidth(0).Height(62)
	hovered := wrap.Hovered()
	wrap.Children(func() {
		card := ui.ButtonBase(c.Key("theme-card-"+preset.ID)).
			Fill().MinWidth(0).Padding(8, 10).Radius(preset.Metrics.RadiusGroup).
			Column().Justify(ui.SpaceBetween).Cursor(ui.CursorPointer).
			Label(msgs.SettingsThemeCardA11y(name))

		borderW, borderCol := float32(1), preview.Border
		if active {
			borderW, borderCol = 2, t.Accent
		} else if hovered {
			borderW, borderCol = 1.5, preview.Accent.Alpha(0.65)
		}
		card.Background(preview.Background).Border(borderW, borderCol).Transition(mo.Color)
		if preset.UsesVibrancy() {
			sheenFrom := ui.RGBA(255, 255, 255, 0.34)
			if t.Dark {
				sheenFrom = ui.RGBA(255, 255, 255, 0.12)
			}
			sheenTo := preview.Accent.Alpha(0.08)
			rCard := preset.Metrics.RadiusGroup
			card.Draw(func(p *ui.Painter, r ui.Rect) {
				p.FillGradient(r, ui.LinearGradient{
					From:  sheenFrom,
					To:    sheenTo,
					Angle: 135,
					Oklab: true,
				}, rCard)
			})
		}
		card.OnClick(func() { a.setTheme(preset.ID) }).
			Children(func() {
				ui.Row(c).FillWidth().AlignItems(ui.Center).Justify(ui.SpaceBetween).Gap(4).Children(func() {
					ui.Text(c, name).FontSize(12.5).FontWeight(600).TextColor(preview.Text).SingleLine().Shrink(1)
					if active || (!preset.Builtin && hovered) {
						ui.Row(c).AlignItems(ui.Center).Gap(4).Shrink(0).Children(func() {
							if !preset.Builtin && hovered {
								ui.Box(c).Size(18, 14).Shrink(0)
							}
							if active {
								ui.Box(c).Size(14, 14).Radius(7).Shrink(0).Center().
									Background(preview.Accent).
									Children(func() {
										ui.Text(c, "✓").FontSize(9).Bold().TextColor(preview.AccentText)
									})
							}
						})
					}
				})
				ui.Row(c).FillWidth().Height(20).Padding(0, 6).Radius(preset.Metrics.RadiusMicro).AlignItems(ui.Center).Gap(5).
					Background(preview.Surface).Border(1, preview.Border.Alpha(0.75)).
					Children(func() {
						swatches := [4]ui.Color{preview.Accent, preview.Text, preview.TextMuted, preview.Danger}
						for _, sw := range swatches {
							ui.Box(c).Size(9, 9).Radius(4.5).Background(sw)
						}
					})
			})

		if !preset.Builtin && hovered {
			delLabel := msgs.SettingsThemeDeleteA11y(name)
			rightOffset := float32(10)
			if active {
				rightOffset = 28
			}
			delRadius := preset.Metrics.RadiusMicro
			if preset.Metrics.PillControls || delRadius > 9 {
				delRadius = 9
			}
			delBtn := ui.ButtonBase(c.Key("theme-delete-"+preset.ID)).
				Absolute().Top(7).Right(rightOffset).Size(18, 18).Radius(delRadius).Center().
				Cursor(ui.CursorPointer).Label(delLabel)
			a.attachTooltip(c, delBtn, delLabel)
			delBg := preview.Surface.Alpha(0.85)
			delBorder := preview.Border.Alpha(0.65)
			delFg := preview.TextMuted
			if delBtn.Hovered() {
				delBg = preview.Danger.Alpha(0.14)
				if preview.Dark {
					delBg = preview.Danger.Alpha(0.22)
				}
				delBorder = preview.Danger.Alpha(0.55)
				delFg = preview.Danger
			}
			delBtn.Background(delBg).Border(1, delBorder).Transition(mo.Color).
				OnClick(func() { a.deleteCustomTheme(preset.ID, msgs) }).
				Children(func() {
					ui.Icon(c, iconTrash).FontSize(11).TextColor(delFg)
				})
		}
	})
}

func (a *clipApp) setAccentColor(hex string) {
	a.settings.AccentColor = store.NormalizeHexColor(hex)
	a.richCache.clear()
	a.invalidateStickers()
	a.persistSettings()
}

func (a *clipApp) renderAccentColorSection(c *ui.Context, msgs locales.Messages) {
	t := c.Theme()
	m := a.themeMetrics()
	mo := a.themeMotion()
	themeAccent := a.activeThemeBase(t.Dark).Accent
	type accentPreset struct {
		hex   string
		color ui.Color
		a11y  string
	}
	presets := []accentPreset{
		{hex: "", color: themeAccent, a11y: msgs.SettingsAccentDefault()},
		{hex: "#6366f1", color: ui.Hex("#6366f1"), a11y: msgs.SettingsAccentSwatchA11y("#6366f1")},
		{hex: "#8b5cf6", color: ui.Hex("#8b5cf6"), a11y: msgs.SettingsAccentSwatchA11y("#8b5cf6")},
		{hex: "#ec4899", color: ui.Hex("#ec4899"), a11y: msgs.SettingsAccentSwatchA11y("#ec4899")},
		{hex: "#ef4444", color: ui.Hex("#ef4444"), a11y: msgs.SettingsAccentSwatchA11y("#ef4444")},
		{hex: "#f59e0b", color: ui.Hex("#f59e0b"), a11y: msgs.SettingsAccentSwatchA11y("#f59e0b")},
		{hex: "#3b82f6", color: ui.Hex("#3b82f6"), a11y: msgs.SettingsAccentSwatchA11y("#3b82f6")},
	}

	curHex := store.NormalizeHexColor(a.settings.AccentColor)
	isPreset := false
	for _, preset := range presets {
		if curHex == preset.hex {
			isPreset = true
			break
		}
	}

	ui.Column(c).FillWidth().Padding(8, 16).Gap(10).Children(func() {
		// 第一行：固定 24px 高度，防止「恢复默认」显隐引起高度跳动
		ui.Row(c).FillWidth().Height(24).AlignItems(ui.Center).Justify(ui.SpaceBetween).Gap(8).Children(func() {
			a.renderSettingTitle(c, msgs.SettingsAccentColor(), "")
			if curHex != "" {
				resetBtn := ui.ButtonBase(c).Height(22).Padding(0, 6).Radius(m.RadiusMicro).Center().
					Label(msgs.SettingsAccentReset())
				bg := ui.Transparent
				if resetBtn.Hovered() {
					bg = t.SurfaceHover
				}
				resetBtn.Background(bg).Transition(mo.Color).
					OnClick(func() { a.setAccentColor("") }).
					Children(func() {
						ui.Text(c, msgs.SettingsAccentReset()).FontSize(12).FontWeight(500).TextColor(t.TextMuted).SingleLine()
					})
			}
		})

		// 第二行：7 个精选预设色卡 + 第 8 个彩虹取色盘按钮
		ui.Row(c).FillWidth().Justify(ui.SpaceBetween).AlignItems(ui.Center).Children(func() {
			for _, preset := range presets {
				item := preset
				selected := curHex == item.hex
				btn := ui.ButtonBase(c).Size(28, 28).Radius(14).Center().Label(item.a11y)
				a.attachTooltip(c, btn, item.a11y)
				ringColor := ui.Transparent
				if selected {
					ringColor = t.Text
				} else if btn.Hovered() {
					ringColor = t.Border
				}
				btn.Border(1.5, ringColor).Transition(mo.Color).
					OnClick(func() { a.setAccentColor(item.hex) }).
					Children(func() {
						ui.Box(c).Size(20, 20).Radius(10).
							Background(item.color).Border(1, t.Text.Alpha(0.12))
					})
			}

			// 第 8 个：彩虹渐变圆点（仅自定义非预设色时显示高亮圈，避免出现双圈）
			customBtn := ui.ButtonBase(c).Size(28, 28).Radius(14).Center().Label(msgs.SettingsAccentCustom())
			a.attachTooltip(c, customBtn, msgs.SettingsAccentCustom())
			customRing := ui.Transparent
			if !isPreset {
				customRing = t.Text
			} else if a.expanded.accentPicker || customBtn.Hovered() {
				customRing = t.Border
			}
			customBtn.Border(1.5, customRing).Transition(mo.Color).
				OnClick(func() { a.expanded.accentPicker = !a.expanded.accentPicker }).
				Children(func() {
					ui.Box(c).Size(20, 20).Radius(10).Border(1, t.Text.Alpha(0.15)).
						Draw(func(p *ui.Painter, r ui.Rect) {
							p.FillGradient(r, ui.LinearGradient{
								From:  ui.Hex("#fb7185"),
								To:    ui.Hex("#38bdf8"),
								Angle: 135,
							}, r.W/2)
						})
				})
		})

		// 第三部分：就地展开紧凑取色盘
		if a.expanded.accentPicker {
			a.renderCompactAccentPicker(c)
		}
	})
}

func (a *clipApp) renderOpenAppRow(c *ui.Context, title string, target *string) {
	t := c.Theme()
	msgs := locales.In(c.Locale())
	current := ""
	if target != nil {
		current = *target
	}
	a.renderSettingRow(c, title, "", func() {
		ui.Row(c).AlignItems(ui.Center).Gap(6).Children(func() {
			displayName := openAppDisplayName(msgs, current)
			appText := ui.Text(c, displayName).MaxWidth(120).FontSize(12).TextColor(t.TextMuted).SingleLine()
			if current != "" {
				a.attachTooltip(c, appText, current)
			}
			if current != "" {
				a.renderSettingIconBtn(c, iconRotateCcw, msgs.OpenAppResetA11y(title), msgs.OpenAppResetBtn(), func() {
					if target != nil {
						*target = ""
						a.persistSettings()
					}
				})
			}
			a.renderSettingActionBtn(c, msgs.OpenAppPickBtn(), msgs.OpenAppPickA11y(title), func() {
				a.pickOpenApp(title, target)
			})
		})
	})
}

func (a *clipApp) renderHotkeyRecorder(c *ui.Context) {
	msgs := locales.In(c.Locale())
	defaultHotkey := store.DefaultSettings().Hotkey
	a.renderHotkeyRecorderRow(c, hotkeyRecorderSpec{
		key:           "hotkey-recorder",
		target:        recordTargetGlobal,
		handle:        &a.hotkeyRec.globalHandle,
		title:         msgs.SettingsHotkey(),
		desc:          msgs.SettingsHotkeyDesc(),
		recordingDesc: msgs.SettingsHotkeyDescRecording(),
		current:       a.settings.Hotkey,
		emptyLabel:    defaultHotkey,
		emptyIsCombo:  true,
		recA11y:       msgs.SettingsHotkeyRecA11y(),
		muted:         supportsWinVOverride() && a.settings.OverrideWinV,
		canReset:      a.settings.Hotkey != defaultHotkey,
		resetIcon:     iconRotateCcw,
		resetA11y:     msgs.SettingsHotkeyResetA11y(),
		resetTooltip:  msgs.SettingsHotkeyReset(),
		onReset:       func() { a.applyHotkey(defaultHotkey) },
		onStart:       a.startHotkeyRecording,
	})
}

func (a *clipApp) renderGlobalPlainPasteHotkeyRecorder(c *ui.Context) {
	msgs := locales.In(c.Locale())
	a.renderHotkeyRecorderRow(c, hotkeyRecorderSpec{
		key:           "global-plain-paste-recorder",
		target:        recordTargetGlobalPlain,
		handle:        &a.hotkeyRec.globalPlainHandle,
		title:         msgs.SettingsGlobalPlainPasteHotkey(),
		desc:          msgs.SettingsGlobalPlainPasteDesc(),
		recordingDesc: msgs.SettingsOptionalHotkeyDescRecording(),
		current:       a.settings.GlobalPlainPasteHotkey,
		emptyLabel:    msgs.SettingsQuickPasteOff(),
		recA11y:       msgs.SettingsGlobalPlainPasteRecA11y(),
		canReset:      a.settings.GlobalPlainPasteHotkey != "",
		resetIcon:     iconClear,
		resetA11y:     msgs.SettingsGlobalPlainPasteClearA11y(),
		resetTooltip:  msgs.SettingsQuickPasteOff(),
		onReset:       func() { a.applyGlobalPlainPasteHotkey("") },
		onStart:       a.startGlobalPlainHotkeyRecording,
	})
}

func (a *clipApp) renderSeqPasteHotkeyRecorder(c *ui.Context) {
	msgs := locales.In(c.Locale())
	defaultHotkey := store.DefaultSettings().SequentialPasteHotkey
	a.renderHotkeyRecorderRow(c, hotkeyRecorderSpec{
		key:           "seq-paste-hotkey-recorder",
		target:        recordTargetSeqPaste,
		handle:        &a.hotkeyRec.seqHandle,
		title:         msgs.SettingsSeqPasteHotkey(),
		desc:          msgs.SettingsSeqPasteHotkeyDesc(),
		recordingDesc: msgs.SettingsOptionalHotkeyDescRecording(),
		current:       a.settings.SequentialPasteHotkey,
		emptyLabel:    msgs.SettingsQuickPasteOff(),
		recA11y:       msgs.SettingsSeqPasteRecA11y(),
		canReset:      a.settings.SequentialPasteHotkey != defaultHotkey,
		resetIcon:     iconRotateCcw,
		resetA11y:     msgs.SettingsSeqPasteResetA11y(),
		resetTooltip:  msgs.SettingsHotkeyReset(),
		onReset:       func() { a.applySequentialPasteHotkey(defaultHotkey) },
		onStart:       a.startSeqPasteHotkeyRecording,
	})
}
