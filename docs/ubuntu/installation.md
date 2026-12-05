# Ubuntu 安装与维护（候选版）

支持目标是 **Ubuntu 22.04 amd64、GNOME、X11**。在登录画面的齿轮菜单选择
「Ubuntu on Xorg」。Wayland 延后；其他发行版和桌面不在本轮验收范围。
安装和服务操作步骤如下；验收范围及剩余事项见 [回归测试说明](validation.md)。
数据位置、密码/密钥环、备份和跨平台迁移边界见 [数据与桌面操作](data-and-desktop.md)。
下列命令使用构建脚本默认的 `2.4.1~ubuntu22.04.6` 候选版本，操作时以实际取得的包为准。

## 安装

从可信构建结果取得 `nextbox_2.4.1~ubuntu22.04.6_amd64.deb` 及对应 `.sha256`，
在文件所在目录执行（包版本变化时替换文件名）：

```bash
sha256sum -c nextbox_2.4.1~ubuntu22.04.6_amd64.deb.sha256
sudo apt update
sudo apt install ./nextbox_2.4.1~ubuntu22.04.6_amd64.deb
```

使用 `apt install ./文件名.deb` 解析依赖，不要只运行 `dpkg -i` 后忽略依赖错误。
依赖来自 Ubuntu 官方 jammy、jammy-updates、jammy-security 仓库，不需要 PPA。
该候选包要求 WebKitGTK 4.1 至少 2.50.4、GTK3 至少 3.24.33；WebKit 2.50.4 是
本次实测候选基线，尚未测出历史最低可用补丁版本。包同时使用实际 ELF 符号依赖
生成 `Depends`，并声明 D-Bus、polkit、systemd、`libsecret-tools`（`secret-tool`）、
GLib 命令及 GNOME 设置 schema。Go、Node、Wails 和 `-dev` 包不是用户运行依赖。
若官方更新源无法满足依赖，先处理 apt 的诊断，不要改为第三方源或强制忽略依赖。

从应用菜单打开 NextBox，或在普通桌面用户终端运行：

```bash
nextbox
```

不要使用 `sudo nextbox` 或 root 图形会话。安装器只以 root 启动独立的
`nextbox-service.service`，GUI 始终使用登录用户身份。服务启动后待命，不会因
开机或安装就启动代理内核。普通代理路径无需 TUN 授权；需要 TUN 时，在设置中
启用服务模式，按系统 polkit 对话框完成一次管理员认证。服务把该 UID 的授权保存在
root 管理的 `/var/lib/nextbox/authorized/`；之后日常连接仍需有效的本地 X11 会话。
取消授权时应显示失败或未授权状态，不能把取消当成连接成功。不要手工修改授权文件。

密钥环需要可用且已解锁的 Secret Service（GNOME 通常由 gnome-keyring 提供）。
锁定或取消解锁时，自动连接应暂停；可使用应用支持的密码加密流程。
不要把密钥环未解锁理解为设置丢失，也不要覆盖旧密文。

## 安装路径和诊断

- GUI、服务和内核：`/usr/lib/nextbox/`，内核与 Cronet 库在其 `core/` 目录。
- 命令入口：`/usr/bin/nextbox`；桌面文件：`/usr/share/applications/org.nextbox.NextBox.desktop`。
- 应用图标：`/usr/share/icons/hicolor/<尺寸>x<尺寸>/apps/nextbox.png`；
  提供 16、24、32、48、64、128、256、512 像素，例如 `48x48/apps`。安装时由 hicolor 触发器更新主题缓存。
- systemd unit：`/lib/systemd/system/nextbox-service.service`。
- 系统 D-Bus / polkit 配置：`/usr/share/dbus-1/system.d/`、`/usr/share/polkit-1/actions/`。
- 版本、构建标签、源码标识、依赖、组件校验和和许可证索引：
  `/usr/share/doc/nextbox/build-info.json`；许可证正文在相邻 `licenses/`。

```bash
systemctl status nextbox-service.service
journalctl -u nextbox-service.service --since today
dpkg-query -W nextbox libwebkit2gtk-4.1-0 libgtk-3-0
```

服务使用 root 以配置 TUN/路由；已有三栈服务实流量与正常停止清理证据，
当前 unit 的最终最小 capability 集合及完整 GUI + 服务 TUN 矩阵仍待验收，
不把配置文件存在宣称为权限已收紧到最小。GUI 与服务版本不兼容时，
正常退出应用并安装匹配包；不要尝试用 root 启动 GUI 绕过检查。

