package core

import (
	"context"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"nextbox/internal/config"
	"nextbox/internal/store"
)

// TestTUNNamespaceTraffic never changes the caller's network namespace. An
// explicit opt-in launches a fresh user+network namespace with no host uplink.
// Missing isolation or core resources is a failure once opted in, not a skip.
func TestTUNNamespaceTraffic(t *testing.T) {
	if os.Getenv("NEXTBOX_TEST_TUN_NAMESPACE") != "1" {
		t.Skip("opt in with NEXTBOX_TEST_TUN_NAMESPACE=1")
	}
	own, err := os.Readlink("/proc/self/ns/net")
	if err != nil {
		t.Fatal(err)
	}
	parent := os.Getenv("NEXTBOX_TEST_PARENT_NETNS")
	if parent == "" {
		before := tunNetworkSnapshot(t)
		exe, err := os.Executable()
		if err != nil {
			t.Fatal(err)
		}
		ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
		defer cancel()
		cmd := exec.CommandContext(ctx, "unshare", "--user", "--map-root-user", "--net", exe, "-test.run=^TestTUNNamespaceTraffic$", "-test.v", "-test.timeout=80s")
		cmd.Env = append(os.Environ(), "NEXTBOX_TEST_PARENT_NETNS="+own)
		output, runErr := cmd.CombinedOutput()
		t.Logf("isolated test output:\n%s", output)
		if after := tunNetworkSnapshot(t); !reflect.DeepEqual(before, after) {
			t.Error("host network snapshot changed during test")
		}
		if runErr != nil {
			t.Fatalf("isolated TUN test failed: %v", runErr)
		}
		if strings.Contains(string(output), "--- SKIP:") {
			t.Fatal("isolated TUN test skipped a required case")
		}
		for _, name := range []string{"system", "gvisor", "mixed", "wireguard", "chain", "switch"} {
			if !strings.Contains(string(output), "--- PASS: TestTUNNamespaceTraffic/"+name+" (") {
				t.Fatalf("isolated TUN test did not pass required case %q", name)
			}
		}
		t.Log("host interfaces, IPv4/IPv6 routes/rules and resolver file unchanged")
		return
	}
	if own == parent {
		t.Fatal("refusing TUN test in parent network namespace")
	}
	interfaces, err := net.Interfaces()
	if err != nil {
		t.Fatal(err)
	}
	if len(interfaces) != 1 || interfaces[0].Name != "lo" {
		t.Fatal("refusing TUN test: namespace must initially contain only loopback")
	}
	bin, err := filepath.Abs("../../build/bin/core/sing-box")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(bin); err != nil {
		t.Fatal(err)
	}
	for _, args := range [][]string{
		{"link", "set", "lo", "up"}, {"link", "add", "fixture0", "type", "dummy"},
		{"addr", "add", "192.0.2.1/24", "dev", "fixture0"},
		{"-6", "addr", "add", "2001:db8:1::1/64", "dev", "fixture0", "nodad"},
		{"link", "set", "fixture0", "up"},
		{"route", "add", "default", "via", "192.0.2.2", "dev", "fixture0"},
		{"-6", "route", "add", "default", "via", "2001:db8:1::2", "dev", "fixture0"},
	} {
		tunIP(t, args...)
	}
	for _, variant := range []struct {
		stack  string
		mtu    int
		strict bool
	}{
		{"system", 1500, false}, {"gvisor", 1280, true}, {"mixed", 9000, true},
	} {
		t.Run(variant.stack, func(t *testing.T) {
			want := "nextbox-tun:" + RandomSecret()
			target := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { fmt.Fprint(w, want) }))
			defer target.Close()
			s := store.DefaultSettings()
			s.RouteMode, s.TunEnabled, s.EnableIPv6 = "global", true, true
			s.TunFakeIP = true
			s.TunStack, s.TunMTU, s.TunStrictRoute = variant.stack, variant.mtu, variant.strict
			s.MixedPort = protocolPort(t, false)
			s.DirectDNS = "udp://127.0.0.1:1"
			s.RemoteDNS = "udp://127.0.0.1:1"
			s.DNSOverrides = []store.DNSOverride{{Domains: []string{"fixed.nextbox.test"}, IPs: []string{"203.0.113.80", "2001:db8:2::80"}}}
			s.TunExclude = "198.51.100.0/24\n2001:db8:3::/64"
			api := protocolAPI(t)
			node := &store.Profile{ID: 1, Type: "socks", Outbound: map[string]any{"type": "socks", "server": "127.0.0.1", "server_port": 1}}
			cfg, err := config.Build(config.Input{Settings: s, Node: node, ClashAPI: api.Addr, Secret: api.Secret, RuleSetDir: t.TempDir(), SkipMissingRuleSets: true})
			if err != nil {
				t.Fatal(err)
			}
			// Only the fixture's documentation destinations are translated to the
			// local HTTP responder. The actual generated TUN settings stay intact.
			route := cfg["route"].(map[string]any)
			route["rules"] = append([]any{map[string]any{
				"ip_cidr": []string{"203.0.113.80/32", "2001:db8:2::80/128", "198.51.100.80/32", "2001:db8:3::80/128"},
				"action":  "route", "outbound": config.TagDirect,
				"override_address": "127.0.0.1", "override_port": target.Listener.Addr().(*net.TCPAddr).Port,
			}, map[string]any{
				"domain": []string{"fake.nextbox.test"}, "action": "route", "outbound": config.TagDirect,
				"override_address": "127.0.0.1", "override_port": target.Listener.Addr().(*net.TCPAddr).Port,
			}}, route["rules"].([]any)...)
			baseline := tunNetworkSnapshot(t)
			nftBefore := tunNFT(t)
			p := protocolStart(t, bin, cfg, api)
			iface, err := net.InterfaceByName("nextbox0")
			if err != nil {
				t.Fatal(err)
			}
			if iface.MTU != variant.mtu {
				t.Fatalf("MTU: got %d want %d", iface.MTU, variant.mtu)
			}
			fetch := func(address string) (string, error) {
				tr := &http.Transport{Proxy: nil, DisableKeepAlives: true}
				defer tr.CloseIdleConnections()
				c := &http.Client{Transport: tr, Timeout: 700 * time.Millisecond}
				r, err := c.Get("http://" + address + "/through-tun")
				if err != nil {
					return "", err
				}
				defer r.Body.Close()
				b, err := io.ReadAll(io.LimitReader(r.Body, 4096))
				return string(b), err
			}
			for _, address := range []string{"203.0.113.80", "[2001:db8:2::80]"} {
				body, err := fetch(address)
				if err != nil || body != want {
					t.Fatalf("TUN %s: body=%q err=%v\n%s", address, body, err, p.Tail())
				}
			}
			resolver := &net.Resolver{PreferGo: true, Dial: func(ctx context.Context, network, address string) (net.Conn, error) {
				return (&net.Dialer{}).DialContext(ctx, network, "203.0.113.53:53")
			}}
			for _, family := range []string{"ip4", "ip6"} {
				ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
				fixed, err := resolver.LookupIP(ctx, family, "fixed.nextbox.test")
				cancel()
				wantIP := "203.0.113.80"
				if family == "ip6" {
					wantIP = "2001:db8:2::80"
				}
				if err != nil || len(fixed) != 1 || fixed[0].String() != wantIP {
					t.Fatalf("fixed DNS %s: %v %v\n%s", family, fixed, err, p.Tail())
				}
				ctx, cancel = context.WithTimeout(context.Background(), 2*time.Second)
				fake, err := resolver.LookupIP(ctx, family, "fake.nextbox.test")
				cancel()
				rangeCIDR := "198.18.0.0/15"
				if family == "ip6" {
					rangeCIDR = "fc00::/18"
				}
				_, cidr, _ := net.ParseCIDR(rangeCIDR)
				if err != nil || len(fake) != 1 || !cidr.Contains(fake[0]) {
					t.Fatalf("FakeIP DNS %s: %v %v\n%s", family, fake, err, p.Tail())
				}
				body, err := fetch(net.JoinHostPort(fake[0].String(), "80"))
				if err != nil || body != want {
					t.Fatalf("FakeIP traffic %s: %v\n%s", family, err, p.Tail())
				}
			}
			for _, excluded := range []string{"198.51.100.80", "2001:db8:3::80"} {
				if route := tunIP(t, "route", "get", excluded); !strings.Contains(route, "dev fixture0") {
					t.Fatalf("excluded destination did not bypass TUN: %s", route)
				}
				if _, err := fetch(net.JoinHostPort(excluded, "80")); err == nil {
					t.Fatal("excluded destination unexpectedly reached TUN responder")
				}
			}
			select {
			case <-p.Done():
				t.Fatalf("core exited before normal stop: %v", p.ExitErr())
			default:
			}
			p.Stop()
			select {
			case <-p.Done():
				if err := p.ExitErr(); err != nil {
					t.Fatalf("core did not stop gracefully: %v", err)
				}
			default:
				t.Fatal("core still running after stop")
			}
			if _, err := net.InterfaceByName("nextbox0"); err == nil {
				t.Fatal("TUN interface remained after normal stop")
			}
			if after := tunNetworkSnapshot(t); !reflect.DeepEqual(baseline, after) {
				t.Fatalf("namespace network not restored:\nbefore %v\nafter %v", baseline, after)
			}
			if after := tunNFT(t); after != nftBefore {
				t.Fatal("namespace nftables rules remained after normal stop")
			}
			if _, err := fetch("203.0.113.80"); err == nil {
				t.Fatal("request succeeded after TUN stopped")
			}
			t.Logf("IPv4/IPv6 body, fixed DNS, FakeIP DNS+traffic, MTU=%d, strict_route=%t, excluded subnet, normal stop and negative control passed", variant.mtu, variant.strict)
		})
	}
	t.Run("wireguard", func(t *testing.T) { wireGuardNamespaceTraffic(t, bin) })
	t.Run("chain", func(t *testing.T) { chainNamespaceTraffic(t, bin) })
	t.Run("switch", func(t *testing.T) { switchNamespaceTraffic(t, bin) })
}

