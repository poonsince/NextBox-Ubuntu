# QUIC DNS fixture

This separate Go module supplies loopback-only DNS over QUIC and DNS over
HTTP/3 servers. Its pinned QUIC dependencies do not enter the application
module or release package.

Run `GO=/path/to/go ./scripts/test-dns-quic-linux.sh -v` from the application
root. The script builds a temporary race-instrumented fixture and runs actual
DNS and target HTTP traffic plus unknown-CA negative controls for both
transports. A cached module set supports `GOPROXY=off GOSUMDB=off`.

Ordinary `go test ./...` leaves this suite disabled. Setting
`NEXTBOX_TEST_DNS_QUIC=1` explicitly requires an executable
`NEXTBOX_TEST_DNS_QUIC_FIXTURE`; a missing fixture fails the tests.

The fixture binds only UDP on `127.0.0.1`, accepts one configured test name,
returns a loopback IPv4 answer, and verifies `doq` or HTTP/3 ALPN. HTTP/3
requires `/fixture-dns`. JSON events expose readiness and successfully
decoded questions; they do not replace the end-to-end traffic assertions.
