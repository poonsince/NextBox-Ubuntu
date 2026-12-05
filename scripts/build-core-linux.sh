#!/usr/bin/env bash
set -euo pipefail
root=$(cd -- "$(dirname -- "${BASH_SOURCE[0]}")/.." && pwd)
out="$root/build/bin/core"
export GOTOOLCHAIN=go1.26.10
export GOOS=linux GOARCH=amd64 CGO_ENABLED=0
version=v1.14.4
commit=c005f35300ce76427dc285481ec5695f5b179cd2
tags=with_gvisor,with_quic,with_dhcp,with_wireguard,with_utls,with_clash_api,with_naive_outbound,with_purego,badlinkname,tfogo_checklinkname0
mkdir -p "$out"
metadata=$(mktemp)
trap 'rm -f "$metadata"' EXIT
go mod download -json "github.com/sagernet/sing-box@$version" > "$metadata"
source_dir=$(python3 - "$metadata" "$commit" <<'PY'
import json,sys
x=json.load(open(sys.argv[1]))
if x.get('Origin',{}).get('Hash') != sys.argv[2]:
    raise SystemExit('sing-box source commit mismatch')
print(x['Dir'])
PY
)
cd "$source_dir"
shared_ld=$(cat release/LDFLAGS)
go build -mod=readonly -trimpath -tags "$tags" \
  -ldflags "-X github.com/sagernet/sing-box/constant.Version=${version#v} $shared_ld -s -w -buildid=" \
  -o "$out/sing-box" ./cmd/sing-box
go mod download github.com/sagernet/cronet-go/lib/linux_amd64
library=$(go list -m -f '{{.Dir}}' github.com/sagernet/cronet-go/lib/linux_amd64)
install -m 0644 "$library/libcronet.so" "$out/libcronet.so"
"$out/sing-box" version
python3 - "$out" "$commit" "$tags" "$metadata" <<'PY'
import hashlib,json,pathlib,subprocess,sys
p=pathlib.Path(sys.argv[1])
x={'version':'1.14.4','commit':sys.argv[2],'tags':sys.argv[3].split(','),
   'go':subprocess.check_output(['go','version'],text=True).strip(),
   'source':json.load(open(sys.argv[4])),
   'cronet':subprocess.check_output(['go','list','-m','github.com/sagernet/cronet-go/lib/linux_amd64'],text=True).strip(),
   'sha256':{name:hashlib.sha256((p/name).read_bytes()).hexdigest() for name in ('sing-box','libcronet.so')}}
# The module cache path is local build information, not a runtime dependency.
for k in ('Dir','Zip','GoMod','Info'): x['source'].pop(k,None)
(p/'manifest.json').write_text(json.dumps(x,indent=2)+'\n')
PY
