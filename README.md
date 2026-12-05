<p align="center">
  <img src="docs/logo.png" width="120" alt="NextBox logo">
</p>

<h1 align="center">NextBox (Ubuntu)</h1>

<p align="center">
  基于 sing-box 内核的 Ubuntu 桌面代理客户端（GNOME X11）
</p>

<p align="center">
  <img src="https://img.shields.io/badge/Platform-Ubuntu%2022.04%20amd64%20%C2%B7%20GNOME%20X11-E95420" alt="Platform">
  <img src="https://img.shields.io/badge/NextBox-2.4.1-f472b6" alt="NextBox Version">
  <img src="https://img.shields.io/badge/sing--box-1.14.4-5B6678" alt="sing-box">
  <a href="LICENSE"><img src="https://img.shields.io/badge/License-GPL--3.0--or--later-blue" alt="License"></a>
</p>

<p align="center">
  <b>简体中文</b> · <a href="README_EN.md">English</a> · <a href="docs/ubuntu/installation.md">安装文档</a> · <a href="docs/ubuntu/development.md">开发构建</a> · <a href="docs/ubuntu/validation.md">测试门禁</a>
</p>

> **Fork 说明与致谢**  
> 本项目 Fork 自 [**Efah-Dev/NextBox**](https://github.com/Efah-Dev/NextBox)（基于 v2.4.1）。在此向原作者 **[Efah-Dev](https://github.com/Efah-Dev)** 致以诚挚的感谢与敬意——感谢原作者打造了架构清晰、功能完整且界面优雅的 NextBox 客户端。  
> 本仓库为**个人自用及按需修改**而维护，专注于 **Ubuntu 22.04 amd64 / GNOME X11** 桌面环境下的本地化适配、系统服务集成与持续使用维护。

> NextBox 是独立开源项目，与 SagerNet / sing-box 以及 MatsuriDayo / nekoray **没有任何隶属或背书关系**。

---

## 目录

- [项目用途](#项目用途)
- [环境要求](#环境要求)
- [安装步骤](#安装步骤)
- [配置说明](#配置说明)
- [使用方法](#使用方法)
- [维护者指南](#维护者指南)
- [致谢与许可证](#致谢与许可证)

---

## 项目用途

**NextBox** 是基于 [sing-box](https://github.com/SagerNet/sing-box)（`v1.14.4`）内核的桌面图形代理客户端，采用 **Wails v2 + Vue 3** 构建，延续 [NekoBox for PC（nekoray）](https://github.com/MatsuriDayo/nekoray) 的功能体系，面向日常代理连接、规则分流、订阅管理与流量诊断场景：

- **协议与订阅**：支持 Shadowsocks（含 ShadowTLS v3）、VMess、VLESS（含 Reality / `xtls-rprx-vision`）、Trojan、Hysteria / Hysteria2、TUIC、AnyTLS、NaiveProxy（HTTP/2 与 HTTP/3）、SOCKS、HTTP、SSH 及 WireGuard（运行时自动转换为 `endpoints`）；支持 Base64 链接列表、Clash / Clash.Meta YAML、sing-box JSON 订阅，以及 Clash 分组/规则/DNS 按需转换和订阅专属 DNS 隔离。
- **可控分流与链式代理**：内置 `geosite-cn`、`geoip-cn`、`geosite-geolocation-!cn` 开箱绕过中国大陆；提供「服务目录」「卡片」「路由路径」三种同源规则视图与「试一试」命中诊断；支持 2–8 跳链式代理、策略组（`select` / `urltest`）、同组最多 200 节点热切换（不断开已有连接）与连接页右键加规则（支持撤销）。
- **权限隔离桌面架构**：GUI 始终以普通桌面用户运行；本地混合代理端口与 GNOME 系统代理无需特权；TUN 全局接管由独立的 `systemd` / D-Bus 系统服务 `nextbox-service` 托管，经 **polkit** 一次性授权当前活动 X11 会话用户后按需启停内核。

---

## 环境要求

### 运行环境（使用 `.deb` 安装包）

- **操作系统与桌面**：**Ubuntu 22.04 amd64**，桌面会话需使用 **GNOME on X11**（登录界面右下角齿轮菜单选择 **Ubuntu on Xorg**）。暂不支持 Wayland、其他桌面环境与其他发行版；GUI 严禁使用 `sudo` 或 `root` 启动。
- **系统运行依赖**（通过 `apt install ./文件名.deb` 自动从 Ubuntu 官方 `jammy` / `jammy-updates` / `jammy-security` 源安装，**无需 Go、Node.js 或开发头文件**）：
  - `libwebkit2gtk-4.1-0 (>= 2.50.4)`、`libgtk-3-0 (>= 3.24.33)`
  - `libsecret-tools`、`dbus`、`policykit-1`、`systemd`、`init-system-helpers (>= 1.52)`
  - `libglib2.0-bin`、`gsettings-desktop-schemas`、`hicolor-icon-theme`、`ca-certificates`
  - 推荐安装：`gnome-keyring`（用于桌面密钥环加密存储节点）

### 构建环境（从源码编译 / 二次开发）

- **工具链**：Go `1.25+`（实测与 CI 使用 Go `1.26.8`；内核构建脚本固定使用 `GOTOOLCHAIN=go1.26.10`）、Node.js `24` LTS、Wails CLI `v2.17.0`
- **系统开发与打包依赖**：
  ```bash
  sudo apt-get update
  sudo apt-get install -y build-essential pkg-config libgtk-3-dev libwebkit2gtk-4.1-dev \
    dpkg-dev binutils file python3 python3-gi gir1.2-gtk-3.0 hicolor-icon-theme \
    desktop-file-utils libsecret-tools policykit-1 iproute2 nftables util-linux
  ```

---

## 安装步骤

### 方式一：安装 `.deb` 软件包

在获得构建生成的 `nextbox_<版本>_amd64.deb` 与 `.sha256` 后，于文件所在目录执行：

```bash
sha256sum -c nextbox_2.4.1~ubuntu22.04.6_amd64.deb.sha256
sudo apt update
sudo apt install ./nextbox_2.4.1~ubuntu22.04.6_amd64.deb
```

> 请使用 `sudo apt install ./文件名.deb` 解析系统依赖，不要仅用 `dpkg -i` 忽略缺失依赖。

#### 升级与卸载

- **覆盖升级**：先在应用内断开连接并完全**退出**（关闭到托盘不等于退出），然后直接执行 `sudo apt install ./新版本.deb`。安装脚本会自动停止旧版 `nextbox-service`、重载 D-Bus/systemd 配置并保留用户配置。
- **卸载**：
  ```bash
  sudo apt remove nextbox   # 停止服务并移除程序文件，保留用户主目录数据
  sudo apt purge nextbox    # 额外清除 /var/lib/nextbox 授权状态，仍不删除用户主目录
  ```

### 方式二：从源码编译与打包

```bash
# 1. 安装 Wails CLI 与 Go 依赖
go install github.com/wailsapp/wails/v2/cmd/wails@v2.17.0
go mod download

# 2. 编译并校验固定的 sing-box 内核与 libcronet.so
./scripts/build-core-linux.sh
./scripts/verify-core-linux.sh

# 3. 编译前端类型检查与 GUI（输出 build/bin/nextbox）
./scripts/build-linux.sh

# 4. 编译特权 TUN 服务（版本须与 wails.json 一致）
go build -trimpath -tags webkit2_41 -o build/bin/nextbox-service -ldflags '-X main.Version=2.4.1' ./cmd/nextbox-service

# 5. 组装并校验 .deb 安装包（输出至 build/packages/）
./scripts/build-deb.sh
```

> 构建产物默认为 `2.4.1~ubuntu22.04.6`，可通过 `VERSION=<自定义版本> ./scripts/build-deb.sh` 覆盖；本地开发可直接运行 `./build/bin/nextbox`（系统级 TUN 服务需通过 `.deb` 部署 `nextbox-service`）。

---

## 配置说明

### 1. 文件与目录布局

用户数据严格遵循 XDG 规范（私有目录权限 `0700`，敏感文件权限 `0600`）：

| 用途 | 默认路径 | 说明 |
|---|---|---|
| 配置与节点库 | `~/.config/nextbox/` | `profiles.json`（可选加密）、`settings.json`、`android.json`（受 `XDG_CONFIG_HOME` 控制） |
| 日志与自启记录 | `~/.local/state/nextbox/` | `logs/`（按需开启文件日志）、`autostart.json`（受 `XDG_STATE_HOME` 控制） |
| 规则集与 GeoIP | `~/.local/share/nextbox/` | `rule-set/*.srs`、`geoip.db`（受 `XDG_DATA_HOME` 控制） |
| 测速临时缓存 | `~/.cache/nextbox/` | 测速临时目录，启动时自动清理（受 `XDG_CACHE_HOME` 控制） |
| 登录自启动项 | `~/.config/autostart/org.nextbox.NextBox.desktop` | 仅管理当前用户的 XDG 桌面自启动 |
| 会话运行目录 | `/run/user/<UID>/nextbox/` | 运行时临时套接字/状态目录（受 `XDG_RUNTIME_DIR` 控制） |
| 程序安装目录 | `/usr/lib/nextbox/`、`/usr/bin/nextbox` | 主程序、`nextbox-service`、`core/{sing-box,libcronet.so,manifest.json}` |
| 系统服务与授权 | `/lib/systemd/system/nextbox-service.service` | D-Bus/polkit 配置与 `/var/lib/nextbox/authorized/<UID>` 授权标记 |
| 构建清单与许可 | `/usr/share/doc/nextbox/` | `build-info.json`（版本、源码摘要、SHA-256）、`licenses/`、Ubuntu 文档 |

### 2. 核心配置项

- **代理端口**：默认监听 `127.0.0.1:2030`（HTTP 与 SOCKS5 共用混合端口），可选开启「允许局域网连接」（监听 `::`）与「流量嗅探」（TLS / HTTP 域名识别）。
- **GNOME 系统代理**：默认在连接时写入 `org.gnome.system.proxy`（`http`/`https`/`ftp`/`socks`），记录原始键值，并在断开、程序退出、内核异常或 GNOME 会话注销时仅恢复仍由 NextBox 持有的字段。
- **TUN 模式**：Linux 下自动创建 `nextbox0` 接口并启用 `auto_redirect` 与 `dns_mode: hijack`（iproute2 表/规则索引 `20220`、路由标记 `0x4efc`/`0x4efd`/`0x4efe`）；默认堆栈 `mixed`（可选 `system` / `gvisor`）、MTU `9000`、`strict_route: true`；支持「TUN 排除网段」（可从系统网卡自动提取）及 FakeIP（`198.18.0.0/15` / `fc00::/18` 与排除域名列表）。
- **DNS**：默认远程 DNS `https://1.1.1.1/dns-query`（经代理）、直连 DNS `223.5.5.5`；支持 `udp://`、`tcp://`、`tls://`、`quic://`、`https://`、`h3://`、`local` 与 `dhcp`；支持按域名配置 **DNS 复写**（指定解析服务器或固定 IP）以及独立的**订阅专属 DNS**。
- **本地加密与备份**：在「设置 → 数据与备份」中可选择对 `profiles.json` 采用明文、**桌面密钥环**（基于 `org.freedesktop.secrets` 与 `secret-tool`，封装为 `LINUX-SECRET-SERVICE-AES256GCM`）或**启动密码**（`PBKDF2-HMAC-SHA256` 210,000 次 + `AES-256-GCM`）保存；支持导出/导入密码加密的跨设备备份（`settings.json` 不加密）。
- **图形渲染环境变量**：为规避部分 X11 驱动下的 WebKitGTK DMA-BUF 空白渲染问题，Linux 启动时若未设置 `WEBKIT_DISABLE_DMABUF_RENDERER`，会自动默认设为 `1`；如需测试硬件渲染，可在启动前显式导出 `WEBKIT_DISABLE_DMABUF_RENDERER=0`。

---

## 使用方法

1. **启动应用**：在 **Ubuntu on Xorg** 会话中从应用菜单启动 **NextBox**，或在终端以普通用户运行 `nextbox`（`/usr/bin/nextbox` 会阻止 root 或非 X11 会话运行）。
2. **添加节点**：进入「节点」页，点击「添加订阅」（支持 Base64 / Clash YAML / sing-box JSON）或复制分享链接后点「导入」。若为 Clash 订阅，可按需勾选要同步转换的分组、规则与 DNS。
3. **测速与选点**：点击测速按钮测试当前分组（默认 TCP 测速，可在「设置 → 订阅与测速」切换 URL 测速；UDP 协议与链式代理固定使用 URL 测速），并可选择按延迟排序或保留订阅原始顺序。同分组最多 200 个节点支持连接状态下直接点选切换而不断流。
4. **选择代理模式并连接**：
   - **仅本地代理端口**：关闭系统代理与 TUN，在浏览器或命令行（如 `--proxy socks5h://127.0.0.1:2030`）手动指向混合端口。
   - **系统代理**：开启「连接时设置系统代理」，在「启动」页选择路由模式（全局代理 / 规则分流 / 全部直连）后点击「连接」。
   - **TUN 模式**：首次使用需在「设置 → TUN 模式」点击「授权当前账户」并通过一次 polkit 管理员认证，授权后即可在「启动」页随时一键开关 TUN。
5. **查看连接、日志与安全退出**：
   - 在「连接」页可实时查看目标、命中规则、出口节点与流量速率，右键连接可将主域名、完整域名或进程名快速加入规则或规则集。
   - 桌面存在 `StatusNotifierItem` 托盘扩展时支持关闭隐藏到托盘及右键快捷操作；若桌面无托盘扩展，应用会自动保持主窗口可见。随时可点击标题栏最小化左侧的**电源按钮**并确认退出，以彻底停止代理并清理系统代理/TUN 路由。

---

## 维护者指南

### 1. 内核与特权服务约束

- **内核版本锁定**：`scripts/build-core-linux.sh` 固定拉取校验后的 `github.com/sagernet/sing-box@v1.14.4`（commit `c005f35300ce76427dc285481ec5695f5b179cd2`）及对应的 `cronet-go/lib/linux_amd64`（`libcronet.so`），编译标签固定为：
  `with_gvisor,with_quic,with_dhcp,with_wireguard,with_utls,with_clash_api,with_naive_outbound,with_purego,badlinkname,tfogo_checklinkname0`
- **服务安全校验**：`nextbox-service`（`internal/service/server_linux.go`）在每次 `StartCore` 时均会校验：
  1. 调用者与 GUI 客户端版本（`--version` 输出 JSON 与 `LinuxProtocol = 2`）及 `/usr/lib/nextbox/core/sing-box` SHA-256 完全匹配；
  2. `/usr/lib/nextbox/core`、`sing-box`、`libcronet.so` 与 `/var/lib/nextbox` 均归 `root` 所有且不可被普通用户写入；
  3. 调用者属于已授权 UID 且处于有效的本地活动 X11 `systemd-logind` 会话；
  4. 配置经过 `SanitizeLinux` 白名单校验，规则集由内存传输，运行配置经 `stdin` 注入且日志凭据自动脱敏；会话关闭、D-Bus 断开或服务停止时自动回收内核与路由。

### 2. 关键实现边界与注意事项

- **WireGuard 运行时转换**：`internal/config/wireguard_linux.go` 在生成运行配置时将旧式 `wireguard` 出站转换为 sing-box 1.14.4 `endpoints` 而不改写磁盘节点 JSON；若节点设置了仅 `tcp` 或仅 `udp` 的旧版 `network` 限制，会显式报错拒绝。
- **Linux 进程规则与隐私保护**：Linux 进程规则按可执行文件名匹配且区分大小写（例如 `curl`，批量文本中使用 `process:curl`）。当进程识别仅返回 UID 而无绝对路径时，`internal/core/api.go` 会将其置空以避免误将 UID 当作程序名展示或匹配。
- **当前候选版验收状态**：自动化构建与隔离网络测试通过不代表真实桌面全场景已验收。剩余桌面会话生命周期、polkit 取消/跨用户拒绝、完整 GUI + 服务 TUN 矩阵与干净系统安装升级检查见 [validation.md](docs/ubuntu/validation.md)。

### 3. 常用验证与测试命令

```bash
# 基础门禁与竞争检测（需先执行 ./scripts/verify-core-linux.sh）
set -o pipefail
./scripts/verify-core-linux.sh
npm --prefix frontend run typecheck
PYTHONDONTWRITEBYTECODE=1 python3 scripts/test-verify-go-tests.py
go vet -tags webkit2_41 ./...
mkdir -p build/test-results
go test -json -count=1 -tags webkit2_41 ./... | tee build/test-results/build.jsonl
python3 scripts/verify-go-tests.py --suite build build/test-results/build.jsonl
go test -race -tags webkit2_41 ./internal/app ./internal/core ./internal/service ./internal/sys

# 隔离命名空间与协议专项测试（不修改宿主机代理与路由）
./scripts/test-dns-quic-linux.sh -json | tee build/test-results/dns-quic.jsonl
python3 scripts/verify-go-tests.py --suite dns-quic build/test-results/dns-quic.jsonl
NEXTBOX_TEST_TUN_NAMESPACE=1 go test -json -count=1 -tags webkit2_41 ./internal/core -run '^TestTUNNamespaceTraffic$' | tee build/test-results/tun.jsonl
python3 scripts/verify-go-tests.py --suite tun build/test-results/tun.jsonl
NEXTBOX_TEST_PROTOCOL_NAMESPACE=1 go test -json -count=1 -tags webkit2_41 ./internal/core -run '^TestProtocolNamespaceTraffic$' | tee build/test-results/protocol-namespace.jsonl
python3 scripts/verify-go-tests.py --suite protocol-namespace build/test-results/protocol-namespace.jsonl
NEXTBOX_TEST_PROCESS_NAMESPACE=1 go test -json -count=1 -tags webkit2_41 ./internal/core -run '^TestProcessIdentityNamespaceTraffic$' | tee build/test-results/process-namespace.jsonl
python3 scripts/verify-go-tests.py --suite process-namespace build/test-results/process-namespace.jsonl

# .deb 包结构/依赖/图标/权限校验与前端退出回归测试
./scripts/verify-package.sh build/packages/nextbox_2.4.1~ubuntu22.04.6_amd64.deb
node --test frontend/tests/exit.test.mjs
```

### 4. 仓库结构与专题文档

<details>
<summary>目录结构</summary>

```text
main.go                      程序入口：启动参数与内嵌前端/翻译/地区词典
cmd/
  genicon/                   应用图标生成工具
  nextbox-service/           特权 TUN 系统服务入口（支持 --version 元数据查询）
internal/
  app/                       Wails 绑定 API、窗口/托盘、XDG 路径、连接/测速/备份/服务控制
  clash/                     Clash 订阅分组/规则/DNS 转换、规则源转换、订阅专属 DNS 识别
  config/                    sing-box 1.12+ 配置生成器、DNS 复写、Linux TUN 与 WireGuard 转换
  core/                      sing-box 进程管理、Clash API 客户端、测速与协议/命名空间测试
  geo/                       落地 IP/国家/ASN 探测、sing-geoip 查询、节点地区推测
  i18n/                      多语言字典加载（简体中文、繁體中文、English）
  icon/                      矢量猫爪状态图标生成（PNG）
  keyring/                   Linux Secret Service（D-Bus + secret-tool）密钥封装
  link/                      分享链接解析/导出与 Base64/Clash/sing-box 订阅解析
  logfile/                   日志轮转与保留清理
  ruleset/                   内嵌基础规则集（geoip-cn、geosite-cn、geosite-geolocation-!cn）
  service/                   D-Bus 系统服务、polkit/logind 校验、配置清洗与凭据脱敏
  store/                     数据模型、JSON 持久化、去重与加密存储状态机
  sub/                       订阅下载与流量头部解析
  sys/                       GNOME gsettings 代理租约、XDG 自启动、/proc 进程与桌面会话集成
  update/                    GitHub Releases 只读版本检查
  vault/                     AES-256-GCM 加密封装（PBKDF2 与 Secret Service）
frontend/
  src/                       Vue 3 + TypeScript 桌面界面
  tests/                     基于 Playwright 的退出与托盘交互回归测试
packaging/linux/             systemd unit、D-Bus/polkit 策略、desktop 入口、维护脚本、图标与构建清单生成
scripts/                     内核/GUI/deb 构建与验证脚本、测试门禁（verify-go-tests.py）
test/fixtures/dnsquic/       独立的 DoQ / DoH3 回环测试夹具模块
third_party/systray/         本地修订版 fyne.io/systray（StatusNotifierItem 托盘支持）
docs/ubuntu/                 Ubuntu 开发、安装、使用、数据、内核与验收专题文档
.github/workflows/build.yml  Ubuntu 22.04 amd64 候选构建与门禁工作流
```

</details>

- [Ubuntu 开发构建](docs/ubuntu/development.md) — 工具链、构建命令、CI 门禁与仓库范围
- [Ubuntu 安装与维护](docs/ubuntu/installation.md) — `.deb` 安装、polkit 授权、服务诊断、升级与卸载
- [Ubuntu 网络模式与日常操作](docs/ubuntu/network-usage.md) — 本地端口 / GNOME 代理 / TUN、排除网段与 DNS 边界
- [Ubuntu 数据与桌面操作](docs/ubuntu/data-and-desktop.md) — XDG 目录、密钥环/密码解锁、备份与窗口托盘行为
- [Linux 内核构建与验证](docs/ubuntu/core.md) — 固定 sing-box `v1.14.4` 与 `libcronet.so` 构建及校验
- [本地 Linux 协议实流量夹具](docs/ubuntu/protocol-fixtures.md) — 协议实流量矩阵、Naive H3 与 WireGuard 兼容边界（英文）
- [隔离 TUN 测试](docs/ubuntu/tun-namespace.md) — 基于 `unshare` 的三栈 TUN / DNS / 链式代理验证
- [Ubuntu 回归测试与待验收事项](docs/ubuntu/validation.md) — 自动化门禁与剩余验收清单

---

## 致谢与许可证

- **致谢原作者**：再次感谢 [**Efah-Dev**](https://github.com/Efah-Dev) 开发并开源 [**NextBox**](https://github.com/Efah-Dev/NextBox)，本仓库的所有核心功能与 UI 设计均源自上游项目。
- **关联开源项目**：[MatsuriDayo/nekoray](https://github.com/MatsuriDayo/nekoray)、[SagerNet/sing-box](https://github.com/SagerNet/sing-box)、[sing-geosite](https://github.com/SagerNet/sing-geosite)、[sing-geoip](https://github.com/SagerNet/sing-geoip)、[Wails](https://wails.io)、[Vue](https://vuejs.org)、[fyne systray](https://github.com/fyne-io/systray)、[godbus/dbus](https://github.com/godbus/dbus)、[maxminddb-golang](https://github.com/oschwald/maxminddb-golang)、[Noto Sans SC](https://github.com/notofonts/noto-cjk)、[Simple Icons](https://github.com/simple-icons/simple-icons)、[Twemoji](https://github.com/twitter/twemoji)。
- 构建生成的 `.deb` 包会在 `/usr/share/doc/nextbox/licenses/` 自动收集实际编译依赖组件的完整许可证文本。

**许可证**：[GPL-3.0-or-later](LICENSE)。请在遵守您所在国家或地区法律法规的前提下使用本软件。
