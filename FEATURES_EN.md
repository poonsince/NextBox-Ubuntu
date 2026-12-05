# NextBox (Ubuntu): Features and FAQ

[Back to README](README_EN.md) · [简体中文](FEATURES.md) · [Third-Party Notices](THIRD_PARTY_NOTICES.md)

Target platform: **Ubuntu 22.04 amd64 / GNOME on X11** (*Ubuntu on Xorg*, application version `2.4.1`, default candidate `.deb` version `2.4.1~ubuntu22.04.6`). See [`docs/ubuntu/`](docs/ubuntu/installation.md) for installation, service setup, and validation details.

- [Features](#features)
  - [Nodes, Protocols & Subscriptions](#nodes-protocols--subscriptions)
  - [Routing Rules & Policy Groups](#routing-rules--policy-groups)
  - [Proxy Modes, TUN & System Integration](#proxy-modes-tun--system-integration)
  - [DNS, Connections & Logs](#dns-connections--logs)
  - [Encryption, Backups, Appearance & Updates](#encryption-backups-appearance--updates)
- [sing-box Core](#sing-box-core)
- [Data & System Paths](#data--system-paths)
- [FAQ](#faq)
- [Version History](#version-history)

---

## Features

### Nodes, Protocols & Subscriptions

- **Supported protocols** (`internal/link/`, `internal/config/`, `frontend/src/views/NodeEditor.vue`):
  - **Share-link import**: `ss://` (Shadowsocks, incl. ShadowTLS v3), `vmess://`, `vless://` (incl. Reality / `xtls-rprx-vision`), `trojan://`, `hysteria2://` / `hy2://`, `tuic://`, `anytls://`, `naive://` / `naive+https://` / `naive+quic://`, `socks://` / `socks5://` / `socks4://` / `socks4a://`, `http://` / `https://`.
  - **Clash YAML / sing-box JSON import**: also accepts `hysteria`, `ssh`, `shadowtls`, and `wireguard`.
  - **Share-link export**: supports the protocols above except `shadowtls`, chain proxies, `hysteria`, `ssh`, and `wireguard` (`internal/link/export.go`).
  - **Linux WireGuard runtime conversion**: `internal/config/wireguard_linux.go` keeps stored node JSON in `profiles.json` intact and converts legacy `wireguard` outbounds to sing-box `1.14.4` `endpoints` at runtime; legacy profiles restricting `network` strictly to `tcp`-only or `udp`-only are explicitly rejected.
- **Subscriptions** (`internal/sub/`, `internal/app/nodes.go`, `internal/store/store.go`):
  - Base64 link lists, Clash / Clash.Meta YAML, sing-box JSON; parses `subscription-userinfo` headers for traffic usage and expiry dates.
  - Supports global or per-group `User-Agent`, optional proxy-assisted updates (`subUpdateByProxy`), and background auto-updates (`subAutoUpdate`, default `12` hours, checked every 10 minutes).
  - Updates match existing nodes by type + name to preserve statistics, chain references, and manual ordering (`manualOrder` / `subOrder`), append new nodes at the end, remove dropped nodes, and deduplicate (`DedupeList`).
- **Clash subscription conversion** (`internal/clash/`, `internal/app/clash.go`):
  - Prompts on import/update to optionally convert `proxy-groups` → Policy groups, `rules` → Rule sets (unchecked by default; placed after your own rules), and `dns.nameserver-policy` / `hosts` → DNS overrides, refreshing those generated entries on later updates. Re-open anytime from *Clash subscription content…* in the group menu.
- **Subscription DNS** (`internal/clash/subdns.go`, `SubscriptionDns.vue`):
  - Detects non-public DNS servers named in Clash (`nameserver` / `proxy-server-nameserver`) or sing-box (`dns.servers`) subscriptions; offered ticked by default on import and individually toggleable/editable in *Settings → DNS → Subscription DNS*.
  - Overrides the global remote DNS (`remote`) and resolves that subscription's own node hostnames (`resolver`) only while one of its nodes is active; chain proxies keep global direct DNS.
- **Node management**:
  - Form editor (covering 10 protocols plus TLS/Reality/transport fields) or raw sing-box outbound JSON editor; drag to reorder; search; sort by latency, name, type, or subscription default; bulk delete; delete failed nodes; cross-group duplicate removal (never deletes the running node, remaps policy/chain references).
- **Flags & country search** (`internal/geo/`, `internal/app/country.go`, `frontend/src/country.ts`):
  - Determined by **Exit IP** (default, probed through the node during URL tests and cached 24h) or **Server IP** (local `sing-geoip` database `~/.local/share/nextbox/geoip.db`, cached 7d), with node-name guessing fallback (`geo.Guess`). Search matches localized names, English names, ISO codes, and pinyin initials.
- **Chain proxies** (`ChainEditor.vue`, `internal/config/builder.go`):
  - Chain `2` to `8` nodes across any groups (entry → relay → exit); warns when a UDP hop follows an HTTP/SOCKS4 hop; supports testing the full chain before saving.
- **Switching without dropping** (`internal/app/proxy.go`):
  - Loads up to `200` valid nodes (`maxSwitchable = 200`) from the active node's group into the `proxy` selector so switching inside the group uses Clash API without restarting the core or dropping existing connections (falls back to loading only the selected node if another node in the group fails core validation). Switching groups, editing the active node, or changing core settings restarts the core.
- **Latency tests** (`internal/core/latency.go`, `internal/geo/probe.go`):
  - TCP handshake test (default) or URL test (`MeasureRTT` times the second GET over a keep-alive connection to exclude initial TLS/Reality handshake overhead); UDP protocols (`hysteria`, `hysteria2`, `tuic`, `wireguard`, `naive` with `quic`, and `vmess`/`vless`/`trojan` over `quic`) and chain proxies always use URL tests (`core.URLOnly`).
  - Asks once before the first multi-node group test how to sort afterwards (`default` / `latency` / `none`), configurable later in *Settings → Subscriptions & tests*.

### Routing Rules & Policy Groups

- **Route modes**: `global` (default on fresh install), `rule`, `direct`.
- **Three synchronized looks** (`RouteSection.vue`, `ServiceCatalog.vue`):
  - **Services** (`apps`): **51** built-in services across 6 categories (AI, Video & music, Social, Tools, Games, China) using Simple Icons glyphs; one click assigns a target at the top of the rules list (separating Steam store/community from Steam downloads).
  - **Cards** (`cards`): toggles for built-in scenes (Bypass mainland China, AI services, Streaming, Game downloads direct) plus your custom rules list.
  - **Route** (`path`, default view): draggable evaluation pipeline (LAN/private & TUN exclusions → ad blocking / scenes / custom rules / rule sets → remaining traffic), with optional hiding of disabled steps (`routeHideOff`).
- **Rule Tester** (`TestRoute` in `internal/app/policy.go`):
  - Enter a URL, domain, or IP to highlight the matching step and target (when name resolution is set to default *Remote DNS*, IP-matching steps are skipped during offline testing because the tester does not dial through the proxy).
- **Rules & Rule sets** (`internal/store/rules.go`, `internal/config/rules.go`):
  - Match kinds: `geosite`, `suffix`, `domain`, `keyword`, `regex`, `geoip`, `cidr`, `process` (Linux case-sensitive executable basename, e.g., `curl`, or `process:curl` in text mode). (`package` rules from Android backups are preserved untouched and inactive on Linux.)
  - **Rule sets** (`set`): combine multiple match types and remote rule-set URLs (`url`) into one named target. Remote URLs accept sing-box binary `.srs`, `.json` source rule-sets (compiled locally via `sing-box rule-set compile`), and Clash rule providers (YAML `payload` or plain-text `domain`/`ipcidr`/`classical` lists; binary Clash `.mrs` is unsupported).
  - **Program picker** (`ProcessPicker.vue`, `internal/sys/sys_linux.go`): lists readable running executables from `/proc/<pid>/exe` or lets you browse an executable file.
- **Right-click on Connections** (`Connections.vue`, `connRules.ts`):
  - Add root domain + subdomains (`suffix`), exact domain (`domain`), IP (`cidr`), or program (`process`) to an existing/new rule set or create a standalone rule (inserted ahead of *Bypass mainland China*) with an instant **Undo** toast, or jump directly to the Route Tester.
- **Bypass mainland China & DNS resolution** (`ResolveDns.vue`, `internal/config/builder.go`):
  - Embedded `geosite-cn.srs`, `geoip-cn.srs`, and `geosite-geolocation-!cn.srs` work offline (`ruleSetMirror = "local"`).
  - Known foreign sites (`geosite-geolocation-!cn`) and China list sites (`geosite-cn`) are not resolved beforehand; other domains encountered before IP-matching steps default to *Remote DNS* (unpoisoned via proxy) or optional *Direct DNS* (warns first).
- **Policy groups** (`PolicySection.vue`, `PolicyEditor.vue`):
  - Group nodes by country (`country`), name keywords (`keyword`), or manual selection (`manual`), using *Fastest* (`urltest`, `10m` interval, `50ms` tolerance) or *Manual* (`select`).
- **Ad blocking**: uses `geosite-category-ads-all` across all route modes.

### Proxy Modes, TUN & System Integration

- **Mixed proxy port**: defaults to `127.0.0.1:2030` (shared HTTP + SOCKS5), with configurable listen address, *Allow LAN connections* (`::`), and *Traffic sniffing*.
- **GNOME System proxy** (`internal/sys/proxy_linux.go`, `internal/sys/session_linux.go`):
  - Sets `org.gnome.system.proxy` (`mode='manual'` and `http`/`https`/`ftp`/`socks` hosts/ports) via `gsettings`, recording prior values.
  - Restores only keys still matching NextBox's written lease on disconnect, core crash, normal quit, or `org.gnome.SessionManager` logout/shutdown.
- **TUN mode & Privileged Service** (`cmd/nextbox-service`, `internal/service/*_linux.go`, `internal/app/servicemode_linux.go`, `TunServiceRow.vue`):
  - The GUI **never runs as root** (`sys.IsElevated()` refuses startup).
  - `nextbox-service.service` runs as a `systemd` D-Bus service (`org.nextbox.Service1`). Users authorize once per UID via **polkit** (`org.nextbox.service.authorize`, stored under `/var/lib/nextbox/authorized/<UID>`).
  - Before starting TUN, the client verifies `LinuxProtocol = 2`, version parity, and the SHA-256 of `/usr/lib/nextbox/core/sing-box` via `Hello`; on each `StartCore`, the service verifies version parity, an active local X11 `systemd-logind` session, `/var/lib/nextbox/authorized/<UID>`, and root ownership/non-writability of `core/` and `authorized/`, sanitizes configs (`SanitizeLinux`), receives rule-sets over D-Bus in memory, passes configs over `stdin`, and redacts secrets in logs (`secretRedactor`).
  - Linux TUN uses `nextbox0` with `auto_redirect: true`, `dns_mode: "hijack"`, `iproute2_table_index`/`iproute2_rule_index` `20220`, fwmarks `0x4efc`/`0x4efd`/`0x4efe`; supports `mixed` (default) / `system` / `gvisor` stacks, `strict_route` (default on), MTU (default `9000`), **TUN exclusions** (with line validation & `ListAdapters` network discovery), and **FakeIP** (`198.18.0.0/15`, `fc00::/18`, `fakeIpExclude`).
- **Desktop autostart** (`internal/sys/desktop_linux.go`, `internal/app/startup.go`, `autostart_log.go`):
  - Manages `~/.config/autostart/org.nextbox.NextBox.desktop` (with `--minimized`), validates integrity (`missing`, `disabled`, `moved`) with one-click repair, and stores the last `5` startup records in `~/.local/state/nextbox/autostart.json`.
- **Tray & Window Controls** (`internal/app/tray.go`, `third_party/systray/systray_unix.go`, `TitleBar.vue`):
  - Uses D-Bus `StatusNotifierItem` (`org.kde.StatusNotifierWatcher`) with status-colored paw PNG icons (grey idle, green system proxy, red TUN) and a compact menu (version header, *Show window*, *Exit*, *Start/Stop proxy*, *TUN mode*, *Route mode*); node switching happens in the main window.
  - Polls `IsStatusNotifierHostRegistered`; when no tray host exists, keeps the main window visible (even with `--minimized` or *Close to tray* enabled). A dedicated **power/quit button** sits left of minimize in the title bar (with confirmation defaulting focus to Cancel).

### DNS, Connections & Logs

- **DNS** (`internal/config/builder.go`, `internal/config/dnsoverride.go`):
  - Remote DNS (default `https://1.1.1.1/dns-query`, via `proxy`) and Direct DNS (default `223.5.5.5`) accept bare IPs, `udp://`, `tcp://`, `tls://`, `quic://`, `https://`, `h3://`, `local`, and `dhcp`. IPv6 toggle switches between `ipv4_only` and `prefer_ipv4`.
  - **DNS overrides**: bind domain suffixes to a custom DNS server (optionally via proxy) or bind exact domain names to fixed IPs (`hosts` server, evaluated first).
- **Exit info** (`internal/app/exit.go`, `internal/geo/asn.go`, `ExitPill.vue`):
  - Home page displays exit country flag, node name, ASN/organization (`api.ip.sb` / `ipinfo.io`, cached 24h), masked exit IP (with reveal toggle & copy button), and latency light; rechecks every 5 minutes, retries in 30s on failure, or refreshes on click.
- **Connections & logs** (`Connections.vue`, `Logs.vue`, `internal/app/monitor.go`, `internal/logfile/`):
  - Live connections table with matched rule/step, exit chain, speed/totals, search, sort, pause, and close single/all connections (`internal/core/api.go` clears bare-UID `ProcessPath` fallbacks on Linux).
  - Logs page supports `debug`/`info`/`warn`/`error` level config, UI level filtering, search, display line cap (`200`/`500`/`1000`/`2000`), auto-scroll, copy/clear, and optional rotating log files (`~/.local/state/nextbox/logs/NextBox_*.log`).

### Encryption, Backups, Appearance & Updates

- **At-rest encryption & lock screen** (`internal/store/crypt.go`, `internal/keyring/keyring_linux.go`, `internal/vault/`, `LockScreen.vue`):
  - `profiles.json` supports plaintext, **Desktop Keyring** (`LINUX-SECRET-SERVICE-AES256GCM` via `org.freedesktop.secrets` and `secret-tool`), or **Startup Password** (`PBKDF2-HMAC-SHA256` 210,000 iterations + `AES-256-GCM`, min 6 characters); `settings.json` stays unencrypted.
  - If the desktop keyring is locked or unavailable on startup, auto-connect pauses without overwriting ciphertext and lets you unlock and retry interactively.
- **Backups** (`internal/app/backup.go`, `BackupSection.vue`):
  - Selective export/import (`nodes`, `rules`, `appearance`, `settings`), optional AES-256-GCM password encryption (compatible with NextBox for Android), merge or replace nodes, and cross-platform filtering of platform-only settings (preserving `android.json` and Android `package` rules).
- **Updates** (`internal/app/background.go`, `internal/update/update.go`, `AboutSection.vue`):
  - Checks latest GitHub Releases for `Efah-Dev/NextBox` and `SagerNet/sing-box` (via proxy when connected); optional 24h auto-check (off by default); notice only, never auto-downloads.
- **Appearance, search & languages**:
  - `auto` / `light` / `dark` themes, `lightLevel` / `darkLevel` sliders, custom accent colors + recent colors, Noto Sans SC + Twemoji Country Flags font; `Ctrl+F` settings search; `简体中文`, `繁體中文`, `English`.

---

## sing-box Core

Built **unmodified** from pinned upstream source via [scripts/build-core-linux.sh](scripts/build-core-linux.sh):

| Item | Specification |
|---|---|
| Binary path | `/usr/lib/nextbox/core/sing-box` (`build/bin/core/sing-box` locally) |
| Version & commit | **sing-box 1.14.4** (`v1.14.4`, commit `c005f35300ce76427dc285481ec5695f5b179cd2`) |
| Toolchain | Go `1.26.10` (`GOTOOLCHAIN=go1.26.10`), `linux/amd64`, `CGO_ENABLED=0` |
| Build tags | `with_gvisor, with_quic, with_dhcp, with_wireguard, with_utls, with_clash_api, with_naive_outbound, with_purego, badlinkname, tfogo_checklinkname0` |
| Bundled companions | `libcronet.so` (pinned `github.com/sagernet/cronet-go/lib/linux_amd64` `v0.0.0-20260912104006-c10c03c318db` for NaiveProxy) and `manifest.json` (SHA-256 sums) |

Compared to the full upstream binary, Tailscale, cloudflared, OpenVPN / OpenConnect, USB/IP, ACME, and CCM / OCM services are omitted while all protocols NextBox supports are included.  
Because `nextbox-service` validates the exact SHA-256 of `/usr/lib/nextbox/core/sing-box` and matching app/protocol versions, `.deb` installations should upgrade via matching `.deb` packages rather than manually replacing binaries under `/usr/lib/nextbox/`.

---

## Data & System Paths

User data follows XDG Base Directories (`0700` private directories, `0600` sensitive files):

| Default Path | XDG Variable | Contents |
|---|---|---|
| `~/.config/nextbox/profiles.json` | `XDG_CONFIG_HOME` | Groups, subscriptions, nodes, chains, policy groups (optionally encrypted) |
| `~/.config/nextbox/settings.json` | `XDG_CONFIG_HOME` | Settings, appearance, routing rules, DNS |
| `~/.config/nextbox/android.json` | `XDG_CONFIG_HOME` | Preserved Android preferences from imported cross-platform backups |
| `~/.local/share/nextbox/rule-set/` | `XDG_DATA_HOME` | Embedded or downloaded/compiled `.srs` rule-sets |
| `~/.local/share/nextbox/geoip.db` | `XDG_DATA_HOME` | `sing-geoip` database (downloaded on demand when *Node location* is *Server IP*) |
| `~/.local/state/nextbox/logs/` | `XDG_STATE_HOME` | `NextBox_*.log` files (when *Log to file* is enabled) |
| `~/.local/state/nextbox/autostart.json` | `XDG_STATE_HOME` | Last 5 autostart records |
| `~/.cache/nextbox/` | `XDG_CACHE_HOME` | Temporary latency test cache, cleaned at startup |
| `/run/user/<UID>/nextbox/` | `XDG_RUNTIME_DIR` | Runtime directory for unprivileged core runs (configs piped via `stdin`) |
| `~/.config/autostart/org.nextbox.NextBox.desktop` | `XDG_CONFIG_HOME` | Per-user XDG desktop autostart entry |
| `/usr/lib/nextbox/` | — | GUI, `nextbox-service`, and `core/` (package-managed, root-owned) |
| `/var/lib/nextbox/authorized/<UID>` | — | Polkit TUN authorization records (removed on `apt purge`) |

---

## FAQ

**Why is `sudo nextbox` rejected, and does it support Wayland?**  
The GUI must always run as your ordinary desktop user (`internal/app/run.go` and `/usr/bin/nextbox` refuse `root`). Currently only **Ubuntu 22.04 amd64 / GNOME on X11** is supported—select **Ubuntu on Xorg** at login.

**TUN mode will not turn on?**  
Verify `nextbox` was installed via `.deb` and `nextbox-service.service` is running (`systemctl status nextbox-service.service`), then click *Authorize current account* under *Settings → TUN mode → Service mode* to complete the one-time polkit authentication. If an upgrade causes a version mismatch, quit all running GUI instances and install the matching `.deb` package.

**Desktop keyring encryption shows a lock screen at startup?**  
Your Secret Service (typically `gnome-keyring`) is locked or unavailable. NextBox leaves the encrypted data untouched and pauses auto-connect; unlock your desktop keyring and click *Unlock desktop keyring and retry*. If keys are lost or moving to another machine, restore from a password-encrypted backup.

**Can I use and quit NextBox without a tray extension?**  
Yes. When no `StatusNotifierWatcher` tray host is registered, NextBox keeps the main window visible (ignoring `--minimized` hiding and *Close to tray*). You can always quit cleanly via the **power button** left of minimize in the title bar.

**A domestic site still goes through the proxy with China bypass enabled?**  
Domains in `geosite-cn` go direct automatically; other domains before IP-matching rules are resolved according to *Resolve mode*. Default *Remote DNS* prevents DNS poisoning, though a Chinese site on an overseas CDN may resolve to a non-CN IP. Add a "domain → direct" rule, or switch to *Direct DNS* in *Settings → Routing rules* (warns first).

**DNS overrides vs Subscription DNS?**  
*DNS overrides* apply by domain across all nodes (e.g., streaming DNS or fixed LAN hosts); *Subscription DNS* applies per subscription only while one of its nodes is connected.

**Do Clash subscription rules overwrite mine?**  
No. Rules are unchecked by default; when enabled they become rule sets placed after your own rules, and subscription updates replace only those generated rule sets.

**Which rule-set URLs work?**  
sing-box `.srs` / `.json` rule-sets and Clash rule providers (YAML `payload` or plain-text lists). Binary Clash `.mrs` files are not supported.

**Does switching nodes drop connections?**  
Up to `200` nodes in the same group are loaded together and switched via Clash API without restarting the core, so open connections stay alive. Switching groups, editing the active node, or changing core settings restarts the core.

**How should Linux program rules be written, and why is program name sometimes `—`?**  
Program rules match **case-sensitive executable basenames** (e.g., `curl`, or `process:curl` in text mode, without `.exe`). For containers, sandboxes, or isolated PID namespaces where `/proc` lookup falls back to a bare UID, NextBox clears the field so raw UIDs are not displayed or matched, and routing continues to subsequent rules.

**Tailscale / ZeroTier devices unreachable in TUN mode?**  
Add their ranges under *Settings → TUN mode → TUN exclusions* (e.g., `100.64.0.0/10` for Tailscale) or use *Add from an adapter*.

**Nodes skipped on import or WireGuard rejected?**  
Xray-only features such as XHTTP or VLESS encryption are not supported by sing-box and are skipped with reasons logged. Legacy WireGuard profiles restricting `network` strictly to `tcp`-only or `udp`-only are explicitly rejected by `internal/config/wireguard_linux.go` because sing-box `1.14.4` `wireguard` endpoints lack that option.

**Port 2030 is already in use?**  
Change the mixed proxy port in *Settings → Proxy port*.

---

## Version History

- **2.4.1 (incl. Ubuntu 22.04 candidate port `2.4.1~ubuntu22.04.6`)**: one-click latency test and first-test sort choice, appearance backup fix; Ubuntu port adds unprivileged GUI + `systemd`/D-Bus/polkit service mode, GNOME `gsettings` proxy lease & session-end cleanup, XDG paths, desktop keyring encryption, Linux TUN/WireGuard runtime conversion, and isolated namespace test gates.
- **2.4.0**: Clash subscription conversion, subscription DNS, DNS overrides, right-click connection rules (with undo), post-test latency sorting, order-preserving subscription updates.
- **2.3.0**: rule sets, service mode, matched rules on Connections, program picker, settings search.
- **2.2.0**: 51-service catalog, multi-select site categories, duplicate node removal, exit IP ASN.
- **2.1.0**: NaiveProxy, Route path view, TUN exclusions.
- **2.0.0**: policy groups, revamped routing rules & scenes, encrypted backups & local encryption, FakeIP, autostart verification.
- **1.2.0**: chain proxies, drag-to-reorder, flags & country search.
- **1.1.0**: seamless node switching, auto-updating subscriptions, update check.
