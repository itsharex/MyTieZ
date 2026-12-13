# macOS 平台适配现状与缺失功能清单（0.2.0）

> **适用分支**：`main` · **基线版本**：MyTieZ `0.2.0` · **Framework**：`github.com/egoist/mygo v0.11.1`

本文档记录 `0.1.9` 版本在 macOS（`darwin`）上的已适配能力、当前已拦截的平台不兼容功能，以及仍处于跨平台空实现桩（`*_other.go`）状态的底层能力，作为后续阶段迭代的跟踪清单。

---

## 一、当前适配策略

- **隐藏平台不兼容设置项**：由 [platform.go](../internal/app/platform.go) 统一提供能力开关，并通过 [settings_groups.go](../internal/app/settings_groups.go) / [settings_view.go](../internal/app/settings_view.go) 的声明式 `hidden` 字段在 macOS 上直接隐藏不适用项，同步过滤搜索词与空分组。
- **底层保留静默能力守卫**：防止导入 Windows 备份配置或程序内部调用触发 Windows 专有路径（不再保留 UI 弹窗拦截提示）。
- **已完成的平台体验优化**：macOS 登录自启开关与文案、数字键快捷粘贴（`Option+1~9` / `Ctrl+1~9`）、`NSFontManager` 实时本地化字体名及虚拟化字体选择器、复制规则无 `.exe` 示例与密码管理器预设、保留菜单栏图标及 `Terminal` 预设默认字体 `Menlo`。

---

## 二、在 macOS 上隐藏的 Windows 专有设置（7 项）

以下功能均为 Windows 专有机制或在当前 macOS 阶段不适用，在 macOS 设置页隐藏并保留底层静默守卫：

| 功能 | 能力开关 | 控制位置 | 当前行为 | 后续方向 |
| :--- | :--- | :--- | :--- | :--- |
| **以管理员身份重启** | `supportsRestartAdmin()` | [settings_groups.go](../internal/app/settings_groups.go) `restartAsAdmin` | 设置页隐藏；入口静默返回 | macOS 无需 UAC 提权重启 |
| **管理员模式开机自启** | `sys.ElevatedAutoStartSupported()` | [app_autostart.go](../internal/app/app_autostart.go)、[settings_groups.go](../internal/app/settings_groups.go) | macOS 仅展示标准登录自启开关与文案 | macOS 无此模式 |
| **隐藏托盘图标** | `supportsHideTrayIcon()` | [app_tray.go](../internal/app/app_tray.go)、[settings_groups.go](../internal/app/settings_groups.go) | 设置页隐藏；即使旧配置开启也强制显示菜单栏图标 | `LSUIElement` 无 Dock 图标时需保留菜单栏入口 |
| **贴边自动收纳（EdgeDocking）** | `supportsEdgeDocking()` | [app.go](../internal/app/app.go)、[settings_groups.go](../internal/app/settings_groups.go) | 设置页隐藏；启动与失焦判断跳过贴边逻辑 | 待后续支持 |
| **无焦点模式（NoFocusMode）** | `supportsNoFocusMode()` | [panel_noactivate.go](../internal/app/panel_noactivate.go)、[panel.go](../internal/app/panel.go)、[settings_groups.go](../internal/app/settings_groups.go) | 设置页隐藏；面板始终按正常模式打开 | macOS 本身不激活应用，无须实现 |
| **接管 Win+V（OverrideWinV）** | `supportsWinVOverride()` | [app_tray.go](../internal/app/app_tray.go)、[panel_hotkey.go](../internal/app/panel_hotkey.go)、[settings_groups.go](../internal/app/settings_groups.go) | 设置页隐藏；启动不注册覆盖钩子 | Windows Shell 专用 |
| **粘贴方式切换（PasteMethod）** | `supportsPasteMethodChoice()` | [settings_groups.go](../internal/app/settings_groups.go) `setPasteMethod` | 设置页隐藏；macOS 默认 `Cmd+V` | 待后续评估是否提供 macOS 专用选项（如逐字输入） |

---

## 三、底层仍为兜底桩 / 待增强的能力

### 1. `internal/sys/` 平台模块状态

