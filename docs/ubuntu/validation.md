# Ubuntu 回归测试与待验收事项

目标平台：Ubuntu 22.04 amd64 / GNOME X11。安装包仍为候选版。
仓库保留测试源码、夹具、构建脚本和操作文档；每次运行产生的截图、日志、
JSON 事件和安装包不入库。测试报告应随对应候选构建单独保存，不能用历史结果代替本次验收。

## 自动检查

先按 [开发构建](development.md) 准备工具链、核心和前端。以下命令在仓库根目录执行：

```bash
set -o pipefail
./scripts/verify-core-linux.sh
npm --prefix frontend run typecheck
PYTHONDONTWRITEBYTECODE=1 python3 scripts/test-verify-go-tests.py
go vet -tags webkit2_41 ./...
mkdir -p build/test-results
go test -json -count=1 -tags webkit2_41 ./... | tee build/test-results/build.jsonl
python3 scripts/verify-go-tests.py --suite build build/test-results/build.jsonl
go test -race -tags webkit2_41 ./internal/app ./internal/core ./internal/service ./internal/sys
```

普通测试会跳过未显式启用的外部订阅、真实桌面密钥环、已安装服务及命名空间场景。
缺少核心时部分集成测试也会跳过，必须先验证核心；门禁会拒绝必需用例缺失、跳过或失败。
完整 CI 步骤保存在 `.github/workflows/build.yml`。

| 范围 | 测试源码与说明 |
| --- | --- |
| 节点、订阅、策略和备份 | `internal/store`、`internal/sub`、`internal/clash`、`internal/app` 的测试 |
| 六种 DNS 传输、订阅 DNS、规则源和路由矩阵 | `internal/core/*dns*_test.go`、`route_matrix_linux_test.go`、`internal/app/ruleset*_linux_test.go` |
| 本地协议、Reality/Vision、Naive H3、WireGuard 兼容边界 | [协议夹具](protocol-fixtures.md) |
| TUN、链式代理和连接切换 | [隔离 TUN 测试](tun-namespace.md) |
| GNOME 代理所有权、桌面文件和自启动 | `internal/sys/*linux_test.go` |
| 服务授权、配置校验和会话归属 | `internal/service/*linux_test.go` |
| 托盘顺序、停止状态和退出清理 | `internal/app/tray_linux_test.go`、`proxy_linux_test.go` |
| 翻译完整性 | `internal/i18n/i18n_test.go` |

## 隔离网络测试

这些用例使用临时本地响应器或经验证的 user/network namespace。
它们不需要修改宿主系统代理或停止其他代理软件。缺少隔离条件应修复测试环境，不能改在宿主机执行 TUN 操作。

```bash
./scripts/test-dns-quic-linux.sh -json | tee build/test-results/dns-quic.jsonl
python3 scripts/verify-go-tests.py --suite dns-quic build/test-results/dns-quic.jsonl
NEXTBOX_TEST_TUN_NAMESPACE=1 go test -json -count=1 -tags webkit2_41 ./internal/core -run '^TestTUNNamespaceTraffic$' | tee build/test-results/tun.jsonl
python3 scripts/verify-go-tests.py --suite tun build/test-results/tun.jsonl
NEXTBOX_TEST_PROTOCOL_NAMESPACE=1 go test -json -count=1 -tags webkit2_41 ./internal/core -run '^TestProtocolNamespaceTraffic$' | tee build/test-results/protocol-namespace.jsonl
python3 scripts/verify-go-tests.py --suite protocol-namespace build/test-results/protocol-namespace.jsonl
NEXTBOX_TEST_PROCESS_NAMESPACE=1 go test -json -count=1 -tags webkit2_41 ./internal/core -run '^TestProcessIdentityNamespaceTraffic$' | tee build/test-results/process-namespace.jsonl
python3 scripts/verify-go-tests.py --suite process-namespace build/test-results/process-namespace.jsonl
```

## 退出功能回归

```bash
go test -tags webkit2_41 ./internal/app ./internal/sys \
  -run 'Test(ShutdownStopsOwnedCoreAndPreservesExternalProxy|TrayKeepsExitVisibleWithManyNodes|StopClearsActiveTUNState|Proxy|GSettings)' -count=1
node --test frontend/tests/exit.test.mjs
```

前端测试需要已安装前端依赖，另行提供 Playwright 模块和 Chromium；共享安装可通过
`NODE_PATH` 指定模块目录，`CHROME_BIN` 指定浏览器可执行文件（默认 `/usr/bin/google-chrome`）。
测试加载真实 Vue 组件和模拟后端，不连接桌面代理。可选设置 `NEXTBOX_UI_EVIDENCE`
至仓库外目录或 `build/test-results/` 保存截图。

复核重点：0 个与 500 个节点的托盘菜单相同，“退出”紧接“显示主界面”；
标题栏电源按钮位于最小化左侧，有无托盘及锁定界面下均可使用；确认框默认聚焦取消，
取消、Esc 和遮罩不退出，确认只提交一次，失败可重试，三种语言和主题保持可读。
退出应停止 NextBox 持有的核心和后台任务，清空运行态 TUN 标记，并恢复其仍持有的代理字段；
外部软件后来修改的代理值应保留。保存的连接偏好与运行状态不同。

## 包检查

```bash
./scripts/build-deb.sh
./scripts/verify-package.sh build/packages/nextbox_2.4.1~ubuntu22.04.6_amd64.deb
```

脚本检查 ELF、依赖、许可证、校验和、权限、桌面入口与隔离 GTK 图标查找。
打包和检查不会安装软件、执行维护脚本或启动系统服务。图标还需在目标桌面核对应用列表、
运行中的 Dock 图标和固定后的 Dock 图标。操作步骤见 [安装与维护](installation.md)。

## 尚未闭合的验收

- 首次 polkit 授权取消、真实跨用户和跨登录会话拒绝、锁屏和正常登出清理。
- 首次登录自启动、密钥环状态组合、服务启用/停用/更新及最小 capability 集合。
- 普通用户 GUI + 系统服务的完整 IPv4/IPv6、MTU、栈、strict_route、排除、DNS/FakeIP/固定 IP 矩阵。
- 旧 WireGuard TCP-only/UDP-only `network` 限制的等价兼容；当前显式拒绝不等于支持。详见协议夹具说明。
- 独立干净系统上的依赖解析、安装、覆盖升级、卸载，以及最终候选包的完整桌面和业务验收。
- 完整功能矩阵与协议差异的最终核对。外部订阅互通、任意 UDP 应用、WAN 性能和其他 VPN 组合不能由本地夹具推定。

清理仓库不改变这些验收状态。构建通过、源码测试通过与安装后真实场景通过应分别记录。
