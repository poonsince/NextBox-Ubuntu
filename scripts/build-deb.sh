#!/usr/bin/env bash
# Assemble a candidate package only; never install it or run maintainer scripts.
set -euo pipefail
export LC_ALL=C
root=$(cd -- "$(dirname -- "${BASH_SOURCE[0]}")/.." && pwd)
cd "$root"
for tool in dpkg-deb dpkg-shlibdeps dpkg-query python3 readelf file sha256sum go; do
  command -v "$tool" >/dev/null || { echo "Missing packaging tool: $tool" >&2; exit 1; }
done
/usr/bin/python3 -c 'import gi; gi.require_version("Gtk", "3.0"); gi.require_version("GdkPixbuf", "2.0"); from gi.repository import Gtk, GdkPixbuf' || {
  echo 'Install python3-gi and gir1.2-gtk-3.0 for package icon generation and verification.' >&2; exit 1;
}
[[ $(dpkg --print-architecture) == amd64 ]] || { echo 'Build on Ubuntu 22.04 amd64.' >&2; exit 1; }
host_target=$( . /etc/os-release; printf '%s %s' "$ID" "$VERSION_ID")
[[ "$host_target" == "ubuntu 22.04" ]] || { echo 'Use Ubuntu 22.04 to derive compatible runtime dependencies.' >&2; exit 1; }
app_version=$(python3 -c 'import json; print(json.load(open("wails.json"))["info"]["productVersion"])')
version=${VERSION:-"$app_version~ubuntu22.04.6"}
dpkg --validate-version "$version"
bin=${BIN_DIR:-"$root/build/bin"}
out=${OUTPUT_DIR:-"$root/build/packages"}
mkdir -p "$out"
out=$(cd "$out" && pwd)
for name in nextbox nextbox-service; do
  [[ -s "$bin/$name" && -x "$bin/$name" ]] || { echo "Missing executable: $bin/$name" >&2; exit 1; }
  file "$bin/$name" | grep -q 'ELF 64-bit.*x86-64' || { echo "Not Linux amd64: $name" >&2; exit 1; }
done
"$root/scripts/verify-core-linux.sh" "$bin/core"
work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT
pkg="$work/package"
install -Dm0755 "$bin/nextbox" "$pkg/usr/lib/nextbox/nextbox"
install -Dm0755 "$bin/nextbox-service" "$pkg/usr/lib/nextbox/nextbox-service"
install -Dm0755 "$bin/core/sing-box" "$pkg/usr/lib/nextbox/core/sing-box"
for name in libcronet.so manifest.json; do install -Dm0644 "$bin/core/$name" "$pkg/usr/lib/nextbox/core/$name"; done
install -Dm0755 packaging/linux/launcher "$pkg/usr/bin/nextbox"
install -Dm0644 packaging/linux/nextbox-service.service "$pkg/lib/systemd/system/nextbox-service.service"
install -Dm0644 packaging/linux/org.nextbox.Service1.conf "$pkg/usr/share/dbus-1/system.d/org.nextbox.Service1.conf"
install -Dm0644 packaging/linux/org.nextbox.service.policy "$pkg/usr/share/polkit-1/actions/org.nextbox.service.policy"
install -Dm0644 packaging/linux/org.nextbox.NextBox.desktop "$pkg/usr/share/applications/org.nextbox.NextBox.desktop"
/usr/bin/python3 packaging/linux/install-icons.py build/appicon.png "$pkg/usr/share/icons/hicolor"
install -Dm0644 packaging/linux/copyright "$pkg/usr/share/doc/nextbox/copyright"
for doc in docs/ubuntu/*.md; do
  install -Dm0644 "$doc" "$pkg/usr/share/doc/nextbox/$(basename "$doc")"
done
# Test logs and screenshots are build artifacts, not package inputs.
for script in postinst prerm postrm; do install -Dm0755 "packaging/linux/maintainer/$script" "$pkg/DEBIAN/$script"; done
# dpkg-shlibdeps resolves actual ELF symbol requirements against this Jammy host.
mkdir -p "$work/debian"
cat > "$work/debian/control" <<CONTROL
Source: nextbox
Section: net
Priority: optional
Maintainer: NextBox contributors <maintainers@nextbox.invalid>

Package: nextbox
Architecture: amd64
Description: NextBox desktop proxy client
CONTROL
elf_args=()
for path in "$pkg/usr/lib/nextbox/nextbox" "$pkg/usr/lib/nextbox/nextbox-service" "$pkg/usr/lib/nextbox/core/"{sing-box,libcronet.so}; do
  if readelf -d "$path" | grep -q '(NEEDED)'; then elf_args+=("-e$path"); fi
done
shared=$(cd "$work" && dpkg-shlibdeps -O "${elf_args[@]}")
shared=${shared#shlibs:Depends=}
# 2.50.4 is the current tested candidate floor, not a measured historical minimum.
depends="$shared, libgtk-3-0 (>= 3.24.33), libwebkit2gtk-4.1-0 (>= 2.50.4), hicolor-icon-theme, libsecret-tools, dbus, policykit-1, systemd, init-system-helpers (>= 1.52), libglib2.0-bin, gsettings-desktop-schemas, ca-certificates"
python3 packaging/linux/package-info.py "$root" "$pkg" "$app_version" "$version" "$depends"
cat > "$pkg/DEBIAN/control" <<CONTROL
Package: nextbox
Version: $version
Section: net
Priority: optional
Architecture: amd64
Maintainer: NextBox contributors <maintainers@nextbox.invalid>
Installed-Size: $(du -sk "$pkg/usr" "$pkg/lib" | awk '{n+=$1} END {print n}')
Depends: $depends
Recommends: gnome-keyring
Homepage: https://github.com/Efah-Dev/NextBox
Description: NextBox desktop proxy client for GNOME X11
 Candidate Ubuntu 22.04 desktop client with the matching sing-box core and
 Cronet library. Privileged TUN operations use a separate system service.
CONTROL
# Stable ownership, ordering and timestamps for fixed package inputs. Rebuilding
# the GUI/toolchain can still change bytes; this is not a bit-identical promise.
export SOURCE_DATE_EPOCH=${SOURCE_DATE_EPOCH:-1795737600}
find "$pkg" -print0 | xargs -0 touch --no-dereference --date="@$SOURCE_DATE_EPOCH"
(cd "$pkg" && find usr lib -type f -print0 | sort -z | xargs -0 md5sum > DEBIAN/md5sums)
touch --date="@$SOURCE_DATE_EPOCH" "$pkg/DEBIAN/md5sums"
artifact="$out/nextbox_${version}_amd64.deb"
dpkg-deb --root-owner-group -Zxz -z6 --build "$pkg" "$artifact"
"$root/scripts/verify-package.sh" "$artifact"
(cd "$out" && sha256sum "$(basename "$artifact")" > "$(basename "$artifact").sha256")
printf 'Candidate package: %s\n' "$artifact"
