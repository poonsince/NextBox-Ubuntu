package core

import (
	"crypto/ecdh"
	"crypto/rand"
	"encoding/base64"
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

// Called only from the guarded child network namespace. WireGuard's wildcard
// UDP listener must never be exposed on the desktop's actual interfaces.
func wireGuardNamespaceTraffic(t *testing.T, bin string) {
	serverKey, err := ecdh.X25519().GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	clientKey, err := ecdh.X25519().GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	encode := base64.StdEncoding.EncodeToString
	port := protocolPort(t, true)
	serverAPI := protocolAPI(t)
	want := "nextbox-wireguard:" + RandomSecret()
	var hits atomic.Int64
	target := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { hits.Add(1); fmt.Fprint(w, want) }))
	defer target.Close()
	server := protocolStart(t, bin, map[string]any{
		"log":          map[string]any{"level": "error"},
		"endpoints":    []any{map[string]any{"type": "wireguard", "tag": "wg-server", "system": false, "address": []string{"10.90.0.1/32"}, "private_key": encode(serverKey.Bytes()), "listen_port": port, "peers": []any{map[string]any{"public_key": encode(clientKey.PublicKey().Bytes()), "allowed_ips": []string{"10.90.0.2/32"}}}}},
		"outbounds":    []any{map[string]any{"type": "direct", "tag": "direct"}},
		"route":        map[string]any{"rules": []any{map[string]any{"ip_cidr": []string{"203.0.113.80/32"}, "action": "route", "outbound": "direct", "override_address": "127.0.0.1", "override_port": target.Listener.Addr().(*net.TCPAddr).Port}, map[string]any{"action": "reject"}}},
		"experimental": map[string]any{"clash_api": map[string]any{"external_controller": serverAPI.Addr, "secret": serverAPI.Secret}},
	}, serverAPI)
	// Keep the local WireGuard transport on loopback. BuildTest enables
	// auto_detect_interface, while this namespace has a dummy default uplink.
	node := store.Profile{ID: 1, Type: "wireguard", Outbound: map[string]any{"type": "wireguard", "server": "127.0.0.1", "server_port": port, "bind_interface": "lo", "local_address": []string{"10.90.0.2/32"}, "private_key": encode(clientKey.Bytes()), "peer_public_key": encode(serverKey.PublicKey().Bytes()), "mtu": 1408}}
	s := store.DefaultSettings()
	s.DirectDNS = "udp://127.0.0.1:1"
	api := protocolAPI(t)
	mixed := protocolPort(t, false)
	cfg, err := config.BuildTest(s, []store.Profile{node}, nil, nil, api.Addr, api.Secret, mixed)
	if err != nil {
		t.Fatal(err)
	}
	cfg["log"] = map[string]any{"level": "error"}
	client := protocolStart(t, bin, cfg, api)
	proxy := &url.URL{Scheme: "http", Host: "127.0.0.1:" + strconv.Itoa(mixed), User: url.UserPassword(config.TestUser(node.ID), api.Secret)}
	fetch := func() (string, error) {
		transport := &http.Transport{Proxy: http.ProxyURL(proxy), DisableKeepAlives: true}
		defer transport.CloseIdleConnections()
		c := &http.Client{Transport: transport, Timeout: 2 * time.Second}
		r, err := c.Get("http://203.0.113.80/wireguard")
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
	if body, err := fetch(); err != nil || body != want {
		t.Fatalf("WireGuard traffic failed: %v\nclient: %s\nserver: %s", err, client.Tail(), server.Tail())
	}
	if hits.Load() != 1 {
		t.Fatal("expected exactly one WireGuard request")
	}
	client.Stop()
	s.RouteMode = "global"
	s.MixedPort = mixed
	cfg, err = config.Build(config.Input{Settings: s, Node: &node, ClashAPI: api.Addr, Secret: api.Secret, SkipMissingRuleSets: true})
	if err != nil {
		t.Fatal(err)
	}
	client = protocolStart(t, bin, cfg, api)
	proxy.User = nil // The main mixed listener uses the ordinary GUI path.
	if body, err := fetch(); err != nil || body != want {
		t.Fatalf("main WireGuard traffic: %v", err)
	}
	if hits.Load() != 2 {
		t.Fatal("expected main and latency requests through peer")
	}
	server.Stop()
	if _, err := fetch(); err == nil {
		t.Fatal("WireGuard request succeeded after server stopped")
	}
	if hits.Load() != 2 {
		t.Fatal("WireGuard traffic bypassed the stopped peer")
	}
	t.Log("legacy profile through actual WireGuard endpoint: exact body and stopped-peer negative control passed")
}
