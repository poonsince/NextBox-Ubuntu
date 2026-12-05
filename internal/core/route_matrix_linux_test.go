package core

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"sync/atomic"
	"testing"
	"time"

	"nextbox/internal/config"
	"nextbox/internal/store"
)

// Ignoring rule mode, applying rules in global/direct mode, or changing the
// generated final outbound must change the real response body in this matrix.
func TestRoutingModesLocalTraffic(t *testing.T) {
	fixture := newRouteMatrixFixture(t)
	for _, variant := range []struct {
		mode         string
		custom, deny string
		fallback     string
	}{
		{"rule", "policy", "", "proxy"},
		{"global", "proxy", "proxy", "proxy"},
		{"direct", "direct", "direct", "direct"},
	} {
		t.Run(variant.mode, func(t *testing.T) {
			s := fixture.settings()
			s.RouteMode = variant.mode
			s.Rules = []store.Rule{
				{Kind: "domain", Values: []string{"custom.route.fixture.test"}, Target: store.PolicyTarget(91)},
				{Kind: "domain", Values: []string{"denied.route.fixture.test"}, Target: store.TargetBlock},
			}
			proc, proxy := fixture.start(t, s)
			fixture.fetch(t, proc, proxy, "custom.route.fixture.test", variant.custom)
			fixture.fetch(t, proc, proxy, "denied.route.fixture.test", variant.deny)
			fixture.fetch(t, proc, proxy, "fallback.route.fixture.test", variant.fallback)
			subscriptionDNSStop(t, proc)
			t.Log("custom policy, reject rule and unmatched fallback carried the expected real outlet bytes")
		})
	}
}

// The same domain matches both rules. Reordering must change the outlet or
// reject the connection; generated JSON shape alone cannot satisfy the test.
func TestRoutingRuleOrderLocalTraffic(t *testing.T) {
	fixture := newRouteMatrixFixture(t)
	for _, variant := range []struct {
		name, first, second, want string
	}{
		{"direct-before-proxy", store.TargetDirect, store.TargetProxy, "direct"},
		{"proxy-before-direct", store.TargetProxy, store.TargetDirect, "proxy"},
		{"block-before-proxy", store.TargetBlock, store.TargetProxy, ""},
		{"proxy-before-block", store.TargetProxy, store.TargetBlock, "proxy"},
	} {
		t.Run(variant.name, func(t *testing.T) {
			s := fixture.settings()
			s.Rules = []store.Rule{
				{Kind: "domain", Values: []string{"order.route.fixture.test"}, Target: variant.first},
				{Kind: "domain", Values: []string{"order.route.fixture.test"}, Target: variant.second},
			}
			proc, proxy := fixture.start(t, s)
			fixture.fetch(t, proc, proxy, "order.route.fixture.test", variant.want)
			subscriptionDNSStop(t, proc)
			t.Log("first overlapping custom rule determined the actual response or rejection")
		})
	}
}

// Removing the ad entry in any mode must allow the same resolvable domain and
// increment an outlet counter. Each mode also has its own ads-off control.
func TestRoutingAdsAllModesLocalTraffic(t *testing.T) {
	fixture := newRouteMatrixFixture(t)
	for _, mode := range []string{"rule", "global", "direct"} {
		t.Run(mode, func(t *testing.T) {
			for _, enabled := range []bool{true, false} {
				s := fixture.settings()
				s.RouteMode, s.BlockAds = mode, enabled
				proc, proxy := fixture.start(t, s)
				want := "proxy"
				if mode == "direct" {
					want = "direct"
				}
				fixture.fetch(t, proc, proxy, "fallback.route.fixture.test", want)
				if enabled {
					want = ""
				}
				fixture.fetch(t, proc, proxy, "advert.route.fixture.test", want)
				subscriptionDNSStop(t, proc)
			}
			t.Log("compiled ad rule rejected the domain with zero outlet requests; ads-off and unrelated-domain controls succeeded")
		})
	}
}

// Disabling the scene must restore the selected node; changing its target to
// a policy must return that policy node's distinct body, not the main node's.
func TestRoutingScenesLocalTraffic(t *testing.T) {
	fixture := newRouteMatrixFixture(t)
	for _, variant := range []struct {
		name, target, want string
		enabled            bool
	}{
		{"enabled", store.TargetDirect, "direct", true},
		{"disabled", store.TargetDirect, "proxy", false},
		{"policy-target", store.PolicyTarget(91), "policy", true},
	} {
		t.Run(variant.name, func(t *testing.T) {
			s := fixture.settings()
			s.Scenes = []store.Scene{{ID: "ai", Enabled: variant.enabled, Target: variant.target}}
			s.Rules = []store.Rule{{Kind: store.KindScene, Values: []string{"ai"}}}
			proc, proxy := fixture.start(t, s)
			fixture.fetch(t, proc, proxy, "scene.route.fixture.test", variant.want)
			fixture.fetch(t, proc, proxy, "fallback.route.fixture.test", "proxy")
			subscriptionDNSStop(t, proc)
			t.Log("compiled scene domain and unrelated control returned the expected real outlets")
		})
	}
}

type routeMatrixTarget struct {
	body string
	port int
	hits atomic.Int64
}

type routeMatrixFixture struct {
	bin, rules, dns string
	node, policy    store.Profile
	targets         map[string]*routeMatrixTarget
}

