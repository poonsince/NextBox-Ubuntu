#!/usr/bin/env bash
set -euo pipefail
cd -- "$(dirname -- "${BASH_SOURCE[0]}")/.."
test "$(uname -m)" = x86_64
pkg-config --exists gtk+-3.0 webkit2gtk-4.1
if [[ "$(wails version | head -n1)" != v2.17.0 ]]; then
  echo 'Wails 2.17.0 is required' >&2
  exit 1
fi
(cd frontend && npm ci && npm run typecheck)
wails build -trimpath -tags webkit2_41 -o nextbox