| 模块 | macOS 当前实现 | 缺失点 / 影响 |
| :--- | :--- | :--- |
| [paste_darwin.go](../internal/sys/paste_darwin.go) | 通过 CoreGraphics `CGEvent` 发送 `Cmd+V`；支持无弹窗查询授权状态、一键跳转系统「辅助功能」设置，并在首显面板与未授权粘贴时触发引导 | `method` 参数未区分 `auto` / `game_mode`，`CancelGameModePaste()` 为空操作 |
| [foreground_darwin.go](../internal/sys/foreground_darwin.go) | `TrackForegroundWindow` / `RestoreForegroundWindow` 通过 `NSRunningApplication` 记录并恢复前台 App | `StartForegroundWatcher()` 为空桩，仅在呼出面板时采样一次前台应用；`IsLeftMouseButtonDown()` 固定返回 `false` |
| [source_darwin.go](../internal/sys/source_darwin.go) | 通过前台应用 PID/名称/Bundle 路径识别剪贴板来源 | 仅依赖当前前台应用，极端并发切换下可能存在归属偏差 |
| [clipboard_other.go](../internal/sys/clipboard_other.go) | `WriteClipboardImageFile` 返回 `ErrClipboardUnsupported`，`ClipboardSequenceNumber()` 返回 `0` | 大图写入回退至 `mygo.Clipboard.Write`，无文件直写优化与 OS 序列号去重 |
| `memory_other.go`、`window_paint_other.go`、`key_router_other.go`、`noactivate_other.go`、`global_hotkey_other.go`、`admin_other.go` | 跨平台空实现桩 | 无工作集修剪与 `DWMWA_CLOAK` 同步重绘（依赖 `mygo` 原生窗口生命周期） |

### 2. 已完成的 macOS 基础适配

- **后台驻留与托盘**：`mygo.App.SetActivationPolicy(mygo.ActivationPolicyAccessory)`、`OnWindowAllClosed` 保活、`LSUIElement: true`（[mygo.json](../mygo.json)）、标准开机自启（`mygo.App.SetOpenAtLogin`）。
- **自动更新**：已通过 `supportsAutoUpdater()` 开启启动定时检查与「关于」页手动检查更新（[platform.go](../internal/app/platform.go)）。
- **辅助功能权限引导**：首次显示面板时主动检测并引导授权；前台点击或后台全局快捷键触发粘贴未授权时弹出带「前往授权」按钮的 Toast，并在设置页「粘贴行为」分组提供权限状态展示与系统设置入口（[panel.go](../internal/app/panel.go)、[clipboard.go](../internal/app/clipboard.go)、[settings_groups.go](../internal/app/settings_groups.go)）。
- **热键与修饰键**：默认热键 `⌥+V`（[settings.go](../internal/store/settings.go)）、修饰键符号展示 `⌃`/`⌥`/`⇧`/`⌘` 与 tooltip 说明（[hotkey.go](../internal/app/hotkey.go)、[settings_controls.go](../internal/app/settings_controls.go)）。
- **浮层置顶**：[platform.go](../internal/app/platform.go) 保持面板处于浮层置顶级别，避免非激活 `NSPanel` 呼出后被其他应用遮挡。
- **数据目录、字体与外部打开**：默认数据目录优先 `os.UserConfigDir()`（[store.go](../internal/store/store.go)）；非 Windows 下不硬编码 `Microsoft YaHei UI`（[presets.go](../internal/theme/presets.go)、[font_picker.go](../internal/app/font_picker.go)）；外部程序通过 `open -a` 启动并默认定位 `/Applications`（[open.go](../internal/app/open.go)）。

### 3. 已知系统限制与待完善边界

- **密码输入框焦点下无法通过快捷键呼出面板（macOS 系统限制）**：`mygo` 底层已使用 Carbon `RegisterEventHotKey` 注册全局热键，但当密码框（Secure Input / `EnableSecureEventInput`）处于焦点时，macOS 会从 Window Server 层屏蔽所有第三方全局按键与热键事件；此为系统级安全边界，用户态应用无法绕过。该场景下可点击顶部菜单栏图标呼出面板（若第三方应用离开密码框后未释放 Secure Input 导致快捷键持续失效，锁屏 `Control + Cmd + Q` 再解锁即可恢复）。
- **0.1.9 通用 UI/交互细节验收**：核心功能均已具备，窗口透明/毛玻璃（`Vibrancy`）、图片贴图（Sticker）、宽屏双栏预览、原生拖出、外部编辑 `WatchFiles` 回写、备份导入导出等边界细节未严格测试。
- **签名与公证**：[.github/workflows/release.yml](../.github/workflows/release.yml) 已支持在 `macos-latest` 上打包 `darwin/arm64` `.dmg` 与更新包（当前采用 ad-hoc 签名）；正式无弹窗分发需后续补充 Apple Developer ID 签名与公证流程。
