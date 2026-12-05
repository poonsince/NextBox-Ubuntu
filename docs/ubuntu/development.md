# Ubuntu 开发构建（实施中）

目标：Ubuntu 22.04 amd64 / GNOME X11。Wayland 和其他平台属于后续版本。
Windows 源码基线：NextBox 2.4.1，c6e1601d1f61fede1e24fef6c165612a6c93f24a。
本目录独立于原 Windows 源码；当前是可构建、可运行的候选实现，尚未完成全部移植验收。

构建脚本默认生成 `2.4.1~ubuntu22.04.6` 候选包，可通过 `VERSION` 覆盖。
安装包、前端依赖和构建输出由本地构建生成，不随源码提交。

## 工具链与依赖

2026-11-27 本机已验证 Ubuntu 22.04.5、Go 1.26.8、Node 24.20.0、npm 11.19.0、Wails 2.17.0。
应用 Go 模块最低 1.25.0，实际使用 1.26.8；核心使用脚本固定的 Go 1.26.10。
GTK 3.24.33-1ubuntu2.2、WebKitGTK 2.50.4-0ubuntu0.22.04.1 来自 Ubuntu 官方更新源。
构建依赖为 build-essential、pkg-config、libgtk-3-dev、libwebkit2gtk-4.1-dev；
打包另需 dpkg-dev、binutils、file、python3、python3-gi、gir1.2-gtk-3.0、hicolor-icon-theme。
图标生成和 GTK 查找检查使用 `/usr/bin/python3`，可无显示服务器运行。
运行依赖由包内 Depends 声明，用户无需 Go、Node 或开发头文件。
Wails doctor 的默认 WebKit 4.0 提示不替代本项目 WebKit 4.1 的链接检查。

## 从干净源码构建

```bash
export PATH="$HOME/sdk/go1.26.8/bin:$HOME/go/bin:$PATH"
go install github.com/wailsapp/wails/v2/cmd/wails@v2.17.0
go mod download
./scripts/build-core-linux.sh
./scripts/verify-core-linux.sh
./scripts/build-linux.sh
go build -trimpath -o build/bin/nextbox-service -ldflags '-X main.Version=2.4.1' ./cmd/nextbox-service
go test -tags webkit2_41 ./...
go vet -tags webkit2_41 ./...
./scripts/build-deb.sh
```

`build-linux.sh` 安装锁文件依赖、执行前端类型检查、以 `webkit2_41` 和 `-trimpath` 编译。前端目标 ES2020/Safari15。
应用输出 `build/bin/nextbox`，核心在相邻 `core/`，安装位置对应 `/usr/lib/nextbox`。
`.github/workflows/build.yml` 保留原 Windows job，新增 `ubuntu-2204` job：固定 Go/Node/Wails，先构建并强制校验核心与 Cronet，再构建 GUI/服务、执行 vet/test/race、组装并验证 deb，最后上传包和校验和。核心资源缺失会在测试前失败，不能靠资源缺失时 Skip 通过。

Ubuntu job 还显式启用 `TestTUNNamespaceTraffic`；隔离能力、ip/nft 命令或核心缺失时失败。该测试不操作 runner 的宿主机网络，详情见 [tun-namespace.md](tun-namespace.md)。上传产物明确标为 candidate；受限 WireGuard `network` 兼容、干净系统安装和会话等剩余验收仍须完成，绿色构建不能作为发行验收。

服务支持普通用户执行 `build/bin/nextbox-service --version`，输出编译时应用版本及 D-Bus 协议版本，不连接系统总线、不启动服务或内核。打包时读取此 JSON 检查实际版本，避免 `-trimpath` 去掉构建元数据后的字符串误判。
本机 VMware X11 的 DMA-BUF 路径曾出现空白/不重绘，Linux 默认设置 `WEBKIT_DISABLE_DMABUF_RENDERER=1`；显式环境值优先。
这项兼容设置仍需在实体 GPU 上评估性能，不代表所有显卡验收完成。

## 运行和独立验证

```bash
./build/bin/nextbox
NEXTBOX_TEST_DESKTOP_KEYRING=1 go test ./internal/store -run TestDesktopKeyringRoundTrip -count=1 -v
go test -race ./internal/core -run '^TestLocalProtocolTraffic$' -count=1 -v
./scripts/test-dns-quic-linux.sh -v
NEXTBOX_TEST_SUBSCRIPTION=/绝对路径/订阅.yaml go test ./internal/core -run '^TestExternalSubscription$' -count=1 -v
```

订阅测试只显式启用时联网，以匿名编号输出结果，不保存订阅或打印地址、凭据、原始核心错误。
普通单元测试默认跳过外部订阅和真实密钥环用例。缺核心的旧集成测试也可能 Skip，
因此必须先执行 verify-core-linux.sh；测试命令退出 0 不等于整个协议/桌面/服务验收完成。
WireGuard 在单独显式启用的隔离命名空间中，已通过普通配置的主连接/延迟路径实流量与停止对端负控；
普通协议测试不代替该用例。默认或同时允许 TCP/UDP 的配置已有转换检查，旧 TCP-only/UDP-only
`network` 限制仍不兼容，任务 7.6 保持未完成。参见 [protocol-fixtures.md](protocol-fixtures.md)。
DNS 六种传输、订阅 DNS、规则源、退出功能和命名空间套件的运行方式见
[回归测试与待验收事项](validation.md)。DoQ/H3 使用独立测试模块，不增加应用依赖。

## 源码与生成物

源码仓库保留 Go/Vue 源码、测试夹具、依赖锁文件、`third_party/systray` 本地修订、
内嵌规则集、图标、Windows 构建模板以及打包脚本。`docs/render/` 是 README 图片的生成源码，
`docs/logo.png`、`docs/preview*.png` 是 README 所需展示资源。

`build/bin/`、`build/packages/`、`build/test-results/`、`frontend/node_modules/`、
`frontend/wailsjs/` 和 `frontend/dist/` 中的构建输出均被忽略。`frontend/dist/.gitkeep`
只保证干净检出时 Go embed 的目录存在，不是可运行的前端，GUI 构建仍须生成真实资源。
Python 缓存和临时验收截图也不提交。打包只需要当前文档，不依赖历史截图或日志。

## 当前平台边界

已实现 XDG 私有目录、GNOME 代理字段所有权恢复、桌面密钥环/密码模式、Linux 核心进程、
Linux TUN 配置、D-Bus/polkit 服务、PNG 托盘、常驻退出入口、XDG 自启动和 `.deb` 组装。
GUI 拒绝 root；服务缺失、版本不兼容或当前用户未授权时不允许 TUN。
真实会话、服务完整矩阵、协议兼容差异和干净系统安装维护仍有待验收项，见
[validation.md](validation.md)。构建通过不等于最终发行验收通过。
