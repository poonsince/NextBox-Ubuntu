#!/usr/bin/env bash
set -euo pipefail
root=$(cd -- "$(dirname -- "${BASH_SOURCE[0]}")/.." && pwd)
go_bin=${GO:-go}
fixture_dir=$(mktemp -d "${TMPDIR:-/tmp}/nextbox-dns-quic.XXXXXXXX")
trap 'rm -rf -- "$fixture_dir"' EXIT
(
  cd -- "$root/test/fixtures/dnsquic"
  GOWORK=off "$go_bin" build -race -trimpath -mod=readonly -o "$fixture_dir/dnsquic" .
)
cd -- "$root"
NEXTBOX_TEST_DNS_QUIC=1 NEXTBOX_TEST_DNS_QUIC_FIXTURE="$fixture_dir/dnsquic" \
  "$go_bin" test -race -mod=readonly -tags webkit2_41 ./internal/core \
  -run '^TestDNSQUIC(TransportsLocalTraffic|RejectsUntrustedCertificate)$' -count=1 "$@"
