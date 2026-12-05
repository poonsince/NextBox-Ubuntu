package core

import (
	"context"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strconv"
	"sync/atomic"
	"testing"
	"time"

	"nextbox/internal/config"
	"nextbox/internal/store"
)

// Each hop may dial only the next hop's port. A reversed/shortened chain
// cannot reach the target, even when every relay is on the same loopback.
func chainNamespaceTraffic(t *testing.T, bin string) {
	for length := 2; length <= 8; length++ {
		t.Run(strconv.Itoa(length), func(t *testing.T) {
			var hits atomic.Int64
			want := "chain:" + RandomSecret()
			target := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				hits.Add(1)
				fmt.Fprint(w, want)
			}))
			defer target.Close()
			ports := make([]int, length)
			for i := range ports {
				ports[i] = protocolPort(t, false)
			}
			var relays []*Process
			var nodes []store.Profile
			var ids []int64
			for i, port := range ports {
				rule := map[string]any{"ip_cidr": []string{"203.0.113.80/32"}, "port": 80, "action": "route", "outbound": "direct", "override_address": "127.0.0.1", "override_port": target.Listener.Addr().(*net.TCPAddr).Port}
				if i+1 < length {
					rule = map[string]any{"ip_cidr": []string{"127.0.0.1/32"}, "port": ports[i+1], "action": "route", "outbound": "direct"}
				}
				api := protocolAPI(t)
				relays = append(relays, protocolStart(t, bin, map[string]any{
					"inbounds":     []any{map[string]any{"type": "socks", "listen": "127.0.0.1", "listen_port": port}},
					"outbounds":    []any{map[string]any{"type": "direct", "tag": "direct"}},
					"route":        map[string]any{"rules": []any{rule, map[string]any{"action": "reject"}}},
					"experimental": map[string]any{"clash_api": map[string]any{"external_controller": api.Addr, "secret": api.Secret}},
				}, api))
				id := int64(i + 1)
				ids = append(ids, id)
				nodes = append(nodes, store.Profile{ID: id, Type: "socks", Outbound: map[string]any{"type": "socks", "server": "127.0.0.1", "server_port": port, "bind_interface": "lo"}})
			}
			node := store.Profile{ID: 100, Type: store.TypeChain, Chain: ids}
			member := func(id int64) (store.Profile, bool) {
				if id < 1 || id > int64(len(nodes)) {
					return store.Profile{}, false
				}
				return nodes[id-1], true
			}
			s := store.DefaultSettings()
			s.RouteMode, s.MixedPort = "global", protocolPort(t, false)
			s.DirectDNS = "udp://127.0.0.1:1"
			api := protocolAPI(t)
			cfg, err := config.Build(config.Input{Settings: s, Node: &node, Member: member, ClashAPI: api.Addr, Secret: api.Secret, SkipMissingRuleSets: true})
			if err != nil {
				t.Fatal(err)
			}
			protocolStart(t, bin, cfg, api)
			proxy, _ := url.Parse("http://127.0.0.1:" + strconv.Itoa(s.MixedPort))
			transport := &http.Transport{Proxy: http.ProxyURL(proxy), DisableKeepAlives: true}
			defer transport.CloseIdleConnections()
			client := &http.Client{Transport: transport, Timeout: 2 * time.Second}
			fetch := func() (string, error) {
				r, err := client.Get("http://203.0.113.80/chain")
				if err != nil {
					return "", err
				}
				defer r.Body.Close()
				if r.StatusCode != http.StatusOK {
					return "", fmt.Errorf("HTTP %d", r.StatusCode)
				}
				b, err := io.ReadAll(io.LimitReader(r.Body, 4096))
				return string(b), err
			}
			if got, err := fetch(); err != nil || got != want {
				t.Fatalf("chain response: %q %v", got, err)
			}
			for i, relay := range relays {
				c, err := relay.API.Connections(context.Background())
				if err != nil || c.UploadTotal == 0 || c.DownloadTotal == 0 {
					t.Fatalf("no traffic at hop %d: %v", i+1, err)
				}
			}
			relays[length/2].Stop()
			if _, err := fetch(); err == nil {
				t.Fatal("request succeeded after an intermediate relay stopped")
			}
			if hits.Load() != 1 {
				t.Fatal("chain bypassed stopped relay")
			}
			t.Log("ordered hops, exact response and stopped-hop negative control passed")
		})
	}
}
