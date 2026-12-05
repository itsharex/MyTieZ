# macOS 平台适配现状与缺失功能清单（0.1.9）

> **适用分支**：`feat/macos-0.1.9` · **基线版本**：MyTieZ `0.1.9` · **Framework**：`github.com/egoist/mygo v0.11.1`

本文档记录 `0.1.9` 版本在 macOS（`darwin`）上的已适配能力、当前已拦截的平台不兼容功能，以及仍处于跨平台空实现桩（`*_other.go`）状态的底层能力，作为后续阶段迭代的跟踪清单。

---

## 一、当前适配策略

- **隐藏平台不兼容设置项**：由 [platform.go](../internal/app/platform.go) 统一提供能力开关，并通过 [settings_groups.go](../internal/app/settings_groups.go) / [settings_view.go](../internal/app/settings_view.go) 的声明式 `hidden` 字段在 macOS 上直接隐藏不适用项，同步过滤搜索词与空分组。
- **底层保留静默能力守卫**：防止导入 Windows 备份配置或程序内部调用触发 Windows 专有路径（不再保留 UI 弹窗拦截提示）。
- **已完成的平台体验优化**：macOS 登录自启开关与文案、数字键快捷粘贴（`Option+1~9` / `Cmd+1~9` / `Ctrl+1~9`）、`NSFontManager` 实时本地化字体名及虚拟化字体选择器、复制规则无 `.exe` 示例与密码管理器预设、保留菜单栏图标及 `Terminal` 预设默认字体 `Menlo`。

---

## 二、在 macOS 上隐藏的 Windows 专有设置（8 项）

以下功能均为 Windows 专有机制或在当前 macOS 阶段不适用，在 macOS 设置页隐藏并保留底层静默守卫：

| 功能 | 能力开关 | 控制位置 | 当前行为 | 后续方向 |
| :--- | :--- | :--- | :--- | :--- |
| **以管理员身份重启** | `supportsRestartAdmin()` | [settings_groups.go](../internal/app/settings_groups.go) `restartAsAdmin` | 设置页隐藏；入口静默返回 | macOS 无需 UAC 提权重启 |
| **管理员模式开机自启** | `sys.ElevatedAutoStartSupported()` | [autostart.go](../internal/app/autostart.go)、[settings_groups.go](../internal/app/settings_groups.go) | macOS 仅展示标准登录自启开关与文案 | macOS 无此模式 |
| **隐藏托盘图标** | `supportsHideTrayIcon()` | [tray.go](../internal/app/tray.go)、[settings_groups.go](../internal/app/settings_groups.go) | 设置页隐藏；即使旧配置开启也强制显示菜单栏图标 | `LSUIElement` 无 Dock 图标时需保留菜单栏入口 |
| **贴边自动收纳（EdgeDocking）** | `supportsEdgeDocking()` | [app.go](../internal/app/app.go)、[settings_groups.go](../internal/app/settings_groups.go) | 设置页隐藏；启动与失焦判断跳过贴边逻辑 | 暂不计划支持；若后续需支持需补全局鼠标按键监听 |
| **无焦点模式（NoFocusMode）** | `supportsNoFocusMode()` | [noactivate.go](../internal/app/noactivate.go)、[panel.go](../internal/app/panel.go)、[settings_groups.go](../internal/app/settings_groups.go) | 设置页隐藏；面板始终按正常模式打开 | `mygo` 的 `Panel` 在 macOS 本身不激活应用，待后续评估 |
| **接管 Win+V（OverrideWinV）** | `supportsWinVOverride()` | [tray.go](../internal/app/tray.go)、[hotkey.go](../internal/app/hotkey.go)、[settings_groups.go](../internal/app/settings_groups.go) | 设置页隐藏；启动不注册覆盖钩子 | Windows Shell 专用 |
| **粘贴方式切换（PasteMethod）** | `supportsPasteMethodChoice()` | [settings_groups.go](../internal/app/settings_groups.go) `setPasteMethod` | 设置页隐藏；macOS 默认 `ctrl_v`（底层映射 `Cmd+V`） | 待后续评估是否提供 macOS 专用选项（如纯文本粘贴 / 逐字输入） |
| **检查更新（AutoUpdater）** | `supportsAutoUpdater()` | [app.go](../internal/app/app.go)、[settings_view.go](../internal/app/settings_view.go) | 隐藏底部检查更新按钮并跳过启动定时检查 | 待补充 macOS 构建、签名与公证发布流程后启用 |

