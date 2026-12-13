# `internal/sys/` 平台补丁与 `mygo` 能力边界对照（v0.1.8）

> **适用基线**：MyTieZ `v0.1.8`（见 [mygo.json](../mygo.json)） · `github.com/egoist/mygo v0.11.1`（见 [go.mod](../go.mod)）

---

## 一、核心结论

`internal/sys/` 目前包含 **11 个 Windows 平台实现模块**（均配对 `*_other.go` 跨平台空实现桩）+ **1 个纯 Go 跨平台策略模块** [paste_auto.go](../internal/sys/paste_auto.go)（共 12 个模块），以及 2 个单元测试文件（[sys_windows_test.go](../internal/sys/sys_windows_test.go)、[paste_auto_test.go](../internal/sys/paste_auto_test.go)）。按职责可分为两类：

1. **因 `mygo` 当前公开能力缺口而打的框架级补丁（6 个模块，未来最适合迁入 `mygo`）**：
   - 无焦点浮层控制与非激活态外部点击关闭（`noactivate_windows.go`）
   - 窗口隐藏再显示的防旧帧闪烁（`window_paint_windows.go`）
   - 低内存文件直写图片到剪贴板与序列号自触发去重（`clipboard_windows.go`）
   - 物理工作集查询、空闲修剪与全局鼠标按键查询（`memory_windows.go`、`foreground_windows.go` 中的 `IsLeftMouseButtonDown`）
   - 系统保留热键 `Win+V` 的低级键盘钩子接管（`global_hotkey_windows.go`）
2. **剪贴板工具自身的应用级系统集成（6 个模块，通常留在业务层或独立包）**：
   - 无焦点模式全局按键路由与 UIPI 权限检测（`key_router_windows.go`）
   - `WinEventHook` 前台窗口事件追踪与恢复（`foreground_windows.go`）
   - `SendInput` 模拟粘贴（含 `auto` 前景窗口自动方案选择、`Ctrl+Shift+V` / `Ctrl+V` / `Shift+Insert`）与游戏模式逐字注入（`paste_windows.go`、`paste_auto.go`）
   - 剪贴板写入源进程识别（`source_windows.go`）
   - UAC 提权检测、安全提权重启（前台激活权移交 + 单实例退出等待）以及基于 Windows 计划任务的管理员开机自启（`admin_windows.go`）

---

## 二、`internal/sys/` 全量模块与职责对照

