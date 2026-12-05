# 隔离 TUN 测试

此测试验证 Linux 配置生成器与固定 sing-box 内核的网络行为。它不操作系统安装的 NextBox 服务，也不需要停止 v2rayN 或改动桌面代理。

在项目目录执行：

```sh
./scripts/verify-core-linux.sh
NEXTBOX_TEST_TUN_NAMESPACE=1 go test ./internal/core -run '^TestTUNNamespaceTraffic$' -count=1 -v
```

需要 `iproute2`、`nftables`、`util-linux`，以及允许普通用户创建 user/network namespace 的内核配置。启用测试后，缺少隔离能力、内核文件或命令会明确失败。不要通过在宿主机用 root 运行 TUN 来绕过失败。

测试父进程记录宿主机 IPv4/IPv6 路由、策略规则、接口和 `/etc/resolv.conf`，然后用 `unshare --user --map-root-user --net` 执行测试子进程。子进程在任何网络写入前检查 namespace 与父进程不同，且初始只有 `lo`，随后仅在该 namespace 内创建 dummy 上行和默认路由。测试中的 root 身份局限于新 user namespace；没有可通往宿主机或互联网的接口。

测试使用应用的 `config.Build` 生成 TUN、DNS、认证回环 API 等配置。HTTP 目标为文档保留地址；只添加 fixture 路由，将指定目标转换到 namespace 内临时 HTTP 服务。DNS 查询通过 TUN 送到文档地址，固定 IP 由应用的 hosts 覆盖产生，FakeIP 地址由内核生成；不访问公共 DNS 或用户订阅。

| 组合 | IPv4/IPv6 HTTP | 固定 DNS/FakeIP 查询与流量 | 排除/停止清理 |
| --- | --- | --- | --- |
| system，MTU 1500，strict_route=false | 检查响应体 | 检查查询和目标流量 | 检查排除及停止清理 |
| gvisor，MTU 1280，strict_route=true | 检查响应体 | 检查查询和目标流量 | 检查排除及停止清理 |
| mixed，MTU 9000，strict_route=true | 检查响应体 | 检查查询和目标流量 | 检查排除及停止清理 |

执行环境为 Ubuntu 22.04.5 amd64，固定 sing-box 1.14.4。每组检查实际接口 MTU、响应体、DNS A/AAAA 和 FakeIP 地址范围；IPv4/IPv6 排除目标必须选择 dummy 上行且不能抵达 TUN responder。停止前确认内核存活，停止后确认退出码为 0、接口消失、路由/规则/nftables 恢复原状，再请求同一目标必须失败。父进程最后核对宿主机快照不变。

这些结果不证明所有 MTU/strict_route 组合、WAN、程序识别、GUI/系统 D-Bus/polkit、正常登出、真实上行 DNS 或与其他 VPN 的共存已经验收。任务 5.4 仍需普通用户 GUI + 服务的完整证据。

2026-11-28 增加 WireGuard 子测试：在同一隔离环境启动本地 WireGuard endpoint，使用临时 X25519 密钥及旧式单 peer 节点配置。主连接和延迟测试配置均经实际 WireGuard 握手传回精确 HTTP 响应，停止对端后请求失败且目标计数不再增加。传输绑定 `lo`，避免测试 dummy 默认接口被自动选中。此子测试不在宿主机开放 WireGuard 通配 UDP 监听。多 peer 流量、UDP 应用及旧单网络限制仍未完成，详见 [protocol-fixtures.md](protocol-fixtures.md)。

测试还覆盖 2–8 跳链和 selector 新旧连接的隔离实流量；可带 `-race` 运行。父进程核对宿主机网络快照，结果按 [回归测试说明](validation.md) 随本次构建保存。
