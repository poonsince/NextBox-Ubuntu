#!/usr/bin/env bash
set -euo pipefail
root=$(cd -- "$(dirname -- "${BASH_SOURCE[0]}")/.." && pwd)
core=${1:-"$root/build/bin/core"}
for name in sing-box libcronet.so manifest.json; do
  test -s "$core/$name" || { echo "Missing required runtime: $core/$name" >&2; exit 1; }
done
test -x "$core/sing-box"
python3 - "$core" <<'PY'
import hashlib,json,pathlib,sys
p=pathlib.Path(sys.argv[1]); m=json.loads((p/'manifest.json').read_text())
for name in ('sing-box','libcronet.so'):
    if hashlib.sha256((p/name).read_bytes()).hexdigest()!=m['sha256'][name]:
        raise SystemExit('Checksum mismatch: '+name)
PY
for name in sing-box libcronet.so; do
  file "$core/$name" | grep -q 'ELF 64-bit.*x86-64' || exit 1
  if ldd "$core/$name" | grep -q 'not found'; then
    echo "Missing shared library: $name" >&2; exit 1
  fi
done
"$core/sing-box" version
