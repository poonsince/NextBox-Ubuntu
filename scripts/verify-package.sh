#!/usr/bin/env bash
# Structural and runtime-library inspection; does not install or start services.
set -euo pipefail
export LC_ALL=C
root=$(cd -- "$(dirname -- "${BASH_SOURCE[0]}")/.." && pwd)
package=${1:?Usage: scripts/verify-package.sh path/to/nextbox_amd64.deb}
[[ -s "$package" ]] || { echo "Missing package: $package" >&2; exit 1; }
[[ $(dpkg-deb -f "$package" Package) == nextbox ]]
[[ $(dpkg-deb -f "$package" Architecture) == amd64 ]]
work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT
dpkg-deb -x "$package" "$work"
dpkg-deb -e "$package" "$work/DEBIAN"
for path in usr/lib/nextbox/nextbox usr/lib/nextbox/nextbox-service usr/lib/nextbox/core/sing-box \
  usr/lib/nextbox/core/libcronet.so usr/lib/nextbox/core/manifest.json usr/bin/nextbox \
  lib/systemd/system/nextbox-service.service usr/share/applications/org.nextbox.NextBox.desktop \
  usr/share/dbus-1/system.d/org.nextbox.Service1.conf \
  usr/share/polkit-1/actions/org.nextbox.service.policy usr/share/doc/nextbox/build-info.json \
  usr/share/doc/nextbox/copyright usr/share/doc/nextbox/licenses/NextBox-LICENSE \
  DEBIAN/postinst DEBIAN/prerm DEBIAN/postrm DEBIAN/md5sums; do
  [[ -s "$work/$path" ]] || { echo "Missing package entry: $path" >&2; exit 1; }
done
/usr/bin/python3 "$root/scripts/verify-package-icons.py" "$work"
(cd "$work" && md5sum --check --quiet DEBIAN/md5sums)
"$root/scripts/verify-core-linux.sh" "$work/usr/lib/nextbox/core"
for name in nextbox nextbox-service core/sing-box core/libcronet.so; do
  path="$work/usr/lib/nextbox/$name"
  file "$path" | grep -q 'ELF 64-bit.*x86-64'
  if readelf -d "$path" | grep -q '(NEEDED)'; then
    deps=$(ldd "$path")
    if grep -q 'not found' <<< "$deps"; then
      echo "Missing runtime library for $name: $deps" >&2; exit 1
    fi
  fi
  # Runtime loader paths must not point at a development checkout/cache.
  if readelf -d "$path" | grep -E 'RPATH|RUNPATH' | grep -E '/home/|/tmp/|/root/'; then
    echo "Development runtime search path: $name" >&2; exit 1
  fi
  if strings "$path" | grep -E '(^|[[:space:]])/home/[^/[:space:]]+/|(^|[[:space:]])/tmp/tmp\.|(^|[[:space:]])/root/[^/[:space:]]+/'; then
    echo "Embedded checkout or temporary build path: $name" >&2; exit 1
  fi
done
for script in "$work/DEBIAN/"{postinst,prerm,postrm} "$work/usr/bin/nextbox"; do
  test -x "$script"
  sh -n "$script"
done
if find "$work" -type f \( -iname '*.dll' -o -iname '*.exe' \) | grep -q .; then
  echo 'Windows runtime in Linux package' >&2; exit 1
fi
if find "$work" -type f -perm /6000 | grep -q .; then
  echo 'Unexpected setuid/setgid package file' >&2; exit 1
fi
if grep -R -E '/home/|/tmp/|/root/|^[[:space:]]*(exec[[:space:]]+)?(sudo|pkexec)' \
  "$work/usr/bin" "$work/lib/systemd" "$work/usr/share/applications" \
  "$work/usr/share/dbus-1" "$work/usr/share/polkit-1"; then
  echo 'Development path or elevated GUI launcher in runtime configuration' >&2; exit 1
fi
python3 - "$work" "$package" <<'PY'
import hashlib,json,pathlib,subprocess,sys,tarfile,xml.etree.ElementTree as ET
p=pathlib.Path(sys.argv[1])
info=json.loads((p/'usr/share/doc/nextbox/build-info.json').read_text())
for name,want in info['sha256'].items():
    actual=hashlib.sha256((p/'usr/lib/nextbox'/name).read_bytes()).hexdigest()
    if actual != want: raise SystemExit('Build manifest checksum mismatch: '+name)
for path in ('usr/share/dbus-1/system.d/org.nextbox.Service1.conf', 'usr/share/polkit-1/actions/org.nextbox.service.policy'):
    ET.parse(p/path)
proc=subprocess.Popen(['dpkg-deb','--fsys-tarfile',sys.argv[2]],stdout=subprocess.PIPE)
with tarfile.open(fileobj=proc.stdout,mode='r|') as archive:
    for entry in archive:
        if entry.uid != 0 or entry.gid != 0: raise SystemExit('Non-root package owner: '+entry.name)
        if entry.name.startswith(('./home/','./root/','./var/lib/nextbox/')):
            raise SystemExit('User or authorization state accidentally packaged: '+entry.name)
if proc.wait(): raise SystemExit('Could not inspect archive ownership')
PY
if command -v desktop-file-validate >/dev/null; then
  desktop-file-validate "$work/usr/share/applications/org.nextbox.NextBox.desktop"
fi
printf 'Package structure, GTK icon lookup, ELF dependencies, checksums, policies and ownership passed.\n'
printf 'Not performed: install/upgrade/remove, live GUI, polkit, TUN or real protocol traffic.\n'
