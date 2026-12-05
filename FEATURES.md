# NextBox (Ubuntu)：功能与常见问题

[返回 README](README.md) · [English](FEATURES_EN.md) · [第三方组件声明](THIRD_PARTY_NOTICES.md)

适用目标：**Ubuntu 22.04 amd64 / GNOME on X11**（*Ubuntu on Xorg*，应用版本 `2.4.1`，默认 `.deb` 候选版本 `2.4.1~ubuntu22.04.6`）。安装、服务授权与验证细节另见 [`docs/ubuntu/`](docs/ubuntu/installation.md)。

- [功能说明](#功能说明)
  - [节点、协议与订阅](#节点协议与订阅)
  - [分流规则与策略组](#分流规则与策略组)
  - [代理模式、TUN 与系统集成](#代理模式tun-与系统集成)
  - [DNS、连接与日志诊断](#dns连接与日志诊断)
  - [数据加密、备份、外观与更新](#数据加密备份外观与更新)
- [sing-box 内核](#sing-box-内核)
- [数据与系统文件位置](#数据与系统文件位置)
- [常见问题](#常见问题)
- [版本功能演进](#版本功能演进)

---

## 功能说明

### 节点、协议与订阅

- **支持协议**（见 `internal/link/`、`internal/config/`、`frontend/src/views/NodeEditor.vue`）：
  - **分享链接导入**：`ss://`（Shadowsocks，含 ShadowTLS v3）、`vmess://`、`vless://`（含 Reality / `xtls-rprx-vision`）、`trojan://`、`hysteria2://` / `hy2://`、`tuic://`、`anytls://`、`naive://` / `naive+https://` / `naive+quic://`、`socks://` / `socks5://` / `socks4://` / `socks4a://`、`http://` / `https://`。
  - **Clash YAML / sing-box JSON 导入**：除上述协议外，还接受 `hysteria`、`ssh`、`shadowtls` 与 `wireguard`。
  - **分享链接导出**：支持上述除 `shadowtls`、链式代理、`hysteria`、`ssh`、`wireguard` 以外的节点导出（`internal/link/export.go`）。
  - **Linux WireGuard 运行时转换**：`internal/config/wireguard_linux.go` 保留磁盘上 `profiles.json` 中的原始节点 JSON 不变，仅在生成运行时配置时将旧式 `wireguard` 出站转换为 sing-box `1.14.4` 的 `endpoints`；若节点配置了仅 `tcp` 或仅 `udp` 的旧版 `network` 限制，会显式报错拒绝。
- **订阅管理**（`internal/sub/`、`internal/app/nodes.go`、`internal/store/store.go`）：
  - 支持 Base64 链接列表、Clash / Clash.Meta YAML、sing-box JSON；解析 `subscription-userinfo` 请求头显示已用流量、总流量与到期时间。
  - 支持全局默认或分组独立的 `User-Agent`，可选通过当前代理更新（`subUpdateByProxy`），支持后台定时自动更新（`subAutoUpdate`，默认每隔 `12` 小时更新一次，后台每 `10` 分钟检查一次是否到期）。
  - 更新订阅时按「类型 + 名称」保留原有节点统计、链式引用和手动排序（`manualOrder` / `subOrder`），新节点追加到末尾，已下线节点自动移除，并自动去除重复节点（`DedupeList`）。
- **Clash 订阅转换**（`internal/clash/`、`internal/app/clash.go`）：
  - 导入或更新 Clash 订阅时弹出预览勾选框，可分别选择将 `proxy-groups` 转为「分组代理」、将 `rules` 按去向转为「规则集」（默认不勾选，置于用户规则之后）、将 `dns.nameserver-policy` / `hosts` 转为「DNS 复写」，并在后续更新该订阅时同步替换对应来源条目。可在分组菜单「Clash 订阅内容…」中重新调整。
- **订阅专属 DNS**（`internal/clash/subdns.go`、`SubscriptionDns.vue`）：
  - 自动识别 Clash（`nameserver` / `proxy-server-nameserver`）或 sing-box（`dns.servers`）订阅中非公共的专属 DNS 服务器；在导入时默认勾选提示，也可在「设置 → DNS → 订阅专属 DNS」中逐个开关或手动编辑。
  - 仅在连接该订阅节点时替代全局远程 DNS（`remote`）并用于直接解析该订阅节点自身域名（`resolver`），不影响其他订阅与全局 DNS；链式代理因可能跨订阅，节点域名仍沿用全局直连 DNS。
- **节点编辑与整理**：
  - 支持表单模式（覆盖 10 种常用协议及 TLS/Reality/传输层字段）或完整 sing-box 出站 JSON 编辑；支持拖拽排序、搜索、按延迟/名称/协议/默认顺序排序、批量删除、删除失效节点与跨分组一键去重（保留正在连接的节点，自动更新分组代理和链式代理引用）。
- **国旗与地区搜索**（`internal/geo/`、`internal/app/country.go`、`frontend/src/country.ts`）：
  - 支持「落地 IP」（默认，在 URL 测速时经节点查询，结果缓存 `24` 小时）或「服务器 IP」（按需下载 `sing-geoip` 数据库到本地，结果缓存 `7` 天），未探测时根据节点名称推测地区。搜索框支持国家中文名、英文名、ISO 代码与拼音首字母检索（如搜 `香港`、`HK`、`xg`）。
- **链式代理**（`ChainEditor.vue`、`internal/config/builder.go`）：
  - 支持从任意分组选取 `2` 到 `8` 个节点组成链式代理（入口 → 中转 → 落地），保存前可单独测试整条链路延迟；界面会自动提醒 HTTP/SOCKS4 代理无法转发后续 UDP 协议跳点的问题。
- **无感切换节点**（`internal/app/proxy.go`）：
  - 连接时会将当前节点所在分组内最多 `200` 个有效节点（`maxSwitchable = 200`）一并载入内核 `proxy` 选择器；同组内切换节点直接通过 Clash API 切换，不重启内核，已建立的连接不断开；切换到其他分组、修改当前节点参数或变更内核相关设置时会重启内核。若分组内存在个别被内核拒绝的节点配置，会自动回退为仅加载当前选中节点。
- **测速**（`internal/core/latency.go`、`internal/geo/probe.go`）：
  - 支持 TCP 握手测速（默认）与 URL 真实链路测速（在复用连接的第二次请求上计时，剥离首次 TLS/Reality 握手耗时）；UDP 协议（`hysteria`、`hysteria2`、`tuic`、`wireguard`、`naive` 启用 `quic`、基于 `quic` 传输的 `vmess`/`vless`/`trojan`）及链式代理总是使用 URL 测速。
  - 首次对多节点分组测速时会询问「测速后排序方式」（`default` 恢复订阅顺序 / `latency` 按延迟排序 / `none` 不改变顺序），之后可在「设置 → 订阅与测速」修改。

### 分流规则与策略组

- **路由模式**：`global`（全局代理，默认初始值）、`rule`（规则分流）、`direct`（全部直连）。
- **三种同源规则视图**（`RouteSection.vue`、`ServiceCatalog.vue`）：
  - **服务目录**（`apps`）：内置 **51** 个常用服务（分 AI、影音、社交、工具、游戏、国内 6 类，图标来自 Simple Icons），点选去向即可在规则列表顶部生成对应规则（含 Steam 商店与下载域名分离处理）。
  - **卡片**（`cards`）：集中开关常用场景（绕过中国大陆、AI 服务、流媒体、游戏下载直连）并管理自定义规则列表。
  - **路由路径**（`path`，默认视图）：将连接判定流程画成从上到下的有序管线（局域网与本机地址 → TUN 排除网段 → 屏蔽广告/各场景/自定义规则/规则集 → 其余流量），支持拖拽调整步骤顺序及隐藏未开启步骤（`routeHideOff`）。
- **「试一试」路径诊断**（`internal/app/policy.go` `TestRoute`）：
  - 输入网址、域名或 IP，高亮命中步骤与最终去向（当解析方式为默认的「接管 DNS 解析」时，本地诊断不会经代理发起远程查询，因而会跳过需要远程解析后才能匹配的 IP 规则并给出提示）。
- **规则与规则集**（`internal/store/rules.go`、`internal/config/rules.go`）：
  - 支持匹配类型：`geosite`（网站分类）、`suffix`（域名及子域名）、`domain`（完整域名）、`keyword`（域名关键词）、`regex`（域名正则）、`geoip`（IP 归属地）、`cidr`（IP / IP 段）、`process`（Linux 可执行文件名，区分大小写，如 `curl`，批量文本模式写 `process:curl`）。（Android 备份中的 `package` 规则在配置中会原样保留但不在 Linux 上生效。）
  - **规则集**（`set`）：可将多种匹配条件与远程规则集网址（`url`）合并为一个具名规则集并指定统一去向；远程规则集支持 sing-box `.srs` 二进制、`.json` 源码规则集（由 `sing-box rule-set compile` 本地编译验证），以及 Clash 规则源（YAML `payload` 或纯文本 `domain`/`ipcidr`/`classical` 列表，不支持 Clash 二进制 `.mrs`）。
  - **程序选择器**（`ProcessPicker.vue`、`internal/sys/sys_linux.go`）：读取 `/proc/<pid>/exe` 列出当前可访问的运行程序，或通过文件对话框浏览可执行文件。
- **连接页右键快速加规则**（`Connections.vue`、`connRules.ts`）：
  - 在实时连接列表右键可将目标按主域名及子域名（`suffix`）、完整域名（`domain`）、IP（`cidr`）或程序名（`process`）一键加入现有规则集、新建规则集或新建单条规则（插入在「绕过中国大陆」之前），支持提示条一键「撤销」，也可直接跳转到「试一试」诊断路径。
- **绕过中国大陆与 DNS 解析方式**（`ResolveDns.vue`、`internal/config/builder.go`）：
  - 内置 `geosite-cn.srs`、`geoip-cn.srs` 与 `geosite-geolocation-!cn.srs`（`ruleSetMirror = "local"` 时直接释放内置副本，无需联网即可生效）。
  - 已知境外网站（`geosite-geolocation-!cn`）与国内名单域名（`geosite-cn`）在路由解析步骤中跳过前置解析；其余域名在首次进入 IP 判定规则前默认使用「接管 DNS 解析」（经代理用远程 DNS 解析，防 DNS 污染），也可按需切换为「直连 DNS 解析」（界面先弹窗警示风险）。
- **分组代理（策略组）**（`PolicySection.vue`、`PolicyEditor.vue`）：
  - 支持按国家/地区（`country`）、名称关键词（`keyword`）或手动挑选（`manual`）聚合节点，工作模式可选「自动选择最快」（`urltest`，每 `10m` 检测，容差 `50ms`）或「手动指定」（`select`），并作为分流规则或场景的目标。
- **屏蔽广告**：使用 `geosite-category-ads-all` 规则集，在所有路由模式下均生效。

### 代理模式、TUN 与系统集成

- **混合代理端口**：默认监听 `127.0.0.1:2030`（HTTP 与 SOCKS5 共用），可自定义监听地址、端口（`mixedPort`）、开启允许局域网连接（监听 `::`）与流量嗅探（`sniff`）。
- **GNOME 系统代理**（`internal/sys/proxy_linux.go`、`internal/sys/session_linux.go`）：
  - 连接时通过 `gsettings` 写入当前用户的 `org.gnome.system.proxy`（`mode='manual'` 与 `http`/`https`/`ftp`/`socks` 主机端口），启用前记录原始键值。
  - 在断开连接、内核意外退出、应用正常退出或监听到 `org.gnome.SessionManager` 会话结束（注销/关机）时，仅还原当前仍等于 NextBox 写入值的字段，保留用户在连接期间外部修改的代理设置。
- **TUN 模式与特权服务**（`cmd/nextbox-service`、`internal/service/*_linux.go`、`internal/app/servicemode_linux.go`、`TunServiceRow.vue`）：
  - GUI 严禁以 `root` 身份运行（`sys.IsElevated()` 时启动直接拒绝）。
  - 系统级 TUN 由 `systemd` 服务 `nextbox-service.service`（D-Bus `org.nextbox.Service1`）托管运行 `sing-box`：首次在「设置 → TUN 模式」点击「授权当前账户」触发 **polkit**（`org.nextbox.service.authorize`）管理员认证，通过后授权记录写入 `/var/lib/nextbox/authorized/<UID>`。
  - 客户端启动 TUN 前通过 `Hello` 校验 `LinuxProtocol = 2`、版本一致及 `/usr/lib/nextbox/core/sing-box` SHA-256；服务每次调用 `StartCore` 均再次校验客户端版本、当前用户的本地活动 X11 `systemd-logind` 会话、`/var/lib/nextbox/authorized/<UID>` 及 `core/` 与授权目录的 `root` 属主和不可写权限，通过 `SanitizeLinux` 白名单校验配置，在内存接收规则集，通过 `stdin` 向内核传递配置并对日志中的密码/密钥/Token/UUID/用户名做 `[redacted]` 脱敏。
  - Linux TUN 默认参数：接口名 `nextbox0`，开启 `auto_redirect: true`、`dns_mode: "hijack"`、`iproute2_table_index` 与 `iproute2_rule_index` 为 `20220`、标记 `0x4efc`/`0x4efd`/`0x4efe`；支持 `mixed`（默认）/ `system` / `gvisor` 网络栈、`strict_route`（默认开启）、MTU（默认 `9000`）。
  - **TUN 排除网段**（`TunExcludeRow.vue`、`internal/app/tunexclude.go`）：每行一个 IP 或 CIDR，同时写入 `route_exclude_address` 与直连规则，支持实时校验无效行号及点击「从网卡添加」自动列出非环回、非 `nextbox0` 的活跃网卡网段。
  - **FakeIP**：仅在 TUN 模式下生效，分配 `198.18.0.0/15` 与 `fc00::/18` 保留地址段，支持配置排除域名列表（`fakeIpExclude`）。
- **桌面自启动**（`internal/sys/desktop_linux.go`、`internal/app/startup.go`、`autostart_log.go`）：
  - 在 `~/.config/autostart/org.nextbox.NextBox.desktop` 管理当前用户的 XDG 登录自启动（附带 `--minimized` 启动参数），实时检查条目是否存在、被禁用或指向已移动的程序路径并支持一键修复；将最近 `5` 次启动状态记录在 `~/.local/state/nextbox/autostart.json`。
- **托盘与窗口控制**（`internal/app/tray.go`、`third_party/systray/systray_unix.go`、`TitleBar.vue`）：
  - 通过 D-Bus `StatusNotifierItem`（`org.kde.StatusNotifierWatcher`）提供带状态色点的猫爪 PNG 托盘图标（未连接无点、系统代理绿点、TUN 模式红点）；右键菜单保持精简固定结构（版本标题、`显示主界面`、`退出`、`启动代理`/`关闭代理`、`TUN 模式` 开关、`路由模式` 切换），节点选择在主窗口完成。
  - 实时轮询 `IsStatusNotifierHostRegistered` 检查桌面托盘宿主是否可用：无可用托盘时禁用关闭隐藏并自动保持/恢复可见主窗口（`--minimized` 亦不会隐藏唯一入口）；标题栏最小化按钮左侧始终常驻带确认弹窗（默认聚焦「取消」）的**电源退出按钮**，在无托盘或锁定界面下均可随时安全退出。

### DNS、连接与日志诊断

- **DNS**（`internal/config/builder.go`、`internal/config/dnsoverride.go`）：
  - 远程 DNS（默认 `https://1.1.1.1/dns-query`，经 `proxy` 查询）与直连 DNS（默认 `223.5.5.5`，也作为默认节点域名解析器）支持裸 IP、`udp://`、`tcp://`、`tls://`、`quic://`、`https://`、`h3://`、`local` 与 `dhcp`；支持开启 IPv6 解析策略（关闭时 `ipv4_only`，开启时 `prefer_ipv4`）。
  - **DNS 复写**：支持按域名后缀指定独立 DNS 服务器（可选是否经代理查询），或按完整域名绑定固定 IP（生成 `hosts` DNS 服务器，优先于其他 DNS 规则执行）。
- **落地信息**（`internal/app/exit.go`、`internal/geo/asn.go`、`ExitPill.vue`）：
  - 启动页日志卡片右下角展示当前连接节点的落地信息：国旗、节点名、所属网络（ASN 与机构名，通过 `api.ip.sb` / `ipinfo.io` 经代理查询并缓存 `24` 小时）、落地 IP（默认打码显示，提供小眼睛切换与复制按钮）和延迟状态灯；连接后定时每 `5` 分钟复检，失败后 `30` 秒重试，点击胶囊可立即手动刷新。
- **实时连接与日志**（`Connections.vue`、`Logs.vue`、`internal/app/monitor.go`、`internal/logfile/`）：
  - 连接页展示实时上传/下载速度、总流量、持续时间、命中步骤（`nb-step:*` 映射为规则名/规则集/场景/兜底）、出口节点链与可识别进程名（当内核回传非绝对路径的裸 UID 时，`internal/core/api.go` 会自动置空以避免误显）；支持关键词搜索、按开始时间/下载量/上传量/速度排序、暂停刷新与关闭单条/全部连接。
  - 日志页支持 `debug`/`info`/`warn`/`error` 级别设置（`Settings`）、界面按级别过滤（全部/警告/错误）、关键词检索、页面保留行数上限（`200`/`500`/`1000`/`2000`）、自动滚动与一键复制/清空；可选开启「记录日志到文件」（写入 `~/.local/state/nextbox/logs/NextBox_*.log`，支持单文件大小上限轮转与按天过期清理）。

### 数据加密、备份、外观与更新

- **本地数据加密与锁定**（`internal/store/crypt.go`、`internal/keyring/keyring_linux.go`、`internal/vault/`、`LockScreen.vue`）：
  - 可选对 `profiles.json` 采用明文、**桌面密钥环**（`LINUX-SECRET-SERVICE-AES256GCM`，密钥通过 `org.freedesktop.secrets` D-Bus 与 `secret-tool` 保存在当前用户的 Secret Service）或**启动密码**（`PBKDF2-HMAC-SHA256` 210,000 次迭代 + `AES-256-GCM`，密码至少 `6` 位）加密保存；`settings.json` 不包含凭据，保持可读。
  - 启动时若系统密钥环未解锁或不可用，不会静默覆写密文或回退明文，而是暂停自动连接并停在锁定界面显示原因，解锁系统密钥环后可点击「解锁桌面密钥环并重试」；启动密码模式则等待用户输入密码解锁后继续自启连接流程。
- **配置备份与迁移**（`internal/app/backup.go`、`BackupSection.vue`）：
  - 支持按需勾选导出/导入：节点与订阅（含链式代理与分组代理）、分流规则、外观、其他设置；导出默认启用密码加密（`AES-256-GCM`，与 NextBox for Android 备份格式互通）。
  - 导入节点可选「合并到现有节点」（相同订阅 URL 不重复添加）或「替换现有节点」；跨平台导入时会自动过滤端口/TUN/自启动等平台专属设置（只应用通用设置与外观等，保留原 Android 备份附带的 `android.json` 与 `package` 规则）。
- **检查更新**（`internal/app/background.go`、`internal/update/update.go`、`AboutSection.vue`）：
  - 在「设置 → 关于」可手动检查 NextBox（`Efah-Dev/NextBox`）与 sing-box（`SagerNet/sing-box`）的 GitHub 最新正式版本（已连接时经本地代理请求）；可选开启每 `24` 小时自动检查（默认关闭），仅提示发现新版本，不自动下载或替换文件。
- **外观、搜索与多语言**：
  - 主题支持跟随系统 / 浅色 / 深色，可连续调节浅色/深色明暗度（`lightLevel` / `darkLevel`）与自定义主题色（含最近颜色记录）；内嵌思源黑体（Noto Sans SC）与国旗字体（Twemoji Country Flags）。
  - 设置页左上角支持实时搜索选项标题与说明文本（快捷键 `Ctrl+F`）。
  - 界面与后端日志/错误消息支持 `简体中文`、`繁體中文`、`English` 三种语言。

---

## sing-box 内核

Linux 版核心由 [scripts/build-core-linux.sh](scripts/build-core-linux.sh) 从官方源码**未经修改**编译，固定版本与参数如下：

| 项目 | 实际规格 |
|---|---|
| 安装路径 | `/usr/lib/nextbox/core/sing-box`（本地构建为 `build/bin/core/sing-box`） |
| 版本与提交 | **sing-box 1.14.4**（`v1.14.4`，commit `c005f35300ce76427dc285481ec5695f5b179cd2`） |
| 编译环境 | Go `1.26.10`（`GOTOOLCHAIN=go1.26.10`），`linux/amd64`，`CGO_ENABLED=0` |
| 编译标签 | `with_gvisor, with_quic, with_dhcp, with_wireguard, with_utls, with_clash_api, with_naive_outbound, with_purego, badlinkname, tfogo_checklinkname0` |
| 伴随组件 | `libcronet.so`（来自 sing-box 锁定的 `github.com/sagernet/cronet-go/lib/linux_amd64` `v0.0.0-20260912104006-c10c03c318db`，供 NaiveProxy 使用）与 `manifest.json`（含 SHA-256） |

与完整官方发行包相比，仅编入了 NextBox 用到的协议与功能，裁剪了 Tailscale、cloudflared、OpenVPN / OpenConnect、USB/IP、ACME 与 CCM / OCM 服务。  
由于 `nextbox-service` 会严格比对 `/usr/lib/nextbox/core/sing-box` 的 SHA-256 与应用/协议版本，`.deb` 安装环境请通过匹配的 `.deb` 安装包整体升级，不要单独手工替换系统目录中的核心文件。

---

## 数据与系统文件位置

应用遵循 XDG 标准目录（用户私有目录权限 `0700`，敏感 JSON 写入权限 `0600`）：

| 路径（默认值） | 对应环境变量 | 内容与说明 |
|---|---|---|
| `~/.config/nextbox/profiles.json` | `XDG_CONFIG_HOME` | 分组、订阅、节点、链式代理与分组代理（可选加密保存） |
| `~/.config/nextbox/settings.json` | `XDG_CONFIG_HOME` | 外观、代理端口、TUN、路由规则、DNS 等设置 |
| `~/.config/nextbox/android.json` | `XDG_CONFIG_HOME` | 从 Android 备份导入时暂存的手机端偏好，再次导出时保留 |
| `~/.local/share/nextbox/rule-set/` | `XDG_DATA_HOME` | 内置或下载/编译后的二进制 `.srs` 规则集 |
| `~/.local/share/nextbox/geoip.db` | `XDG_DATA_HOME` | 仅当节点地区选为「服务器 IP」时按需下载的 `sing-geoip` 数据库 |
| `~/.local/state/nextbox/logs/` | `XDG_STATE_HOME` | 开启「记录日志到文件」后的 `NextBox_*.log` 日志文件 |
| `~/.local/state/nextbox/autostart.json` | `XDG_STATE_HOME` | 最近 5 次开机自启结果的记录 |
| `~/.cache/nextbox/` | `XDG_CACHE_HOME` | URL 测速临时工作目录，启动时自动清理 |
| `/run/user/<UID>/nextbox/` | `XDG_RUNTIME_DIR` | 当前用户运行时的非特权核心工作目录（`config.json` 不落盘） |
| `~/.config/autostart/org.nextbox.NextBox.desktop` | `XDG_CONFIG_HOME` | 当前用户的 XDG 登录自启动桌面项 |
| `/usr/lib/nextbox/` | — | GUI、`nextbox-service` 与 `core/`（由软件包管理，只读归 `root`） |
| `/var/lib/nextbox/authorized/<UID>` | — | 已通过 polkit 授权 TUN 服务的 UID 记录（`apt purge` 时随 `/var/lib/nextbox` 清除） |

---

## 常见问题

**为什么不能用 `sudo nextbox`，或 Wayland 下打不开？**  
Ubuntu 版 GUI 严格以普通登录用户运行，`internal/app/run.go` 与 `/usr/bin/nextbox` 会主动拒绝 `root` 启动；当前移植目标为 **Ubuntu 22.04 amd64 / GNOME on X11**，请在登录界面齿轮菜单选择 **Ubuntu on Xorg**。

**TUN 模式打不开怎么办？**  
确认已使用 `.deb` 正常安装且 `nextbox-service.service` 正在运行（`systemctl status nextbox-service.service`），然后在「设置 → TUN 模式 → 服务模式」点击「授权当前账户」完成一次 polkit 管理员认证。若刚升级版本导致应用与服务/内核版本不一致，请确认已完整退出所有旧 GUI 进程后重新安装匹配的 `.deb` 包。

**开启桌面密钥环加密后提示锁定无法连接？**  
说明系统 Secret Service（通常是 `gnome-keyring`）当前处于锁定状态或尚未就绪。NextBox 会保护原始密文不变并暂停自动连接；请在系统解锁密钥环后点击界面的「解锁桌面密钥环并重试」。若密钥已丢失或跨机器迁移，请使用此前导出的密码加密备份恢复。

**不开托盘扩展能正常使用和退出吗？**  
可以。当桌面未注册可用 `StatusNotifierWatcher` 托盘宿主时，关闭按钮与 `--minimized` 都不会隐藏主窗口，避免应用退到后台失去控制入口；随时可点击标题栏最小化按钮左侧的**电源按钮**并确认退出。

**开启「绕过中国大陆」后，个别国内网站仍走代理？**  
内置 `geosite-cn` 名单中的域名会直接直连；不在名单中的域名在路由判定到 IP 步骤时按「解析方式」处理。默认的「接管 DNS 解析」可防止污染，但少数使用海外 CDN 的国内站点可能返回境外 IP 而被判走代理。可为该站点单独添加「域名 → 直连」规则，或在「设置 → 分流规则」中改用「直连 DNS 解析」（有污染提示）。

**订阅专属 DNS 和 DNS 复写有什么区别？**  
**DNS 复写**按域名生效（例如为指定流媒体域名指定解锁 DNS 或绑定固定 IP），无论当前连接哪个节点都适用；**订阅专属 DNS** 按订阅分组生效，仅在连接该订阅的节点时替代全局远程 DNS 并用于解析该订阅的节点域名。

**Clash 订阅的规则会覆盖我自己的规则吗？**  
不会。Clash 规则默认不导入；勾选后仅转换成规则集并放在你自己的规则之后，订阅更新时也只替换由该订阅生成的条目。

**规则集支持哪些格式？**  
支持 sing-box 二进制 `.srs`、源码 `.json`（自动调用内核编译验证），以及 Clash 规则源（YAML `payload` 或纯文本列表）。不支持 Clash 二进制 `.mrs` 格式。

**切换节点会断网吗？**  
同分组内（最多 200 个节点）一起载入内核，切换时通过 Clash API 热切换，已建立连接继续完成，新连接走新节点；跨分组切换、修改节点配置或更改路由/DNS/端口设置会重启内核。

**Linux 下程序规则怎么填？为什么有些连接没显示程序名？**  
Linux 程序规则按可执行文件名匹配且区分大小写（例如 `curl`，批量文本中使用 `process:curl`，不要带 `.exe`）。对于容器、沙箱或私有 PID 命名空间内的流量，若内核仅回传 UID 而无绝对可执行路径，NextBox 会隐藏程序名并继续匹配后续规则，不会将 UID 误当作程序名。

**开着 Tailscale / ZeroTier 时 TUN 模式连不上组网设备？**  
在「设置 → TUN 模式 → TUN 排除网段」添加对应网段（如 Tailscale 的 `100.64.0.0/10`），或直接点击「从网卡添加」选择对应接口网段。

**WireGuard 节点或某些 Xray 链接导入/连接报错？**  
XHTTP 传输、VLESS 加密等 Xray 专有字段不受 sing-box 支持，导入时会被跳过并在日志说明原因；WireGuard 节点若带有仅 `tcp` 或仅 `udp` 的旧版 `network` 限制，Linux 转换器会显式报错拒绝（sing-box 1.14.4 `wireguard` endpoint 已无该字段）。

**2030 端口被占用怎么办？**  
在「设置 → 代理端口」修改「混合代理端口」。

---

## 版本功能演进

- **2.4.1（含 Ubuntu 22.04 移植候选版 `2.4.1~ubuntu22.04.6`）**：一键测速与首次测速排序提示、备份包含外观细节修复；Ubuntu 移植引入非特权 GUI + `systemd`/D-Bus/polkit 服务模式、GNOME `gsettings` 代理租约与会话注销恢复、XDG 标准路径、桌面密钥环加密、Linux TUN/WireGuard 转换与隔离命名空间验证门禁。
- **2.4.0**：Clash 订阅转换、订阅专属 DNS、DNS 复写、连接页右键加入规则（含撤销）、测速后排序、更新订阅保留顺序。
- **2.3.0**：规则集、服务模式、连接页显示命中规则、选择程序、设置搜索。
- **2.2.0**：服务目录、多选网站分类、删除重复节点、落地 IP 的 ASN 识别。
- **2.1.0**：NaiveProxy、路由路径视图、TUN 排除网段。
- **2.0.0**：分组代理、新版分流规则与场景、加密备份与本地加密、FakeIP、开机自启检测。
- **1.2.0**：链式代理、拖拽排序、国旗与按国家搜索。
- **1.1.0**：同组节点无感切换、订阅自动更新、版本检查。
