# MyTieZ

简体中文 | [English](./README_EN.md)

基于 Go 与原生 UI 框架 [MyGo](https://github.com/egoist/mygo) 编写的轻量级桌面剪贴板管理工具，界面设计与核心交互参考自 [tiez-clipboard](https://github.com/jimuzhe/tiez-clipboard)。

## 界面预览

<table>
  <tr>
    <th width="25%">主面板（浅色）</th>
    <th width="25%">主面板（深色）</th>
    <th width="25%">分类筛选</th>
    <th width="25%">界面设置</th>
  </tr>
  <tr>
    <td align="center"><img src="./docs/screenshots/main-light.webp" alt="主面板浅色" width="200" /></td>
    <td align="center"><img src="./docs/screenshots/main-dark.webp" alt="主面板深色" width="200" /></td>
    <td align="center"><img src="./docs/screenshots/filter-images.webp" alt="分类筛选" width="200" /></td>
    <td align="center"><img src="./docs/screenshots/settings.webp" alt="界面设置" width="200" /></td>
  </tr>
</table>

<details>
<summary>更多界面：宽屏双栏、多选顺序粘贴与宽屏设置</summary>
<br />
<table>
  <tr>
    <th width="50%">宽屏双栏预览（浅色）</th>
    <th width="50%">宽屏双栏预览（深色）</th>
  </tr>
  <tr>
    <td align="center"><img src="./docs/screenshots/wide-preview-light.webp" alt="宽屏双栏预览浅色" width="420" /></td>
    <td align="center"><img src="./docs/screenshots/wide-preview-dark.webp" alt="宽屏双栏预览深色" width="420" /></td>
  </tr>
</table>
<table>
  <tr>
    <th width="34%">多选与顺序粘贴</th>
    <th width="66%">宽屏设置导航</th>
  </tr>
  <tr>
    <td align="center"><img src="./docs/screenshots/multi-select-zoom.webp" alt="多选与顺序粘贴" width="240" /></td>
    <td align="center"><img src="./docs/screenshots/wide-settings.webp" alt="宽屏设置导航" width="460" /></td>
  </tr>
</table>
</details>

## 功能介绍

### 剪贴板采集
- **自动记录**：支持文本、富文本（HTML）、链接、代码、图片与文件列表自动去重保存，自动识别来源应用图标与进程名。
- **分类与排序**：支持按类型或标签筛选、4 种排序方式（最近活动 / 首次复制 / 最近使用 / 使用次数）。

### 效率使用
- **灵活呼出**：支持接管系统 `Win+V` 或录制自定义全局快捷键，支持多种预设的跟随鼠标位置呼出。
- **拖拽**：支持将图片、文件、文本、链接直接从列表拖出到外部应用。
- **内容编辑**：支持面板内编辑文本内容，或打开文本/代码后自动监听文件变更并回写同步。
- **卡片右键菜单**：按记录类型自动呈现对应右键菜单。

### 粘贴工作流
- **多样化粘贴**：支持多种粘贴方案，全局数字键快捷粘贴置顶项，全局去格式粘贴快捷键。
- **多选顺序粘贴**：可多选执行合并复制、批量删除或顺序粘贴；开启「顺序粘贴模式」后按快捷键逐条输出。

### 宽屏预览
- **宽屏双栏布局**：拉宽窗口自动展开左右分栏（支持拖拽调宽），右侧支持高清大图预览、局部划选与去格式粘贴。

### 桌面贴图
- **桌面贴图**：图片支持一键开启置顶悬浮无边框贴图，支持滚轮缩放（10%–800%）、`Ctrl+滚轮` 调透明度、旋转 90° 与水平翻转。

### 局域网同步
- **加密实时同步**：支持局域网内设备通过 6 位临时配对码两两配对（`X25519` + `HKDF-SHA256` + `AES-256-GCM`），实时同步文本、富文本、链接、代码与图片，并同步单条置顶、标签、编辑与删除操作。
- **自动发现与断线补齐**：采用事件驱动 UDP 发现与单调游标分页补齐（无常驻轮询），离线错过的记录上线后自动追平入库且不覆盖当前剪贴板。
- **全量历史传输**：支持通过顶栏同步菜单一键向指定或全部已配对设备流式加密发送历史快照，接收端可按需选择「合并」或「覆盖」。

### 隐私保护
- **敏感内容识别**：内置常见敏感规则与自定义正则，自动标记 `#sensitive` 并脱敏展示；Windows 下额外通过 DPAPI 加密存储。
- **应用黑名单**：支持按来源应用设置「不记录」（内置密码管理器预设），并可通过正则规则在入库前自动清洗内容。
- **本地存储**：基于本地 SQLite 存储，支持导出/导入全部记录与图片的 ZIP 备份（可选 AES-256 加密）。

### 外观定制
- **主题**：内置 10 套主题风格（默认、云母、亚克力、樱花、极光、赛博朋克、曜金、极简黑白、抹茶、终端）。
- **个性化**：支持自定义主题导入、浅色/深色/跟随系统、自定义强调色、调节界面缩放及自定义字体。
- **列表与细节**：支持紧凑卡片模式、悬停显示卡片操作。

## 平台支持说明

- **Windows（主力支持）**：完整支持剪贴板监听、自动粘贴、`Win+V` 接管、来源应用识别、系统托盘与自动更新。
- **macOS（实验性支持）**：核心功能均可用，仅少数系统安全边界待完善（如密码框聚焦时无法快捷键呼出）。**注意：macOS 版本尚未充分测试且未经过 Apple 签名与公证**；安装后若提示“已损坏”或“无法验证开发者”，请在终端执行：

  ```bash
  xattr -cr /Applications/MyTieZ.app
  ```

## 开发与测试

环境要求：Go `1.27+`：

```powershell
# 开发预览
go tool mygo dev

# 修改 locales/*.json 后重新生成多语言目录
go tool mygo generate

# 运行单元测试
go test -count=1 ./internal/...

# 静态检查
go tool mygo vet .

# 打包发布
go tool mygo build
```

## 目录结构

```text
├── main.go              # 应用入口
├── mygo.json            # MyGo 应用配置
├── locales/             # 语言文件
├── resources/           # 应用图标和 Windows 安装包脚本
├── docs/                # 自定义主题指南、平台差异文档与界面截图
└── internal/
    ├── app/             # 应用 UI 和交互逻辑
    ├── lansync/         # 局域网加密同步传输与存储协同层
    ├── store/           # 本地 SQLite 存储
    ├── sys/             # 平台原生能力桥接
    └── theme/           # 主题引擎、Tokens、预设与内置主题包
```

## 致谢

- 界面设计与交互灵感源自 [jimuzhe/tiez-clipboard](https://github.com/jimuzhe/tiez-clipboard)，感谢原作者的优秀设计。
- 感谢 [egoist/mygo](https://github.com/egoist/mygo) 提供的 Go 原生桌面 UI 与系统集成框架。

## License

[GPL-3.0](./LICENSE)
