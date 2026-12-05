# Local Linux protocol traffic fixtures

The local fixtures exercise Reality, Vision, Reality+Vision and direct Naive
HTTP/3 through both main and latency builders. Legacy WireGuard with a
single-network restriction remains unsupported. Passing its safe rejection tests
does not establish compatibility with those saved profiles. See the
[regression testing guide](validation.md) for DNS, routing and release gates.

`internal/core/protocols_linux_test.go` runs the bundled sing-box client and
server against a temporary HTTP/HTTPS endpoint. It uses `config.BuildTest`,
including the application's per-node proxy authentication and ShadowTLS expansion;
the Reality/Vision variants also exercise `config.Build`.
Each successful case must return an exact, randomly generated response body.
The test then stops the protocol server and requires the next request to fail
without reaching the HTTP endpoint. This control detects accidental direct
routing; configuration acceptance and API readiness alone do not count as
traffic success.

## Running the fixtures

Run from `NextBox_ubuntu` with the project Go toolchain:

```sh
./scripts/verify-core-linux.sh
go test ./internal/core -run '^TestLocalProtocolTraffic$' -count=1 -v
NEXTBOX_TEST_PROTOCOL_NAMESPACE=1 go test ./internal/core -run '^TestProtocolNamespaceTraffic$' -count=1 -v
```

The verification script is a **release prerequisite**: it requires the packaged
`sing-box`, `libcronet.so`, and manifest, verifies their hashes and platform, and
checks shared-library dependencies. A developer test run skips the matrix when
the core binary is absent, so a green `go test` without the prerequisite is not
release evidence. With the binary present, missing protocol support, missing
Cronet, rejected configuration, startup errors, and traffic failures fail the
test. Direct Naive HTTP/3 and WireGuard have separate mandatory opt-in namespace
fixtures described below. Skipping either fixture is not release evidence for
those paths.

The fixture schemas were checked against the locally pinned
`github.com/sagernet/sing-box@v1.14.4` module, particularly `option/` and
`protocol/naive/`. Revalidate the matrix when changing the core or Cronet build.

## Traffic coverage

| Case | Exercised configuration |
| --- | --- |
| Shadowsocks | AES-128-GCM, generated password |
| VMess | Generated UUID, automatic security, TCP |
| VLESS | Generated UUID, WebSocket `/fixture`, verified TLS |
| VLESS Reality | Generated UUID and X25519 keys, local TLS 1.3 camouflage handshake, authenticated Reality |
| VLESS Vision | `xtls-rprx-vision` over verified TLS and over Reality; verified TLS 1.3 application stream with a response spanning multiple TLS records |
| Trojan | Generated password, verified TLS |
| Hysteria2 | Generated password, verified TLS, QUIC transport |
| TUIC | Generated UUID/password, verified TLS, `h3` ALPN |
| AnyTLS | Generated password and verified TLS |
| HTTP | Username/password proxy |
| SOCKS | Username/password SOCKS5 proxy |
| Naive HTTP/2 | Verified TLS; TCP-only server prevents HTTP/3 fallback |
| Naive HTTP/3 | Verified TLS; UDP-only server prevents HTTP/2 fallback; both a confined SOCKS transport and direct dialing in an isolated namespace |
| ShadowTLS | Strict v3, local TLS 1.3 handshake server, Shadowsocks inner stream, application transport expansion |
| WireGuard | Legacy single-peer profile converted to endpoint; main and latency paths transfer exact bodies in an isolated namespace, followed by a stopped-peer negative control |

Reality, Vision, and direct Naive HTTP/3 run through both `config.Build` (the
main connection path) and authenticated `config.BuildTest` (the latency path).
A documentation address forces the main route through the selected node; only
the local protocol server maps that address to the local response endpoint.
Vision fetches a verified HTTPS response larger than 100 KiB, crossing TLS
records and the flow's initial filtering window. Reality uses a temporary local
TLS 1.3 camouflage server with X25519, so no public camouflage host is involved.
The successful Reality connection must authenticate with its generated key and
short ID; the ordinary CA trust path cannot substitute for Reality verification.

Each covered case transfers HTTP over TCP through the protocol. QUIC-based
protocols carry that stream over UDP, but this does **not** validate arbitrary
UDP application traffic, DNS tunneling, packet loss, WAN throughput, or server
implementations other than the pinned sing-box server.

The fixture creates temporary CA/server certificates, UUIDs, passwords, ports,
and working directories. TLS verification stays enabled. Every listener binds
loopback; no subscription, public test endpoint, host root privileges, system
proxy, TUN interface, system trust store, or host route changes are needed. Readiness uses
the core API and requests use deadlines instead of fixed startup sleeps.
Cleanup stops child processes, closes listeners, and removes temporary files.

