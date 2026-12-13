# MyTieZ 局域网同步架构与协议说明

协议版本：`mytiez-lan-v2`（默认 TCP 端口 `19847`，UDP 发现端口 `19848`）。

---

## 1. 模块分层

依赖方向严格单向：`internal/app` → `internal/lansync` → `internal/store`。

- **传输与加密层（`internal/lansync`）**：
  - `service.go`：`Service` 生命周期、直连 HTTP 客户端（显式绕过 `HTTP_PROXY`/`HTTPS_PROXY`、禁用重定向、仅拨号内网/本地地址）、信任设备管理、防重放 Nonce 缓存（满容淘汰过期项，溢出直接拒绝）。
  - `pair.go`：60 秒限时配对窗口、6 位一次性配对码、5 次失败锁定、`X25519` + `HKDF-SHA256` 两两密钥派生、`GET /health` 与 `POST /pair`。
  - `rpc.go`：统一 `AES-256-GCM` 信封收发（`POST /sync/ping`、`/sync/push`、`/sync/event`、`/sync/since`），带并发信号量限制与失败日志。
  - `snapshot.go`：`POST /sync/snapshot` 分块 AEAD 流式加密收发（单块 256 KiB，上限 256 MiB），首块验签通过后再记 Nonce 与落盘临时文件，同时延长读写超时。
  - `discovery.go`：事件驱动 UDP 局域网广播发现（LRU 淘汰 + `probe` 限频）、已配对设备 IP 验签自动刷新、有界分页游标补齐（`CatchUpAllPeers` / `CatchUpPeer`）。
  - `crypto.go`：二进制帧/批次编解码、长度前缀配对证明、流式分块加解密、换行归一化与虚拟网卡过滤。
- **存储协同层（`internal/lansync/manager.go`）**：
  - `Manager` 封装 `*Service` 与 `*store.Store`，负责 `ClipItem ↔ Payload` 转换、防回环 TTL 哈希缓冲（最近 32 条 / 5 秒）、跨平台换行哈希匹配、单条事件落库、`LastSeq` 空洞检测并触发单设备补齐，以及全量历史快照的过滤导出、校验与导入。
- **应用 UI 外壳（`internal/app`）**：
  - `lan_sync.go`：`lanSyncState` 与 `lansync.Manager` 桥接，仅处理 UI 线程宿主回调（写系统剪贴板、清缓存、刷新列表/热键、弹 Toast、持久化设置）。
  - `lan_sync_menu.go`：顶栏同步按钮与 Popover 菜单（开关、待处理快照合并/覆盖/忽略、发送全部历史、扫描补齐、配对码快捷操作、已配对设备连通性测试）。
  - `lan_sync_settings.go`：设置页顶层「局域网同步」分组（本机 IP、监听端口、生成/输入配对码、已发现设备、已配对设备管理）。

---

## 2. 接口清单

| 端点 | 方法 | 鉴权与加密 | 用途 |
| --- | --- | --- | --- |
| `/health` | `GET` | 仅限内网/本地来源 | 返回协议版本与是否处于配对窗口（不暴露主机名/设备 ID） |
| `/pair` | `POST` | 6 位配对码 HMAC 证明 + X25519 | 两两配对并派生独立 256-bit 通信密钥 |
| `/sync/ping` | `POST` | `AES-256-GCM` + ±5 分钟时间戳 + Nonce | 连通性测试、刷新对端最新 IP 与 `LatestSeq` |
| `/sync/push` | `POST` | `AES-256-GCM` 二进制帧（上限 16 MiB） | 实时推送单条文本/富文本/链接/代码/图片 |
| `/sync/event` | `POST` | `AES-256-GCM` JSON | 同步单条 `pin` / `tags` / `edit` / `delete` 变更 |
| `/sync/since` | `POST` | `AES-256-GCM`（`after`/`limit` 在加密请求体中） | 按单调 `seq` 游标分页拉取离线遗漏记录 |
| `/sync/snapshot` | `POST` | 分块 `AES-256-GCM` 流（上限 256 MiB） | 发送全量历史 ZIP 快照（自动排除 `file`，尊重图片开关） |

---

## 3. 核心边界与兼容性

1. **剪贴板覆盖边界**：
   - 实时推送默认写入系统剪贴板，提供「收到时写入剪贴板」开关；
   - 断线补齐（`/sync/since`）与全量历史快照导入**仅入库，不覆盖系统剪贴板**。
2. **同步范围与防回环**：
   - 支持 `text`、`rich_text`、`url`、`code` 及可选 `image`，始终排除本机文件路径 `file`；
   - 实时推送采用 `origin_device_id` + 32 条 TTL 哈希缓冲 + `clipWatch` 自写屏蔽防止环路，严禁多跳中继；
   - 从历史记录重新粘贴远端条目时排除原发送设备（不反向推回）；触发「粘贴后删除」时跳过推送；
   - 本机开启「暂停监听」时停止向外推送，仍可在后台接收远端记录。
3. **无常驻轮询**：
   - 发现与补齐仅在应用启动、打开设置页/手动刷新、收到对端上线通告、或实时推送检测到 `Seq` 空洞时触发。
4. **数据持久化与旧库迁移**：
   - 信任设备与同步设置保存在 `app_settings` 表中；首次生成的 `lan_sync_device_id` 在 `store.LoadSettings()` 时立即持久化；
   - `clip_items` 表新增 `origin_device_id` 与 `origin_device_name` 列，`initSchema` 通过 `PRAGMA table_info` + 幂等 `ALTER TABLE` 自动兼容旧版 `mytiez.db`。