---

## 三、底层仍为兜底桩 / 待增强的能力

### 1. `internal/sys/` 平台模块状态

| 模块 | macOS 当前实现 | 缺失点 / 影响 |
| :--- | :--- | :--- |
| [paste_darwin.go](../internal/sys/paste_darwin.go) | 通过 CoreGraphics `CGEvent` 发送 `Cmd+V`，并在未授权辅助功能时触发系统弹窗与 Toast 提示 | `method` 参数未区分 `auto` / `game_mode`，`CancelGameModePaste()` 为空操作 |
| [foreground_darwin.go](../internal/sys/foreground_darwin.go) | `TrackForegroundWindow` / `RestoreForegroundWindow` 通过 `NSRunningApplication` 记录并恢复前台 App | `StartForegroundWatcher()` 为空桩，仅在呼出面板时采样一次前台应用；`IsLeftMouseButtonDown()` 固定返回 `false` |
| [source_darwin.go](../internal/sys/source_darwin.go) | 通过前台应用 PID/名称/Bundle 路径识别剪贴板来源 | 仅依赖当前前台应用，极端并发切换下可能存在归属偏差 |
| [clipboard_other.go](../internal/sys/clipboard_other.go) | `WriteClipboardImageFile` 返回 `ErrClipboardUnsupported`，`ClipboardSequenceNumber()` 返回 `0` | 大图写入回退至 `mygo.Clipboard.Write`，无文件直写优化与 OS 序列号去重 |
| `memory_other.go`、`window_paint_other.go`、`keyrouter_other.go`、`noactivate_other.go`、`globalhotkey_other.go`、`admin_other.go` | 跨平台空实现桩 | 无工作集修剪与 `DWMWA_CLOAK` 同步重绘（依赖 `mygo` 原生窗口生命周期） |

### 2. 已完成的 macOS 基础适配

- **后台驻留与托盘**：`mygo.App.SetActivationPolicy(mygo.ActivationPolicyAccessory)`、`OnWindowAllClosed` 保活、`LSUIElement: true`（[mygo.json](../mygo.json)）、标准开机自启（`mygo.App.SetOpenAtLogin`）。
- **热键与修饰键**：默认热键 `Cmd+Shift+V`（[settings.go](../internal/store/settings.go)）、修饰键展示 `Cmd`（[hotkey.go](../internal/app/hotkey.go)）。
- **浮层置顶**：[platform.go](../internal/app/platform.go) 保持面板处于浮层置顶级别，避免非激活 `NSPanel` 呼出后被其他应用遮挡。
- **数据目录、字体与外部打开**：默认数据目录优先 `os.UserConfigDir()`（[store.go](../internal/store/store.go)）；非 Windows 下不硬编码 `Microsoft YaHei UI`（[presets.go](../internal/theme/presets.go)、[font_picker.go](../internal/app/font_picker.go)）；外部程序通过 `open -a` 启动并默认定位 `/Applications`（[open.go](../internal/app/open.go)）。

### 3. 待实机验证与工程化缺口

- **0.1.9 通用 UI/交互实机验收**：窗口透明/毛玻璃（`Vibrancy`）、图片贴图（Sticker）、宽屏双栏预览、原生拖出、外部编辑 `WatchFiles` 回写、备份导入导出在 macOS 上的实际表现，如发现不兼容项需继续纳入拦截或专项修复。
- **打包、签名与发布**：Windows 下交叉编译 `go tool mygo build -platform darwin/amd64` 会跳过 `.dmg` 镜像制作与更新包签名；正式分发需补充 macOS Runner / 本机签名与公证流程（见 [.github/workflows/release.yml](../.github/workflows/release.yml)）。