Cronet's HTTP/3 setup probes a public IPv6 address even with a local proxy.
The HTTP/3 fixture therefore sends its transport through a local SOCKS helper
whose server routing rejects every destination except loopback and the explicitly
mapped documentation response address. This confines the
probe to the fixture. It also uses `127.0.0.1` as the certificate identity;
Cronet otherwise resolves `localhost` to `::1`, which does not match the
deliberately IPv4-only listener. The ordinary matrix retains that confined SOCKS
topology.

`TestProtocolNamespaceTraffic/naive-h3-direct` additionally exercises direct
Naive HTTP/3 with no helper outbound or detour. It starts a fresh user/network
namespace, verifies that its network namespace differs from the parent's,
requires that only loopback exists and that both IPv4/IPv6 route tables start
empty, and then enables loopback. The child has no TUN, dummy uplink, default
route, host interface, or internet uplink. Both builders transfer an exact body
through a UDP-only Naive server, then reject traffic after that server stops.
The parent compares interface, IPv4/IPv6 route/rule, and resolver snapshots before
and after the child. Opting in requires usable `unshare`/`ip` and the packaged
core; missing isolation or resources fails instead of skipping. The Cronet probe
can run only inside the isolated namespace and cannot leave it.

## WireGuard compatibility and isolated traffic

The pinned WireGuard endpoint options expose `listen_port` but no listen
address. Its standard bind implementation opens `:<port>` and `[::]:<port>`.
Although its userspace network stack can avoid a kernel TUN interface, that
server binding does not meet this suite's loopback-only listener requirement.
The separate `NEXTBOX_TEST_TUN_NAMESPACE=1` suite runs this listener inside a
verified user/network namespace with no host or internet uplink. See
[tun-namespace.md](tun-namespace.md). Generated X25519 keys and local responders
exercise both `Build` and `BuildTest`; stopping the peer prevents further traffic.

The Linux generator converts stored legacy outbounds to runtime endpoints without
rewriting saved node JSON. It maps local addresses, interface fields and peer
addresses, preserves detour/tag, and honors legacy precedence: nonempty `peers`
override the top-level server; empty/null peers fall back to it. Main, latency,
multi-peer-form and both positions in a two-hop chain pass pinned-core checks.
The actual WireGuard traffic fixture covers one peer and TCP application traffic.

An omitted/null/empty-list or TCP+UDP `network` field has default endpoint behavior.
Legacy TCP-only or UDP-only restrictions are explicitly rejected with a migration
message: the endpoint lacks the old field. Tests require this failure without
mutating saved JSON for both builders and either position in a two-hop chain.
This remains a compatibility gap; removing such a restriction requires reviewing
the intended routing policy first. Do not silently remove it from user data or
claim full historical option parity.

The 1.14.4 compatibility investigation checked the pinned source:

- `option/wireguard.go`: `WireGuardEndpointOptions` has no `network` option.
- `protocol/wireguard/endpoint.go`: `NewEndpoint` advertises TCP, UDP, and ICMP
  unconditionally; its `DialContext` and `ListenPacket` have no legacy filter.
- `option/group.go` and `protocol/group/selector.go`: selectors do not expose a
  network filter and forward dialing to their selected endpoint.
- `common/dialer/detour.go`: a chain hop's detour invokes the target dialer
  directly. Adding global route rules would not constrain that invocation;
  rejecting an application network globally would also affect other nodes and
  confuse the application stream with a protocol hop's transport network.
- `protocol/direct/outbound.go`: the direct outbound rejects `detour`, so a
  direct outbound with a legacy network setting cannot wrap the endpoint.

No equivalent conversion using the fixed core's exposed configuration was
identified. Preserving this option requires a core-level endpoint/dialer filter
or an explicit replacement architecture, with TCP/UDP and chained traffic
validation. The current converter keeps its explicit migration error.

Task 7.6 must remain open until that restriction has an equivalent implementation
with actual allowed/rejected TCP and UDP traffic, including both chain positions,
or the compatibility scope is explicitly revised. Configuration checks for the
multi-peer form and two-hop WireGuard placement do not replace such traffic proof.

## Gate boundaries

Release gating must inspect required named leaves and reject missing, skipped or
failed entries. Namespace wrappers must also validate their compiled child's
required pass lines and reject child skips; an outer Go test pass alone is
insufficient. Keep complete Go JSON output with the candidate build outside the
source tree or under ignored `build/test-results/`. See [validation.md](validation.md).

## Remaining validation

This matrix does not establish Ubuntu 22.04 desktop/session behavior, privileged
TUN/service operation, real subscription interoperability,
other VMess/VLESS transports, other Shadowsocks ciphers/plugins, or full
protocol-option parity, including constrained WireGuard network settings. Those
require their own evidence and must not be marked passed based on these fixtures. The main `config.Build` routing path and latency
measurement behavior have separate tests; this matrix specifically exercises
the generated authenticated `BuildTest` traffic path and the explicitly listed
main-path variants. Mutation checks reject an invalid Reality public key, an
omitted client Vision flow, and HTTP/2 dialing against the UDP-only Naive server.
These fixtures establish local pinned-server compatibility,
not every protocol option or external server implementation.
