<p align="center">
  <img src="docs/logo.png" width="120" alt="NextBox logo">
</p>

<h1 align="center">NextBox (Ubuntu)</h1>

<p align="center">
  A sing-box GUI proxy client for Ubuntu 22.04 amd64 (GNOME X11)
</p>

<p align="center">
  <img src="https://img.shields.io/badge/Platform-Ubuntu%2022.04%20amd64%20%C2%B7%20GNOME%20X11-E95420" alt="Platform">
  <img src="https://img.shields.io/badge/NextBox-2.4.1-f472b6" alt="NextBox Version">
  <img src="https://img.shields.io/badge/sing--box-1.14.4-5B6678" alt="sing-box">
  <a href="LICENSE"><img src="https://img.shields.io/badge/License-GPL--3.0--or--later-blue" alt="License"></a>
</p>

<p align="center">
  <a href="README.md">简体中文</a> · <b>English</b> · <a href="docs/ubuntu/installation.md">Installation (ZH)</a> · <a href="docs/ubuntu/development.md">Build Guide (ZH)</a> · <a href="docs/ubuntu/validation.md">Test Gates (ZH)</a>
</p>

> **Fork Notice & Acknowledgements**  
> This repository is forked from [**Efah-Dev/NextBox**](https://github.com/Efah-Dev/NextBox) (based on v2.4.1). Sincere thanks and respect to the original author **[Efah-Dev](https://github.com/Efah-Dev)** for creating NextBox with such clean architecture and thoughtful design.  
> This fork is maintained for **personal use and custom modifications**, focused specifically on the **Ubuntu 22.04 amd64 / GNOME X11** desktop port, systemd/polkit service integration, and ongoing maintenance.

> NextBox is an independent open-source project and is **not affiliated with or endorsed by** SagerNet / sing-box or MatsuriDayo / nekoray.

---

## Contents

- [Purpose & Features](#purpose--features)
- [Requirements](#requirements)
- [Installation](#installation)
- [Configuration](#configuration)
- [Usage](#usage)
- [Maintainer Guide](#maintainer-guide)
- [Acknowledgements & License](#acknowledgements--license)

---

## Purpose & Features

**NextBox** is a desktop GUI client for the [sing-box](https://github.com/SagerNet/sing-box) (`v1.14.4`) proxy core, built with **Wails v2 + Vue 3**. Continuing the feature set of [NekoBox for PC (nekoray)](https://github.com/MatsuriDayo/nekoray), it targets everyday proxying, transparent rule routing, subscription management, and connection diagnostics:

- **Protocols & Subscriptions**: Supports Shadowsocks (incl. ShadowTLS v3), VMess, VLESS (incl. Reality / `xtls-rprx-vision`), Trojan, Hysteria / Hysteria2, TUIC, AnyTLS, NaiveProxy (HTTP/2 & HTTP/3), SOCKS, HTTP, SSH, and WireGuard (converted at runtime to `endpoints`); parses Base64 link lists, Clash / Clash.Meta YAML, and sing-box JSON subscriptions, with optional Clash group/rule/DNS conversion and isolated subscription-specific DNS.
- **Readable Routing & Chain Proxies**: Bundles `geosite-cn`, `geoip-cn`, and `geosite-geolocation-!cn` for out-of-the-box mainland China bypass; offers three synchronized rule views (*Service Catalog*, *Cards*, and draggable *Route Path* with an interactive tester); supports 2–8 hop chain proxies, policy groups (`select` / `urltest`), hot node switching within a group (up to 200 nodes), and right-click rule creation from live connections (with undo).
- **Privilege-Separated Desktop Design**: The GUI always runs as an ordinary desktop user; local proxy ports and GNOME system proxy require no privileges. TUN mode runs the core via a separate `systemd` / D-Bus service (`nextbox-service`), authorized once per user via **polkit** within an active local X11 session.

---

## Requirements

### Runtime (Installing the `.deb` Package)

- **OS & Desktop**: **Ubuntu 22.04 amd64** running **GNOME on X11** (select **Ubuntu on Xorg** at the login screen). Wayland, other desktop environments, and other distributions are outside the current scope; launching the GUI as `root` is rejected.
- **Runtime Dependencies** (automatically resolved via `apt install ./file.deb` from official Ubuntu `jammy`, `jammy-updates`, and `jammy-security` repositories; **Go, Node.js, and `-dev` packages are not required**):
  - `libwebkit2gtk-4.1-0 (>= 2.50.4)`, `libgtk-3-0 (>= 3.24.33)`
  - `libsecret-tools`, `dbus`, `policykit-1`, `systemd`, `init-system-helpers (>= 1.52)`
  - `libglib2.0-bin`, `gsettings-desktop-schemas`, `hicolor-icon-theme`, `ca-certificates`
  - Recommended: `gnome-keyring` (for desktop keyring encryption)

### Build Environment (Source Builds / Development)

- **Toolchain**: Go `1.25+` (verified/CI with Go `1.26.8`; core script pins `GOTOOLCHAIN=go1.26.10`), Node.js `24` LTS, Wails CLI `v2.17.0`
- **Build & Packaging Dependencies**:
  ```bash
  sudo apt-get update
  sudo apt-get install -y build-essential pkg-config libgtk-3-dev libwebkit2gtk-4.1-dev \
    dpkg-dev binutils file python3 python3-gi gir1.2-gtk-3.0 hicolor-icon-theme \
    desktop-file-utils libsecret-tools policykit-1 iproute2 nftables util-linux
  ```

---

## Installation

### Option 1: Install the `.deb` Package

Obtain `nextbox_<version>_amd64.deb` and its `.sha256` checksum file, then run in that directory:

```bash
sha256sum -c nextbox_2.4.1~ubuntu22.04.6_amd64.deb.sha256
sudo apt update
sudo apt install ./nextbox_2.4.1~ubuntu22.04.6_amd64.deb
```

> Always install with `sudo apt install ./file.deb` so system dependencies are resolved cleanly rather than using bare `dpkg -i`.

#### Upgrades & Removal

- **Upgrade**: Disconnect and fully **Quit** NextBox first (closing to tray is not quitting), then install the new `.deb` with `sudo apt install ./new-package.deb`. Maintainer scripts stop the old service, reload D-Bus/systemd configs, and preserve user data.
- **Removal**:
  ```bash
  sudo apt remove nextbox   # Stops service and removes packaged files; keeps user home data
  sudo apt purge nextbox    # Also removes /var/lib/nextbox auth records; keeps user home data
  ```

### Option 2: Build from Source & Package

```bash
# 1. Install Wails CLI and download Go modules
go install github.com/wailsapp/wails/v2/cmd/wails@v2.17.0
go mod download

# 2. Build and verify the pinned sing-box core and libcronet.so
./scripts/build-core-linux.sh
./scripts/verify-core-linux.sh

# 3. Typecheck frontend and build the GUI (outputs build/bin/nextbox)
./scripts/build-linux.sh

# 4. Build the privileged TUN service (version must match wails.json)
go build -trimpath -tags webkit2_41 -o build/bin/nextbox-service -ldflags '-X main.Version=2.4.1' ./cmd/nextbox-service

# 5. Assemble and verify the .deb package (outputs to build/packages/)
./scripts/build-deb.sh
```

> Default package version is `2.4.1~ubuntu22.04.6` (override with `VERSION=... ./scripts/build-deb.sh`). For local development runs, execute `./build/bin/nextbox` directly (system TUN mode requires deploying `nextbox-service` via the `.deb`).

---

## Configuration

### 1. File & Directory Layout

User data follows XDG Base Directories (`0700` private directories, `0600` sensitive files):

| Purpose | Default Path | Notes |
|---|---|---|
| Config & profiles | `~/.config/nextbox/` | `profiles.json` (optionally encrypted), `settings.json`, `android.json` (`XDG_CONFIG_HOME`) |
| Logs & autostart log | `~/.local/state/nextbox/` | `logs/` (when file logging is enabled), `autostart.json` (`XDG_STATE_HOME`) |
| Rule-sets & GeoIP | `~/.local/share/nextbox/` | `rule-set/*.srs`, `geoip.db` (`XDG_DATA_HOME`) |
| Latency test cache | `~/.cache/nextbox/` | Temporary test dirs, cleared on startup (`XDG_CACHE_HOME`) |
| Desktop autostart | `~/.config/autostart/org.nextbox.NextBox.desktop` | Per-user XDG autostart entry |
| Session runtime | `/run/user/<UID>/nextbox/` | Session runtime directory (`XDG_RUNTIME_DIR`) |
| Installed binaries | `/usr/lib/nextbox/`, `/usr/bin/nextbox` | GUI binary, `nextbox-service`, `core/{sing-box,libcronet.so,manifest.json}` |
| Service & auth state | `/lib/systemd/system/nextbox-service.service` | D-Bus/polkit configs and `/var/lib/nextbox/authorized/<UID>` |
| Build info & licenses | `/usr/share/doc/nextbox/` | `build-info.json` (versions, input hash, SHA-256), `licenses/`, Ubuntu docs |

### 2. Core Settings

- **Proxy Ports**: Listens on `127.0.0.1:2030` by default (shared HTTP/SOCKS5 mixed inbound), with optional *Allow LAN* (`::`) and *Sniff* (TLS/HTTP domain sniffing).
- **GNOME System Proxy**: Configures `org.gnome.system.proxy` (`http`/`https`/`ftp`/`socks`) via `gsettings`, restoring only keys still owned by NextBox on disconnect, exit, crash, or GNOME session end (`org.gnome.SessionManager`).
- **TUN Mode**: Creates `nextbox0` with `auto_redirect` and `dns_mode: hijack` (`iproute2` table/rule `20220`, fwmarks `0x4efc`/`0x4efd`/`0x4efe`); defaults to `mixed` stack (`system`/`gvisor` available), MTU `9000`, `strict_route: true`; supports *TUN exclusions* (with adapter discovery) and FakeIP (`198.18.0.0/15`, `fc00::/18`, and domain exclusions).
- **DNS**: Defaults to remote `https://1.1.1.1/dns-query` (via proxy) and direct `223.5.5.5`; supports `udp://`, `tcp://`, `tls://`, `quic://`, `https://`, `h3://`, `local`, and `dhcp`, plus per-domain **DNS overrides** and **Subscription DNS**.
- **At-Rest Encryption & Backups**: `profiles.json` supports plaintext, **Desktop Keyring** (`org.freedesktop.secrets` / `secret-tool`, `LINUX-SECRET-SERVICE-AES256GCM`), or **Startup Password** (`PBKDF2-HMAC-SHA256` 210,000 iterations + `AES-256-GCM`). Password-encrypted configuration backups (`AES-256-GCM`) can be exported and imported.
- **Display Environment Variable**: To avoid blank WebKitGTK rendering on certain X11 drivers, Linux defaults `WEBKIT_DISABLE_DMABUF_RENDERER=1` unless already defined in the environment. Set `WEBKIT_DISABLE_DMABUF_RENDERER=0` explicitly if you want to test hardware DMA-BUF rendering.

---

## Usage

1. **Launch**: Log into an **Ubuntu on Xorg** session and start **NextBox** from the app menu or by running `nextbox` as an ordinary user (`/usr/bin/nextbox` rejects `root` and non-X11 sessions).
2. **Import Nodes**: Open *Nodes* → *Add subscription* (Base64 / Clash YAML / sing-box JSON) or copy share links and click *Import*. Clash subscriptions can optionally convert groups, rules, and DNS.
3. **Test & Select**: Test latency in *Nodes* (TCP by default, or URL test; UDP protocols and chain proxies always use URL test), choose post-test sorting, and click any node to select it (switching within the active group of up to 200 nodes keeps existing connections alive).
4. **Choose Proxy Mode & Connect**:
   - **Local Port Only**: Disable both System Proxy and TUN, and point applications at `127.0.0.1:2030` (e.g., `--proxy socks5h://127.0.0.1:2030`).
   - **System Proxy**: Enable *Set system proxy on connect*, choose a route mode (*Global* / *Rule* / *Direct*) on *Home*, and click *Connect*.
   - **TUN Mode**: Under *Settings → TUN mode*, authorize your user account once via the polkit admin prompt, then toggle TUN on *Home* whenever needed.
5. **Inspect Connections & Quit Safely**:
   - *Connections* displays live targets, matched rules, exit chains, and process names; right-clicking lets you add rules or rule-set entries with instant undo.
   - When a `StatusNotifierItem` tray host is available, closing the window can hide to the tray. Without a tray extension, the window stays visible. Use the **power button** left of minimize in the title bar (or *Quit* in the tray menu) to cleanly stop the core and restore network state.

---

## Maintainer Guide

### 1. Core & Service Guarantees

- **Pinned Core**: `scripts/build-core-linux.sh` builds unmodified `github.com/sagernet/sing-box@v1.14.4` (`c005f35300ce76427dc285481ec5695f5b179cd2`) alongside `cronet-go/lib/linux_amd64` (`libcronet.so`) with tags:
  `with_gvisor,with_quic,with_dhcp,with_wireguard,with_utls,with_clash_api,with_naive_outbound,with_purego,badlinkname,tfogo_checklinkname0`
- **Service Security**: On every `StartCore` call, `nextbox-service` (`internal/service/server_linux.go`) verifies:
  1. Client/service version parity (`--version` JSON and `LinuxProtocol = 2`) and exact SHA-256 of `/usr/lib/nextbox/core/sing-box`.
  2. Root ownership and non-user-writable permissions on `/usr/lib/nextbox/core/*` and `/var/lib/nextbox`.
  3. Caller UID authorization and an active local X11 `systemd-logind` session.
  4. `SanitizeLinux` config allowlisting, in-memory rule-set transfer, `stdin` config delivery (never written to disk), log credential redaction (`secretRedactor`), and automatic core cleanup on session end or bus disconnect.

### 2. Code Boundaries & Caveats

- **WireGuard Runtime Conversion**: `internal/config/wireguard_linux.go` converts legacy `wireguard` outbounds to sing-box 1.14.4 `endpoints` without modifying stored JSON; legacy profiles specifying a single `tcp`-only or `udp`-only `network` constraint are explicitly rejected.
- **Linux Process Matching**: Process rules match case-sensitive executable names (e.g., `curl`, or `process:curl` in bulk text). When `/proc` lookup falls back to a bare UID without an absolute path, `internal/core/api.go` clears it rather than displaying/matching raw UIDs.
- **Open Acceptance Checklist**: Passing automated builds and isolated namespace suites does not complete full live-desktop acceptance. Remaining manual checks (clean `apt` lifecycle, polkit cancel/cross-session rejection, logout/lock lifecycle, full GUI+service TUN matrix) are tracked in [validation.md](docs/ubuntu/validation.md).

### 3. Verification & Test Commands

```bash
# Build gates and race detector (run ./scripts/verify-core-linux.sh first)
set -o pipefail
./scripts/verify-core-linux.sh
npm --prefix frontend run typecheck
PYTHONDONTWRITEBYTECODE=1 python3 scripts/test-verify-go-tests.py
go vet -tags webkit2_41 ./...
mkdir -p build/test-results
go test -json -count=1 -tags webkit2_41 ./... | tee build/test-results/build.jsonl
python3 scripts/verify-go-tests.py --suite build build/test-results/build.jsonl
go test -race -tags webkit2_41 ./internal/app ./internal/core ./internal/service ./internal/sys

# Isolated namespace and protocol suites (do not touch host proxy/routes)
./scripts/test-dns-quic-linux.sh -json | tee build/test-results/dns-quic.jsonl
python3 scripts/verify-go-tests.py --suite dns-quic build/test-results/dns-quic.jsonl
NEXTBOX_TEST_TUN_NAMESPACE=1 go test -json -count=1 -tags webkit2_41 ./internal/core -run '^TestTUNNamespaceTraffic$' | tee build/test-results/tun.jsonl
python3 scripts/verify-go-tests.py --suite tun build/test-results/tun.jsonl
NEXTBOX_TEST_PROTOCOL_NAMESPACE=1 go test -json -count=1 -tags webkit2_41 ./internal/core -run '^TestProtocolNamespaceTraffic$' | tee build/test-results/protocol-namespace.jsonl
python3 scripts/verify-go-tests.py --suite protocol-namespace build/test-results/protocol-namespace.jsonl
NEXTBOX_TEST_PROCESS_NAMESPACE=1 go test -json -count=1 -tags webkit2_41 ./internal/core -run '^TestProcessIdentityNamespaceTraffic$' | tee build/test-results/process-namespace.jsonl
python3 scripts/verify-go-tests.py --suite process-namespace build/test-results/process-namespace.jsonl

# .deb package inspection and frontend exit regression tests
./scripts/verify-package.sh build/packages/nextbox_2.4.1~ubuntu22.04.6_amd64.deb
node --test frontend/tests/exit.test.mjs
```

### 4. Repository Layout & Topic Docs

<details>
<summary>Project layout</summary>

```text
main.go                      Entry point: CLI flags and embedded UI/i18n/places
cmd/
  genicon/                   Application icon generator
  nextbox-service/           Privileged TUN systemd/D-Bus service binary (supports --version)
internal/
  app/                       Wails backend API, window/tray lifecycle, XDG paths, core/service glue
  clash/                     Clash subscription groups/rules/DNS conversion & subscription DNS detection
  config/                    sing-box 1.12+ config builder, DNS overrides, Linux TUN & WireGuard converter
  core/                      sing-box process runner, Clash API client, latency tests & namespace suites
  geo/                       Exit IP/country/ASN probing, sing-geoip lookup, region guessing
  i18n/                      Shared translations (zh-CN, zh-TW, en)
  icon/                      Procedural paw PNG icon renderer
  keyring/                   Linux Secret Service (D-Bus + secret-tool) integration
  link/                      Share-link parsing/export & Base64/Clash/sing-box subscription parsers
  logfile/                   Log rotation and retention pruning
  ruleset/                   Embedded base rule-sets (geoip-cn, geosite-cn, geosite-geolocation-!cn)
  service/                   D-Bus service, polkit/logind session validation, config sanitizer & redactor
  store/                     Data model, JSON persistence, deduplication, encryption state machine
  sub/                       Subscription HTTP downloader and usage header parser
  sys/                       GNOME gsettings proxy lease, XDG autostart, /proc & desktop session hooks
  update/                    Read-only GitHub Releases version check
  vault/                     AES-256-GCM encryption (PBKDF2 & Secret Service)
frontend/
  src/                       Vue 3 + TypeScript desktop UI
  tests/                     Playwright-based exit and tray regression tests
packaging/linux/             systemd unit, D-Bus/polkit policies, desktop entry, maintainer scripts, icons, build-info
scripts/                     Linux core/GUI/deb build & verification scripts, Go test gates
test/fixtures/dnsquic/       Standalone DoQ / DoH3 loopback fixture Go module
third_party/systray/         Vendored fyne.io/systray (Linux StatusNotifierItem support)
docs/ubuntu/                 Ubuntu development, installation, usage, data, core, and validation docs
.github/workflows/build.yml  Ubuntu 22.04 amd64 candidate build and test gate workflow
```

</details>

- [development.md](docs/ubuntu/development.md) — Toolchain, build steps, CI gates, and repo policy (ZH)
- [installation.md](docs/ubuntu/installation.md) — `.deb` installation, polkit authorization, diagnostics, upgrades/removal (ZH)
- [network-usage.md](docs/ubuntu/network-usage.md) — Local ports / GNOME proxy / TUN, exclusions, and DNS notes (ZH)
- [data-and-desktop.md](docs/ubuntu/data-and-desktop.md) — XDG paths, keyring/password lock, backups, window/tray behavior (ZH)
- [core.md](docs/ubuntu/core.md) — Pinned sing-box `v1.14.4` and `libcronet.so` build & verification (ZH)
- [protocol-fixtures.md](docs/ubuntu/protocol-fixtures.md) — Local protocol matrix, Naive H3, and WireGuard compatibility (EN)
- [tun-namespace.md](docs/ubuntu/tun-namespace.md) — Isolated `unshare` TUN, DNS, and chain traffic tests (ZH)
- [validation.md](docs/ubuntu/validation.md) — Automated gates and remaining acceptance checklist (ZH)

---

## Acknowledgements & License

- **Upstream Author**: Grateful acknowledgement to [**Efah-Dev**](https://github.com/Efah-Dev) for creating and open-sourcing [**NextBox**](https://github.com/Efah-Dev/NextBox), from which this fork derives its core architecture and UI.
- **Related Open-Source Projects**: [MatsuriDayo/nekoray](https://github.com/MatsuriDayo/nekoray), [SagerNet/sing-box](https://github.com/SagerNet/sing-box), [sing-geosite](https://github.com/SagerNet/sing-geosite), [sing-geoip](https://github.com/SagerNet/sing-geoip), [Wails](https://wails.io), [Vue](https://vuejs.org), [fyne systray](https://github.com/fyne-io/systray), [godbus/dbus](https://github.com/godbus/dbus), [maxminddb-golang](https://github.com/oschwald/maxminddb-golang), [Noto Sans SC](https://github.com/notofonts/noto-cjk), [Simple Icons](https://github.com/simple-icons/simple-icons), and [Twemoji](https://github.com/twitter/twemoji).
- `.deb` builds automatically collect full dependency license texts into `/usr/share/doc/nextbox/licenses/`.

**License**: [GPL-3.0-or-later](LICENSE). Please use this software in compliance with the laws and regulations of your country or region.