// Called only after the child namespace guard; reading host nftables would
// require privileges and is unnecessary for an isolated fixture.
func tunNFT(t *testing.T) string {
	t.Helper()
	b, err := exec.Command("nft", "list", "ruleset").CombinedOutput()
	if err != nil {
		t.Fatalf("namespace nftables snapshot: %v: %s", err, b)
	}
	return string(b)
}

func tunIP(t *testing.T, args ...string) string {
	t.Helper()
	b, err := exec.Command("ip", args...).CombinedOutput()
	if err != nil {
		t.Fatalf("ip %v: %v: %s", args, err, b)
	}
	return strings.TrimSpace(string(b))
}

func tunNetworkSnapshot(t *testing.T) []string {
	t.Helper()
	var result []string
	for _, family := range []string{"-4", "-6"} {
		result = append(result, tunIP(t, family, "route", "show", "table", "all"), tunIP(t, family, "rule", "show"))
	}
	interfaces, err := net.Interfaces()
	if err != nil {
		t.Fatal(err)
	}
	for _, iface := range interfaces {
		result = append(result, fmt.Sprintf("%s:%d:%s", iface.Name, iface.MTU, iface.Flags))
	}
	resolver, err := os.ReadFile("/etc/resolv.conf")
	if err != nil {
		t.Fatal(err)
	}
	return append(result, string(resolver))
}