## 正常升级与卸载

先在应用内断开连接并选择「退出」（关闭到托盘不等于退出）。通过应用本地备份功能
导出需要保留的数据，再按上面的 `apt install ./新版本.deb` 覆盖安装。安装脚本会停止
旧服务及其子进程，重新载入 unit / D-Bus 配置，并启动新服务待命。
包不写用户设置目录；正常升级不覆盖用户配置。版本检查只提示新版本，不自动替换程序。

```bash
sudo apt remove nextbox
```

卸载停止本包服务与服务拥有的内核，移除包管理的系统文件，保留用户主目录数据。
`sudo apt purge nextbox` 还会删除 `/var/lib/nextbox` 中的系统授权记录；仍不删除
用户主目录。卸载前需退出普通用户 GUI，因为它启动的普通代理不属于 systemd 服务。

用户数据采用 XDG 目录：配置位于 `${XDG_CONFIG_HOME:-$HOME/.config}/nextbox`，
状态/日志位于 `${XDG_STATE_HOME:-$HOME/.local/state}/nextbox`，缓存位于
`${XDG_CACHE_HOME:-$HOME/.cache}/nextbox`，规则集位于
`${XDG_DATA_HOME:-$HOME/.local/share}/nextbox/rule-set`；登录自启动项位于用户配置目录下的
`autostart/org.nextbox.NextBox.desktop`。以应用实际显示路径及开发说明为准。卸载不会自动删除
密钥环条目或用户自启动项；如需彻底清理，先在应用关闭自启动并自行备份后处理。

桌面代理仅影响遵循 GNOME 代理设置的应用；TUN 才覆盖相应路由流量。
无托盘扩展时基本操作应保留可见窗口，不要求额外插件才能使用。
Windows DPAPI 密文和 Windows 程序路径不能直接当作 Linux 可用数据；先在来源平台
通过支持的备份方式导出并核对。本轮不承诺所有容器、第三方 VPN 或跨平台迁移组合。

## 从已有构建产物打包和检查

在 Ubuntu 22.04 amd64 上按 `development.md`、`core.md` 先构建 GUI、服务和内核。
打包工具需要 `dpkg-dev binutils file python3 python3-gi gir1.2-gtk-3.0 hicolor-icon-theme`；
可安装 `desktop-file-utils` 进行桌面入口检查。
`build/bin/` 必须包含 `nextbox`、`nextbox-service`、`core/sing-box`、
`core/libcronet.so` 和 `core/manifest.json`；缺项、架构或校验和错误会失败。

```bash
VERSION=2.4.1~ubuntu22.04.6 ./scripts/build-deb.sh
./scripts/verify-package.sh build/packages/nextbox_2.4.1~ubuntu22.04.6_amd64.deb
dpkg-deb --info build/packages/nextbox_2.4.1~ubuntu22.04.6_amd64.deb
dpkg-deb --contents build/packages/nextbox_2.4.1~ubuntu22.04.6_amd64.deb
```

可设置 `VERSION`（Debian 包版本）、`BIN_DIR`（二进制输入目录）、`OUTPUT_DIR` 和
`SOURCE_DATE_EPOCH`。服务编译版本必须与 `wails.json` 中应用版本一致。
构建记录保留上游基线提交；当前源码若无 Git 仓库则 `source_revision` 为 null，并记录
源码输入摘要，不能把基线提交误称为当前修改的提交。这里的可重建指固定输入与明确步骤，
不宣称不同工具链或不同机器之间位级复现。包检查不会启动服务、执行安装脚本或取得 root。

协议覆盖及 WireGuard 旧 TCP-only/UDP-only `network` 限制见
[协议夹具](protocol-fixtures.md)，回归步骤见 [validation.md](validation.md)。

待完成验收仍包括：官方仓库依赖解析的干净安装、首次授权取消、锁屏/真实正常登出、
真实跨用户/跨登录会话拒绝、首次登录自启动、正常退出后的覆盖升级和正常卸载，
以及完整 GUI + 服务 TUN 矩阵与其余协议兼容范围。记录中必须区分包结构通过、
新源码测试通过和已安装版本的实际运行场景通过。