func newRouteMatrixFixture(t *testing.T) *routeMatrixFixture {
	t.Helper()
	f := &routeMatrixFixture{bin: dnsTransportCore(t), rules: t.TempDir(), targets: map[string]*routeMatrixTarget{}}
	for _, name := range []string{"direct", "proxy", "policy"} {
		target := &routeMatrixTarget{body: "nextbox-route-" + name + ":" + RandomSecret()}
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			target.hits.Add(1)
			fmt.Fprint(w, target.body)
		}))
		t.Cleanup(server.Close)
		target.port = server.Listener.Addr().(*net.TCPAddr).Port
		f.targets[name] = target
	}
	records := map[string][4]byte{}
	for _, host := range []string{"custom", "denied", "fallback", "order", "advert", "scene"} {
		records[host+".route.fixture.test"] = [4]byte{127, 0, 0, 1}
	}
	f.dns = subscriptionDNSFixture(t, records).address
	f.node = f.nodeFixture(t, 1, "proxy")
	f.policy = f.nodeFixture(t, 2, "policy")
	for name, host := range map[string]string{
		"geosite-category-ads-all": "advert.route.fixture.test",
		"geosite-category-ai-!cn":  "scene.route.fixture.test",
	} {
		source := filepath.Join(f.rules, name+".json")
		body, err := json.Marshal(map[string]any{"version": 2, "rules": []any{map[string]any{"domain": []string{host}}}})
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(source, body, 0600); err != nil {
			t.Fatal(err)
		}
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		output, err := exec.CommandContext(ctx, f.bin, "rule-set", "compile", "--output", filepath.Join(f.rules, name+".srs"), source).CombinedOutput()
		cancel()
		if err != nil {
			t.Fatalf("compile local %s rule-set: %v\n%s", name, err, output)
		}
	}
	return f
}

func (f *routeMatrixFixture) nodeFixture(t *testing.T, id int64, name string) store.Profile {
	t.Helper()
	port, api := protocolPort(t, false), protocolAPI(t)
	protocolStart(t, f.bin, map[string]any{
		"log":       map[string]any{"level": "error"},
		"inbounds":  []any{map[string]any{"type": "socks", "listen": "127.0.0.1", "listen_port": port}},
		"outbounds": []any{map[string]any{"type": "direct", "tag": "fixture-direct"}},
		"route": map[string]any{"rules": []any{
			map[string]any{"domain_suffix": []string{"route.fixture.test"}, "action": "route", "outbound": "fixture-direct", "override_address": "127.0.0.1", "override_port": f.targets[name].port},
			map[string]any{"action": "reject"},
		}},
		"experimental": map[string]any{"clash_api": map[string]any{"external_controller": api.Addr, "secret": api.Secret}},
	}, api)
	return store.Profile{ID: id, Name: "fixture-" + name, Type: "socks", Outbound: map[string]any{"type": "socks", "server": "127.0.0.1", "server_port": port}}
}

func (f *routeMatrixFixture) settings() store.Settings {
	s := dnsTransportSettings()
	s.RouteMode, s.DirectDNS, s.RemoteDNS = "rule", f.dns, f.dns
	return s
}

func (f *routeMatrixFixture) start(t *testing.T, s store.Settings) (*Process, *url.URL) {
	t.Helper()
	s.MixedPort = protocolPort(t, false)
	api := protocolAPI(t)
	cfg, err := config.Build(config.Input{
		Settings: s, Node: &f.node, RuleSetDir: f.rules, ClashAPI: api.Addr, Secret: api.Secret,
		Policies: []config.PolicyInput{{Policy: store.Policy{ID: 91, Name: "fixture-policy", Mode: store.PolicySelect, Selected: f.policy.ID}, Members: []store.Profile{f.policy}}},
	})
	if err != nil {
		t.Fatal(err)
	}
	// No post-build route, DNS, outbound, or final override is installed. Direct
	// DNS resolves only the test names to the actual direct loopback target;
	// SOCKS fixture servers alone map those names to their other local targets.
	return protocolStart(t, f.bin, cfg, api), &url.URL{Scheme: "http", Host: net.JoinHostPort("127.0.0.1", strconv.Itoa(s.MixedPort))}
}

func (f *routeMatrixFixture) fetch(t *testing.T, proc *Process, proxy *url.URL, host, want string) {
	t.Helper()
	before := map[string]int64{}
	for name, target := range f.targets {
		before[name] = target.hits.Load()
	}
	transport := &http.Transport{Proxy: http.ProxyURL(proxy), DisableKeepAlives: true}
	defer transport.CloseIdleConnections()
	client := &http.Client{Transport: transport, Timeout: 2 * time.Second}
	response, err := client.Get("http://" + net.JoinHostPort(host, strconv.Itoa(f.targets["direct"].port)) + "/route")
	status, body := 0, ""
	if err == nil {
		data, readErr := io.ReadAll(io.LimitReader(response.Body, 4096))
		response.Body.Close()
		status, body, err = response.StatusCode, string(data), readErr
	}
	if want != "" {
		if err != nil || status != http.StatusOK || body != f.targets[want].body {
			t.Fatalf("%s route: status=%d body=%q err=%v, want %s outlet\n%s", host, status, body, err, want, proc.Tail())
		}
	} else if err == nil && status == http.StatusOK {
		t.Fatalf("blocked domain reached an outlet: %s body=%q", host, body)
	}
	for name, target := range f.targets {
		wantHits := before[name]
		if name == want {
			wantHits++
		}
		if after := target.hits.Load(); after != wantHits {
			t.Fatalf("%s outlet requests=%d, want %d for %s (status=%d err=%v)\n%s", name, after, wantHits, host, status, err, proc.Tail())
		}
	}
	select {
	case <-proc.Done():
		t.Fatalf("core exited during routing request: %v", proc.ExitErr())
	default:
	}
}