| 模块 | 核心导出符号与实现机制 | 解决的问题 / 业务场景 | 主要调用方 |
| :--- | :--- | :--- | :--- |
| [noactivate_windows.go](../internal/sys/noactivate_windows.go) | `SetWindowNoActivate`（切换 `WS_EX_NOACTIVATE` 并子类化拦截 `WM_MOUSEACTIVATE`、`WM_POINTERACTIVATE`、`WM_NCLBUTTONDOWN(HTCAPTION)`、`WM_NCACTIVATE`）；<br>`StartOutsideClickWatch`（经 `startLLHook` 跑 `WH_MOUSE_LL`） | 1) 实现「不抢占焦点」浮层模式：点击、触控或拖拽标题栏移动时保留原软件焦点并维持激活态标题栏视觉；<br>2) 无焦点窗口不触发 `OnBlur`，通过全局低级鼠标钩子监听窗口外点击并自动隐藏 | [panel_noactivate.go](../internal/app/panel_noactivate.go) |
| [window_paint_windows.go](../internal/sys/window_paint_windows.go) | `SetWindowCloaked`（`DWMWA_CLOAK`）；<br>`SyncWindowPaint`（`RedrawWindow` `RDW_INVALIDATE \| RDW_UPDATENOW \| RDW_ALLCHILDREN`） | 解决面板 `Hide()` 后再次 `Show()`/`ShowInactive()` 时，DWM 合成缓冲区先闪现一帧隐藏前旧列表/旧位置画面的问题 | [panel.go](../internal/app/panel.go#L91-L104) |
| [clipboard_windows.go](../internal/sys/clipboard_windows.go) | `WriteClipboardImageFile`、`ClipboardSequenceNumber`、`ErrClipboardUnsupported` | 1) 流式读取本地图片文件直接写入 OS `HGLOBAL`（同时写注册 `"PNG"` 与 `CF_DIB`），避免 Go 堆残留大图及延迟渲染缓存；<br>2) 借助 `GetClipboardSequenceNumber` 精确识别自身写入，跳过 `OnChanged` 自触发循环 | [clip_watch.go](../internal/app/clip_watch.go#L430-L534)、[card_actions.go](../internal/app/card_actions.go#L52)、[clip_paste_queue.go](../internal/app/clip_paste_queue.go#L293)、[sticker.go](../internal/app/sticker.go#L532) |
| [global_hotkey_windows.go](../internal/sys/global_hotkey_windows.go) | `StartGlobalHotkeyHook`、`StopGlobalHotkeyHook`（`WH_KEYBOARD_LL` + 发送未分配虚拟键 `vkMaskKey = 0xFF`） | 接管被 Windows 系统占用的 `Win+V` 快捷键；按下匹配热键时拦截原始键程并注入 `0xFF` 掩码键通知 Shell 组合键已消费，防止松开 Win 键弹出开始菜单 | [app_tray.go](../internal/app/app_tray.go#L21-L40)、[app_tray.go](../internal/app/app_tray.go#L125) |
| [key_router_windows.go](../internal/sys/key_router_windows.go) | `StartKeyRouter`（`WH_KEYBOARD_LL` + `ToUnicodeEx` 按前台窗口键盘布局转译）、`CanRouteForeground`（UIPI 权限检查） | 无焦点模式下窗口收不到键盘消息，靠钩子路由方向键、搜索字符、`Ctrl+1..9`、`Ctrl+A/F` 等面板交互按键；若前景为高权限窗口（UIPI 阻断），回退为激活面板输入 | [panel_key_router.go](../internal/app/panel_key_router.go) |
| [hook_windows.go](../internal/sys/hook_windows.go) | 内部通用线程消息泵 `startMessagePump` 与低级钩子包装 `startLLHook` | 在独立 `runtime.LockOSThread()` 线程建立 Win32 消息队列并执行 `GetMessageW` 循环，保障 `WH_MOUSE_LL`、`WH_KEYBOARD_LL` 与 `SetWinEventHook` 的事件分发和可靠退出（`WM_QUIT`） | `noactivate`、`keyrouter`、`globalhotkey`、`foreground` |
| [memory_windows.go](../internal/sys/memory_windows.go) | `MemoryTrimThresholdBytes`（`128 MB`）、`WorkingSetBytes`、`TrimMemory`（超 `128 MB` 修剪至 `48–80 MB` 软工作集）、`TrimIdleMemory`（超 `64 MB` 修剪至 `32–64 MB` 软工作集） | 隐藏延迟释放（`5s`）与深度闲置卸载（`10m`）及粘贴/关闭贴图后，通过 `K32GetProcessMemoryInfo` 探测物理工作集并调用 `SetProcessWorkingSetSize` 按分级阈值温和修剪物理页，避免频繁缺页抖动 | [app.go](../internal/app/app.go#L205-L345) |
| [foreground_windows.go](../internal/sys/foreground_windows.go) | `StartForegroundWatcher`（`SetWinEventHook` 监听 `EVENT_SYSTEM_FOREGROUND`）、`TrackForegroundWindow`、`RestoreForegroundWindow`、`IsLeftMouseButtonDown` | 1) 事件驱动记录最近非本进程且非系统 Shell 类的外部前台窗口，在固定窗口或激活输入后粘贴前还原焦点；<br>2) `IsLeftMouseButtonDown` 供贴边隐藏逻辑判断鼠标拖拽是否仍在进行 | [app.go](../internal/app/app.go#L523)、[panel.go](../internal/app/panel.go#L46)、[clip_watch.go](../internal/app/clip_watch.go#L475)、[panel_dock.go](../internal/app/panel_dock.go#L176) |
| [paste_windows.go](../internal/sys/paste_windows.go) | `SendPasteWith`、`CancelGameModePaste` | 使用 `SendInput` 发送扫描码模拟 `Ctrl+V` / `Ctrl+Shift+V` / `Shift+Insert`（发送前先释放当前按住的修饰键）；`auto` 模式读取当前前台窗口信息交由 `ResolveAutoPasteMethod` 决策；在 `game_mode` 下通过 `KEYEVENTF_UNICODE` 逐字注入文本（支持切窗/退出时立即中断） | [clip_watch.go](../internal/app/clip_watch.go#L483)、[app_tray.go](../internal/app/app_tray.go#L124) |
| [paste_auto.go](../internal/sys/paste_auto.go) | `ResolveAutoPasteMethod`（纯 Go 跨平台实现，配套 [paste_auto_test.go](../internal/sys/paste_auto_test.go)） | 根据目标前台窗口类名与进程名自动选择粘贴按键方案：Windows Terminal / `ConsoleWindowClass` 走 `ctrl_shift_v`，Chromium 系及 QQ/WeChat/Telegram 等走 `ctrl_v`，其余（含 mintty/PuTTY/ConEmu）默认 `shift_insert` | [paste_windows.go](../internal/sys/paste_windows.go#L100) |
| [source_windows.go](../internal/sys/source_windows.go) | `CaptureClipboardSource` | 结合 `GetClipboardOwner` 与前台窗口（过滤 `Shell_TrayWnd`、`Progman` 等系统壳类名）解析进程名称与可执行路径，记录剪贴板历史来源应用 | [clip_watch.go](../internal/app/clip_watch.go#L546) |
| [admin_windows.go](../internal/sys/admin_windows.go) | `IsAdmin`、`PrepareElevatedRestart`、`RestartAsAdmin`、`ElevatedAutoStartSupported`、`HandleElevatedAutostartCLI`、`IsElevatedAutoStartEnabled`、`SetElevatedAutoStart` | 1) 检测管理员权限并通过 `ShellExecuteW("runas")` + `--wait-pid=<pid>` + `AllowSetForegroundWindow(ASFW_ANY)` 发起提权重启，新进程抢占单实例锁前最长等待旧进程退出 10 秒；<br>2) 通过 `schtasks.exe` + UTF-16LE XML 注册最高权限登录任务 `MyTieZ\ElevatedAutostart`（带 `--mygo-opened-at-login`），非提权态切换开关时以 `ShellExecuteExW("runas")` 拉起隐藏子进程安装/卸载 | [app.go](../internal/app/app.go#L190-L193)、[app_autostart.go](../internal/app/app_autostart.go#L15-L17)、[settings_view.go](../internal/app/settings_view.go#L137) |

---

## 三、当前 `mygo` 能力边界与未来迁移建议

对照 `github.com/egoist/mygo@v0.11.1` 的公开 API 与 `internal/windows/` 源码，按迁移可行性与优先级划分如下：

### 1. 最适合迁入 `mygo` 的通用框架能力（高优先级）

1. **无焦点窗口模式与运行期切换（替代 [noactivate_windows.go](../internal/sys/noactivate_windows.go) 前半部分）**
   - **当前缺口**：公开的 `WindowOptions` 未导出 `Focusable`（仅 `FlyoutOptions` 提供），`Window` 也没有运行期切换无焦点态的方法；`Window.SetActiveAppearance(bool)` 在 Windows 后端为空实现（见 `mygo/internal/windows/window.go:1726`）；`Panel: true` 在 Windows 上缺少对 `WM_NCLBUTTONDOWN(HTCAPTION)` 拖窗防激活、`WM_NCACTIVATE` 视觉保持的封装。
   - **迁移方向**：在 `mygo` 提供 `WindowOptions.Focusable` 与 `Window.SetNoActivate(bool)`，在窗口消息循环内统一封装 `MA_NOACTIVATE` 与无激活拖拽。

2. **窗口隐藏后重新显示的防旧帧闪烁（替代 [window_paint_windows.go](../internal/sys/window_paint_windows.go)）**
   - **当前缺口**：`internal/windows/surface.go` 仅在首次创建时 `cloak()` 直到首帧绘制完成；`window.Show()` / `ShowInactive()` 仅检查 `surface.cloaked && surface.drawn && !w.IsVisible()`（见 `mygo/internal/windows/window.go:1354-1397`）。面板 `Hide()` 之后 `cloaked` 已为 `false`，再次显示时会闪现隐藏前的旧帧，框架也未暴露 `InvalidateAndFlush()`。
   - **迁移方向**：`mygo` 在窗口从隐藏态重显时提供自动 `cloak -> 同步刷新一帧 -> uncloak`（或 `reveal`）保证，或暴露 `Window.InvalidateAndFlush()`。

3. **非激活窗口的「外部点击关闭」事件（替代 [noactivate_windows.go](../internal/sys/noactivate_windows.go) 后半部分）**
   - **当前缺口**：`Window` 仅对普通聚焦窗口触发 `OnBlur`，以及对 `Focusable: true` 的 `Flyout` 处理外部点击关闭；自由拖拽/贴边的非激活 `Panel` 无法通过框架感知外部点击。
   - **迁移方向**：为 `mygo.Window` 增加 `OnOutsideClick(fn func())` 或为非焦点 `Panel` 提供外部点击 dismiss 钩子。

4. **低内存文件直写图片到剪贴板 & 自身写入去重（替代 [clipboard_windows.go](../internal/sys/clipboard_windows.go)）**
   - **当前缺口**：`mygo.Clipboard.Write` / `WriteImage` 基于内存 `transfer.Data` / `[]byte` 与 OLE 延迟提供（`OleSetClipboard`），不支持从本地图片文件流式写入 OS `HGLOBAL` 后立即移交所有权；`ClipboardOptions` 仅有 `OnRelease` 与 `Concealed`，`internal/windows/clipboard_watch.go` 中的 `GetClipboardSequenceNumber` 未对外暴露，也没有“跳过本次自身写入触发的 `OnChanged`”选项。
   - **迁移方向**：在 `mygo.Clipboard` 增加流式 `WriteImageFile(path)` 及 `ClipboardOptions.SkipOnChanged` / `SequenceNumber()`。

5. **应用物理工作集查询/修剪、隐藏窗口末帧与纹理释放、全局指针按键状态（替代 [memory_windows.go](../internal/sys/memory_windows.go) 与 `IsLeftMouseButtonDown`）**
   - **当前缺口**：`mygo.App.OnMemoryWarning` 仅面向移动端（桌面端不上报），未向应用层暴露进程工作集查询或内存修剪 API；`ui/window.go` 的 `windowHost.last` 仅在窗口销毁 `detach()` 时置 `nil`，隐藏或 `idle()` 期间仍强引用最后一帧 `*scene.Scene` / `*scene.Image`，且 `d3d11.(*Renderer).TrimIdleImages()` 仅在停帧 `2s` 时触发一次（若应用在 `2s` 后才清理缓存或 GC，已驱逐图片的 GPU 纹理会滞留到下次重绘）；`mygo.Screen` 仅有屏幕与光标坐标查询，缺乏全局鼠标按键状态（`internal/windows/input_region.go` 仅内部调用 `GetAsyncKeyState`）。
   - **迁移方向**：提供 `mygo.App.WorkingSetBytes()` / `TrimMemory()`、`Window` 隐藏/空闲时释放末帧 `*scene.Scene` 引用并支持手动触发 `TrimIdleImages()`，以及 `mygo.Screen.MouseButtons()`（或同等全局输入状态接口）。

### 2. 视框架定位决定是否迁入的能力（中优先级）

- **被系统保留热键的覆盖接管（[global_hotkey_windows.go](../internal/sys/global_hotkey_windows.go)）**
  - **现状**：`GlobalShortcut.RegisterWith` 的 `GlobalShortcutOptions` 仅提供 Wayland 用的 `Description` 与 `OnKeys`；Windows 后端（`mygo/internal/windows/tray.go:572-603`）使用 `RegisterHotKey`，无法抢占已被 Shell 占用的 `Win+V` 等热键。
  - **迁移建议**：若 `mygo` 愿意在 `GlobalShortcut`（或可选选项 `OverrideSystem: true`）中引入低级键盘钩子方案则可迁入；鉴于全局钩子会触发杀毒软件敏感与权限边界问题，也可长期作为扩展能力留在应用侧。

- **无焦点键盘事件路由 + UIPI 检测（[key_router_windows.go](../internal/sys/key_router_windows.go)）**
  - **现状**：Windows 原生不支持“非激活窗口直接接收键盘与 IME 输入”。MyTieZ 使用 `WH_KEYBOARD_LL` + `ToUnicodeEx` 实现轻量按键路由，不支持中文 IME 候选框跟随且受 UIPI 限制。
  - **迁移建议**：若 `mygo` 计划在 Windows 补齐非激活 `Panel` 的基础导航/ASCII 搜索路由可抽象进框架；否则继续留在 MyTieZ 自身更可控。

- **管理员权限检测、提权安全重启与提权开机自启（[admin_windows.go](../internal/sys/admin_windows.go)）**
  - **现状**：`mygo.App.Relaunch` 仅支持同权限重启，不包含 `IsElevated()`、`runas` 提权启动、前台激活权移交及单实例锁退出等待；`mygo.App.SetOpenAtLogin` 在 Windows 上使用注册表 `Run` 键，无法绕过 UAC 以管理员权限开机自启，需要借助 Task Scheduler（`schtasks`）注册最高权限登录任务。
  - **迁移建议**：若 `mygo.App` 未来内置 `IsElevated()` / `RelaunchElevated()` 及可选的提权开机自启（Task Scheduler）即可替代该文件。

### 3. 建议长期留在 MyTieZ 业务层（不建议迁入 `mygo`）

- **`SendInput` 模拟粘贴、自动方案匹配与游戏模式逐字注入（[paste_windows.go](../internal/sys/paste_windows.go)、[paste_auto.go](../internal/sys/paste_auto.go)）**
- **剪贴板写入源进程追踪（[source_windows.go](../internal/sys/source_windows.go)）**
- **事件驱动的前台窗口追踪与恢复（[foreground_windows.go](../internal/sys/foreground_windows.go) 中的 `StartForegroundWatcher` / `TrackForegroundWindow` / `RestoreForegroundWindow`）**

这三部分包含剪贴板管理工具特有的启发式规则（目标应用类名/进程名粘贴快捷键匹配、`Ctrl+V` / `Ctrl+Shift+V` / `Shift+Insert` / `game_mode` 延时曲线与切窗中断、Shell 窗口类名黑名单、粘贴前还原目标窗口焦点），与通用 GUI 框架耦合度低，适合长期保留在 `internal/sys/`。
