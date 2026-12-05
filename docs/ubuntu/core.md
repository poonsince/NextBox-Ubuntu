# Linux 内核构建与验证

`scripts/build-core-linux.sh` 固定 sing-box v1.14.4 / c005f35300ce76427dc285481ec5695f5b179cd2，按该提交官方工作流使用 Go 1.26.10。脚本从 Go 校验模块缓存读取固定源码，不取浮动 stable 分支。

输出在 build/bin/core：sing-box、对应版本的 libcronet.so、manifest.json（源码、标签、Go、Cronet 和 SHA256）。GUI 与内核相邻，安装布局为 /usr/lib/nextbox/core。国内规则集继续由 internal/ruleset 内嵌提供。

执行 `scripts/verify-core-linux.sh` 验证必需文件、校验和、ELF amd64 及动态库；缺少任一文件即失败。之后运行 `go test -tags webkit2_41 ./...`。不要把资源缺失导致的 Skip 当成发行通过。

协议实流量夹具、Naive H3 与 WireGuard 的隔离要求及兼容边界见
[protocol-fixtures.md](protocol-fixtures.md)；自动门禁和待验收项见
[validation.md](validation.md)。核心二进制、Cronet 库和 manifest 均由脚本生成，不提交到源码仓库。
