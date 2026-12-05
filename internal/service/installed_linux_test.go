package service

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"reflect"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/godbus/dbus/v5"
	"nextbox/internal/config"
	"nextbox/internal/core"
	"nextbox/internal/store"
)

// Explicit local acceptance only: never runs on an ordinary go test. The
// installed root service runs the core, while this controller stays unprivileged.
// Route scope is restricted to documentation/FakeIP ranges and native DNS is
// disabled, so unrelated host traffic is not taken over by this fixture.
func TestInstalledServiceTUN(t *testing.T) {
	if os.Getenv("NEXTBOX_TEST_INSTALLED_SERVICE") != "1" {
		t.Skip("opt in on an idle, authorized X11 installation")
	}
	if os.Geteuid() == 0 {
		t.Fatal("run the controller as an ordinary desktop user")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
	defer cancel()
	status, err := LinuxHello(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if !status.Authorized || status.Running || status.Busy {
		t.Fatal("requires authorized user and idle service")
	}
	if status.Protocol != LinuxProtocol || status.CoreHash != FileHash(LinuxCore) {
		t.Fatal("installed service/core mismatch")
	}
	if interfaces, err := net.Interfaces(); err != nil {
		t.Fatal(err)
	} else {
		for _, iface := range interfaces {
			if strings.HasPrefix(iface.Name, "tun") || iface.Name == "nextbox0" || strings.Contains(strings.ToLower(iface.Name), "v2ray") {
				t.Fatal("another TUN interface exists")
			}
		}
	}
	previousVersion := ClientVersion
	ClientVersion = status.Version
	defer func() { ClientVersion = previousVersion }()
	baseline := installedNetworkSnapshot(t)
	t.Cleanup(func() {
		if after := installedNetworkSnapshot(t); !reflect.DeepEqual(baseline, after) {
			t.Error("host routes/rules/resolver differ after cleanup")
		}
	})
	want := "nextbox-installed-service:" + core.RandomSecret()
	target := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { fmt.Fprint(w, want) }))
	defer target.Close()
	ruleBytes, err := os.ReadFile("../ruleset/data/geosite-cn.srs")
	if err != nil {
		t.Fatal(err)
	}
	resources := map[string][]byte{"fixture.srs": ruleBytes}
	for _, stack := range []string{"system", "gvisor", "mixed"} {
		t.Run(stack, func(t *testing.T) {
			port, err := core.FreePort()
			if err != nil {
				t.Fatal(err)
			}
			api := core.NewAPI("127.0.0.1:"+strconv.Itoa(port), core.RandomSecret())
			s := store.DefaultSettings()
			s.TunEnabled = true
			s.EnableIPv6 = true
			s.TunFakeIP = true
			s.TunStack = stack
			s.Scenes = nil
			s.Rules = []store.Rule{
				{Kind: "process", Values: []string{"curl"}, Target: store.TargetDirect},
				{Kind: "cidr", Values: []string{"203.0.113.81/32"}, Target: store.TargetBlock},
			}
			s.RouteMode = "rule"
			s.DirectDNS = "udp://127.0.0.1:1"
			s.RemoteDNS = s.DirectDNS
			s.MixedPort, err = core.FreePort()
			if err != nil {
				t.Fatal(err)
			}
			s.DNSOverrides = []store.DNSOverride{{Domains: []string{"fixed.nextbox.test"}, IPs: []string{"203.0.113.80", "2001:db8:2::80"}}}
			node := &store.Profile{ID: 1, Type: "socks", Outbound: map[string]any{"type": "socks", "server": "127.0.0.1", "server_port": 1}}
			cfg, err := config.Build(config.Input{Settings: s, Node: node, ClashAPI: api.Addr, Secret: api.Secret, RuleSetDir: t.TempDir(), SkipMissingRuleSets: true})
			if err != nil {
				t.Fatal(err)
			}
			tun := cfg["inbounds"].([]any)[1].(map[string]any)
			tun["dns_mode"] = "disabled"
			// Host acceptance uses only explicit test routes. Exercise nftables
			// auto_redirect separately in the no-uplink network namespace: it can
			// intercept background host connections despite this fixture's ranges.
			tun["auto_redirect"] = false
			tun["route_address"] = []string{"203.0.113.0/24", "2001:db8:2::/64", "198.18.0.0/15", "fc00::/18"}
			route := cfg["route"].(map[string]any)
			route["rule_set"] = []any{map[string]any{"type": "local", "tag": "fixture-set", "format": "binary", "path": "/unreadable/user/fixture.srs"}}
			translation := map[string]any{"action": "route", "outbound": config.TagDirect, "override_address": "127.0.0.1", "override_port": target.Listener.Addr().(*net.TCPAddr).Port}
			translation["ip_cidr"] = []string{"203.0.113.80/32", "2001:db8:2::80/128"}
			fakeTranslation := map[string]any{"domain": []string{"fake.nextbox.test"}, "action": "route", "outbound": config.TagDirect, "override_address": "127.0.0.1", "override_port": target.Listener.Addr().(*net.TCPAddr).Port}
			// Keep the builder's process matcher and outbound selector. Restrict
			// this probe to a documentation address and translate only after a
			// match, so disabling process discovery fails rather than going direct.
			processRules := 0
			for _, raw := range route["rules"].([]any) {
				rule, ok := raw.(map[string]any)
				if !ok || rule["process_name"] == nil {
					continue
				}
				rule["ip_cidr"] = []string{"203.0.113.81/32"}
				rule["override_address"] = "127.0.0.1"
				rule["override_port"] = target.Listener.Addr().(*net.TCPAddr).Port
				processRules++
			}
			if processRules != 1 {
				t.Fatal("expected the generated curl process rule")
			}
			fallback := map[string]any{"ip_cidr": []string{"203.0.113.82/32"}, "action": "route", "outbound": config.TagDirect, "override_address": "127.0.0.1", "override_port": target.Listener.Addr().(*net.TCPAddr).Port}
			route["rules"] = append([]any{translation, fakeTranslation, fallback}, route["rules"].([]any)...)
			bytes, err := json.Marshal(cfg)
			if err != nil {
				t.Fatal(err)
			}
			// Exercise the installed server's input checks before any valid start.
			for _, invalid := range []struct {
				name      string
				edit      func(map[string]any)
				resources map[string][]byte
				want      string
			}{
				{"command", func(c map[string]any) { c["command"] = "/bin/true" }, resources, "unsupported top-level field: command"},
				{"file", func(c map[string]any) { c["log"] = map[string]any{"output": "/tmp/nextbox-forbidden-output"} }, resources, "log file output rejected"},
				{"resource", func(c map[string]any) {}, map[string][]byte{"fixture.srs": ruleBytes, "../invalid.srs": {0}}, "invalid or excessive rule resources"},
			} {
				var c map[string]any
				if err := json.Unmarshal(bytes, &c); err != nil {
					t.Fatal(err)
				}
				invalid.edit(c)
				b, _ := json.Marshal(c)
				if remote, err := StartCore(ctx, b, invalid.resources, func(string) {}); err == nil {
					remote.Interrupt()
					t.Fatalf("accepted invalid %s request", invalid.name)
				} else if !strings.Contains(err.Error(), invalid.want) {
					t.Fatalf("unexpected rejection for %s: %v", invalid.name, err)
				}
			}
			var remote *Remote
			proc, err := core.Attach(ctx, api, core.Options{}, func(log func(string)) (core.Backend, error) {
				remote, err = StartCore(ctx, bytes, resources, log)
				return remote, err
			})
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(proc.Stop)
			if _, err := net.InterfaceByName("nextbox0"); err != nil {
				t.Fatal(err)
			}
			outside, err := exec.Command("ip", "-4", "route", "get", "192.0.2.1").CombinedOutput()
			if err != nil || strings.Contains(string(outside), "nextbox0") {
				t.Fatalf("out-of-scope route must bypass the fixture: %s (%v)", outside, err)
			}
			active, err := LinuxHello(ctx)
			if err != nil || !active.Running || active.Busy {
				t.Fatalf("owner state: %+v %v", active, err)
			}
			other, err := dbus.ConnectSystemBus()
			if err != nil {
				t.Fatal(err)
			}
			defer other.Close()
			obj := other.Object(BusName, BusPath)
			for _, call := range []struct {
				method string
				args   []any
				want   string
			}{
				{"Poll", []any{remote.generation, uint64(0)}, "core belongs to another controller"},
				{"StopCore", []any{remote.generation}, "core belongs to another controller"},
				{"StartCore", []any{ClientVersion, string(bytes), resources}, "TUN core is already owned by a controller"},
			} {
				if err := obj.CallWithContext(ctx, BusInterface+"."+call.method, 0, call.args...).Err; err == nil {
					t.Fatalf("second controller accepted %s", call.method)
				} else if !strings.Contains(err.Error(), call.want) {
					t.Fatalf("unexpected second-controller %s rejection: %v", call.method, err)
				}
			}
			fetch := func(address string) (string, error) {
				transport := &http.Transport{Proxy: nil, DisableKeepAlives: true}
				defer transport.CloseIdleConnections()
				client := &http.Client{Transport: transport, Timeout: 2 * time.Second}
				response, err := client.Get("http://" + net.JoinHostPort(address, "80") + "/service-fixture")
				if err != nil {
					return "", err
				}
				defer response.Body.Close()
				body, err := io.ReadAll(io.LimitReader(response.Body, 4096))
				return string(body), err
			}
			for _, address := range []string{"203.0.113.80", "2001:db8:2::80"} {
				if body, err := fetch(address); err != nil || body != want {
					t.Fatalf("TUN traffic: %v\n%s", err, proc.Tail())
				}
			}
			curl := exec.CommandContext(ctx, "curl", "--noproxy", "*", "--silent", "--show-error", "--fail", "--max-time", "2", "http://203.0.113.81/service-fixture")
			if body, err := curl.Output(); err != nil || string(body) != want {
				t.Fatalf("native curl process rule: %v\n%s", err, proc.Tail())
			}
			if _, err := fetch("203.0.113.81"); err == nil {
				t.Fatal("non-curl caller bypassed the following reject rule")
			}
			if body, err := fetch("203.0.113.82"); err != nil || body != want {
				t.Fatalf("nonmatching process did not reach fallback rule: %v\n%s", err, proc.Tail())
			}
			resolver := &net.Resolver{PreferGo: true, Dial: func(ctx context.Context, network, address string) (net.Conn, error) {
				return (&net.Dialer{}).DialContext(ctx, network, "203.0.113.53:53")
			}}
			for _, family := range []string{"ip4", "ip6"} {
				queryCtx, queryCancel := context.WithTimeout(ctx, 3*time.Second)
				fixed, err := resolver.LookupIP(queryCtx, family, "fixed.nextbox.test")
				queryCancel()
				fixedWant := "203.0.113.80"
				if family == "ip6" {
					fixedWant = "2001:db8:2::80"
				}
				if err != nil || len(fixed) != 1 || fixed[0].String() != fixedWant {
					t.Fatalf("fixed DNS %s: %v %v", family, fixed, err)
				}
				queryCtx, queryCancel = context.WithTimeout(ctx, 3*time.Second)
				fake, err := resolver.LookupIP(queryCtx, family, "fake.nextbox.test")
				queryCancel()
				cidrString := "198.18.0.0/15"
				if family == "ip6" {
					cidrString = "fc00::/18"
				}
				_, cidr, _ := net.ParseCIDR(cidrString)
				if err != nil || len(fake) != 1 || !cidr.Contains(fake[0]) {
					t.Fatalf("FakeIP %s: %v %v", family, fake, err)
				}
				if body, err := fetch(fake[0].String()); err != nil || body != want {
					t.Fatalf("FakeIP traffic: %v\n%s", err, proc.Tail())
				}
			}
			select {
			case <-proc.Done():
				t.Fatal("core exited before disconnect")
			default:
			}
			proc.Stop()
			select {
			case <-proc.Done():
				if err := proc.ExitErr(); err != nil {
					t.Fatal(err)
				}
			default:
				t.Fatal("core still running")
			}
			if _, err := net.InterfaceByName("nextbox0"); err == nil {
				t.Fatal("TUN interface survived stop")
			}
			if after := installedNetworkSnapshot(t); !reflect.DeepEqual(baseline, after) {
				t.Fatal("network state not restored")
			}
			final, err := LinuxHello(ctx)
			if err != nil || final.Running || final.Busy {
				t.Fatal("service did not return to idle")
			}
			t.Log("ordinary-user controller: real service TUN IPv4/IPv6, hosts/FakeIP, input rejection, other-controller rejection and normal cleanup passed")
		})
	}
}

func installedNetworkSnapshot(t *testing.T) []string {
	t.Helper()
	var result []string
	for _, family := range []string{"-4", "-6"} {
		for _, args := range [][]string{{family, "route", "show", "table", "all"}, {family, "rule", "show"}} {
			b, err := exec.Command("ip", args...).Output()
			if err != nil {
				t.Fatal(err)
			}
			result = append(result, string(b))
		}
	}
	b, err := os.ReadFile("/etc/resolv.conf")
	if err != nil {
		t.Fatal(err)
	}
	return append(result, string(b))
}
