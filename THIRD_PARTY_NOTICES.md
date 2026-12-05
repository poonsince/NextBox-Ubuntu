# Third-Party Notices

NextBox (Ubuntu) is licensed under the GNU General Public License v3.0 or later (see [LICENSE](LICENSE)).
It bundles, compiles, or downloads on demand the third-party software and data listed below.

## Bundled Runtime Binaries & Embedded UI Assets

The `.deb` candidate package (`nextbox_<version>_amd64.deb`, installed under `/usr/lib/nextbox/`) and built binaries include:

| Component | Version | License | Source |
|---|---|---|---|
| sing-box (`/usr/lib/nextbox/core/sing-box`) | `1.14.4` (commit `c005f35300ce76427dc285481ec5695f5b179cd2`) | GPL-3.0-or-later, with an additional naming clause (see below) | https://github.com/SagerNet/sing-box/tree/v1.14.4 |
| cronet-go (`/usr/lib/nextbox/core/libcronet.so`, used by NaiveProxy) | `github.com/sagernet/cronet-go/lib/linux_amd64` `v0.0.0-20260912104006-c10c03c318db` (pinned by sing-box `1.14.4`) | GPL-3.0-or-later; built from the Chromium network stack (BSD-3-Clause) | https://github.com/SagerNet/cronet-go |
| Noto Sans SC (`@fontsource-variable/noto-sans-sc`, embedded in `nextbox`) | `5.3.1` | SIL Open Font License 1.1 (`OFL-1.1`) | https://github.com/notofonts/noto-cjk |
| Twemoji Country Flags (`country-flag-emoji-polyfill`, embedded in `nextbox`) | `0.1.10` | MIT (polyfill/font packaging); CC-BY-4.0 (Twemoji artwork) | https://github.com/twitter/twemoji |
| Simple Icons (service catalog SVG paths in `frontend/src/services.ts`) | `13.21.0` | CC0-1.0 (brand names and logos belong to their owners and only identify each service) | https://github.com/simple-icons/simple-icons |

- `core/sing-box` is built **unmodified** from the pinned official `sing-box` `v1.14.4` source by `scripts/build-core-linux.sh` using `GOTOOLCHAIN=go1.26.10` (`GOOS=linux GOARCH=amd64 CGO_ENABLED=0`) and the feature tags required by NextBox (`with_gvisor`, `with_quic`, `with_dhcp`, `with_wireguard`, `with_utls`, `with_clash_api`, `with_naive_outbound`, `with_purego`, `badlinkname`, `tfogo_checklinkname0`). Its corresponding source code is available at the link above. The `sing-box` license includes: *"In addition, no derivative work may use the name or imply association with this application without prior consent."* NextBox is an independent project and is **not affiliated with or endorsed by** SagerNet or the sing-box project.
- `core/libcronet.so` is copied unmodified from the pinned `github.com/sagernet/cronet-go/lib/linux_amd64` module.
- During `.deb` assembly, `packaging/linux/package-info.py` inspects the actual Go build metadata (`go version -m` on `nextbox`, `nextbox-service`, and `core/sing-box`), `core/manifest.json`, and non-dev `frontend/package-lock.json` entries, collecting available upstream license and notice files into `/usr/share/doc/nextbox/licenses/` and recording exact component versions and SHA-256 digests in `/usr/share/doc/nextbox/build-info.json`.

## Compiled Go & Frontend Libraries (Ubuntu Build)

Compiled into the Linux `nextbox` GUI binary (`-tags webkit2_41`, dynamically linked against system `libgtk-3-0` and `libwebkit2gtk-4.1-0`) and/or `nextbox-service`:

| Component | Version | License |
|---|---|---|
| Wails v2 (`github.com/wailsapp/wails/v2`) | `v2.17.0` | MIT |
| fyne systray (`fyne.io/systray`, local modified copy in `third_party/systray/`) | `v1.12.2` | Apache-2.0 |
| godbus (`github.com/godbus/dbus/v5`) | `v5.1.0` | BSD-2-Clause |
| maxminddb-golang (`github.com/oschwald/maxminddb-golang`) | `v1.13.1` | ISC |
| yaml.v3 (`gopkg.in/yaml.v3`) | `v3.0.1` | MIT and Apache-2.0 |
| Go extended libraries (`golang.org/x/net`, `golang.org/x/sys`) | `v0.56.0`, `v0.46.0` | BSD-3-Clause |
| Indirect Go dependencies linked into `nextbox` (`leaanthony/go-ansi-parser`, `leaanthony/slicer`, `leaanthony/u`, `rivo/uniseg`) | `v1.6.1`, `v1.6.0`, `v1.1.1`, `v0.4.7` | MIT |
| Indirect Go dependency (`github.com/pkg/errors`) | `v0.9.1` | BSD-2-Clause |
| Vue 3 (`vue`) | `3.5.44` (`^3.5.13` in `package.json`) | MIT |

Notes:
- `nextbox-service` compiles in `github.com/godbus/dbus/v5` (`v5.1.0`), `github.com/oschwald/maxminddb-golang` (`v1.13.1`), and `golang.org/x/sys` (`v0.46.0`).
- `third_party/systray/systray_unix.go` is locally adapted for Linux `StatusNotifierItem` / `DbusMenu` so `systrayReady` fires only after registration with `org.kde.StatusNotifierWatcher` succeeds and session bus connections/signals close cleanly (`third_party/systray/NEXTBOX.md` also documents upstream fork history).
- `go.mod` / `go.sum` additionally contain indirect, dev-mode, or platform-gated upstream entries that are not compiled into the Linux production binaries (`nextbox`, `nextbox-service`).
- `test/fixtures/dnsquic/` uses a separate Go module solely for local DoQ / DoH3 loopback testing and is not compiled into `nextbox`, `nextbox-service`, or the `.deb` package.

## Rule-Set & GeoIP Data

| Data | License | Source |
|---|---|---|
| `geosite-cn.srs`, `geoip-cn.srs`, `geosite-geolocation-!cn.srs` (embedded unmodified in `nextbox` via `internal/ruleset/data/`) | See the upstream repositories | `rule-set` branches of https://github.com/SagerNet/sing-geosite and https://github.com/SagerNet/sing-geoip |
| Other `geosite-*` / `geoip-*` rule-sets (downloaded on demand to `~/.local/share/nextbox/rule-set/`, not bundled) | See the upstream repositories | Same as above (or user-configured mirror / URL) |
| `geoip.db` (downloaded on demand to `~/.local/share/nextbox/geoip.db` only when *Node location* is set to *Server IP*, not bundled) | See the upstream repository | `release` branch of https://github.com/SagerNet/sing-geoip |

## Origin

NextBox (Ubuntu) is forked from [Efah-Dev/NextBox](https://github.com/Efah-Dev/NextBox) (v2.4.1), which continues [NekoBox for PC (nekoray)](https://github.com/MatsuriDayo/nekoray) (`GPL-3.0`) by MatsuriDayo.
