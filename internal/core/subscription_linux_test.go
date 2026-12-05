package core

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"nextbox/internal/clash"
	"nextbox/internal/config"
	"nextbox/internal/link"
	"nextbox/internal/store"
)

// This opt-in test never persists a subscription or logs node names, addresses,
// credentials, raw core output, or network errors. A public HTTPS 204 request
// goes through the app's generated mixed inbound and selected outbound.
func TestExternalSubscription(t *testing.T) {
	path := os.Getenv("NEXTBOX_TEST_SUBSCRIPTION")
	if path == "" {
		t.Skip("set NEXTBOX_TEST_SUBSCRIPTION to explicitly enable external network testing")
	}
	bin, _ := filepath.Abs("../../build/bin/core/sing-box")
	if _, err := os.Stat(bin); err != nil {
		t.Fatal("required core missing")
	}
	body, err := os.ReadFile(path)
	if err != nil {
		t.Fatal("cannot read subscription")
	}
	parsed, skipped, err := link.ParseContent(string(body))
	if err != nil || len(parsed) == 0 {
		t.Fatal("subscription has no parseable nodes")
	}
	t.Logf("imported=%d skipped=%d", len(parsed), len(skipped))
	if len(skipped) != 0 {
		t.Error("some subscription nodes were skipped")
	}
	extras, err := clash.Parse(string(body))
	if err != nil {
		t.Fatal("Clash extras conversion failed")
	}
	if extras != nil {
		t.Logf("groups=%d rules=%d converted=%d skipped_rules=%d dns_overrides=%d", len(extras.Groups), extras.RuleTotal, len(extras.Rules), len(extras.Skipped), len(extras.DNS))
	}
	nodes := make([]store.Profile, len(parsed))
	variants := make([]string, len(parsed))
	for i, n := range parsed {
		nodes[i] = store.Profile{ID: int64(i + 1), Name: fmt.Sprintf("test-%02d", i+1), Type: n.Type(), Outbound: n.Outbound}
		variants[i] = n.Type()
		if tls, ok := n.Outbound["tls"].(map[string]any); ok {
			if _, ok := tls["reality"]; ok {
				variants[i] += "/Reality"
			} else {
				variants[i] += "/TLS"
			}
		}
		if n.Outbound["flow"] == "xtls-rprx-vision" {
			variants[i] += "/Vision"
		}
		if tr, ok := n.Outbound["transport"].(map[string]any); ok && tr["type"] == "ws" {
			variants[i] += "/WebSocket"
		}
	}
	apiPort, err := FreePort()
	if err != nil {
		t.Fatal("cannot allocate API port")
	}
	mixedPort, err := FreePort()
	if err != nil {
		t.Fatal("cannot allocate mixed port")
	}
	s := store.DefaultSettings()
	s.RouteMode, s.MixedPort, s.SystemProxy, s.TunEnabled, s.LogLevel = "global", mixedPort, false, false, "error"
	api := NewAPI("127.0.0.1:"+strconv.Itoa(apiPort), RandomSecret())
	in := config.Input{Settings: s, Node: &nodes[0], Nodes: nodes, ClashAPI: api.Addr, Secret: api.Secret, RuleSetDir: t.TempDir()}
	cfg, err := config.Build(in)
	if err != nil {
		t.Fatal("application config generation failed")
	}
	encoded, err := json.Marshal(cfg)
	if err != nil {
		t.Fatal("config serialization failed")
	}
	cmd := exec.Command(bin, "check", "-c", "stdin")
	cmd.Stdin = bytes.NewReader(encoded)
	if err := cmd.Run(); err != nil {
		t.Fatal("core rejected generated subscription configuration")
	}
	t.Logf("config_valid=%d", len(nodes))
	var logMu sync.Mutex
	categories := map[string]bool{}
	p, err := Start(context.Background(), bin, t.TempDir(), cfg, api, Options{OnLog: func(line string) {
		logMu.Lock()
		defer logMu.Unlock()
		for _, kind := range []string{"timeout", "deadline exceeded", "bad handshake", "unexpected EOF", "connection reset", "certificate", "403", "502", "503", "HTTP/2", "HTTP/1.1", "no such host", "connection refused", "network is unreachable", "tls: first record", "websocket: close", "EOF"} {
			if strings.Contains(line, kind) {
				categories[kind] = true
			}
		}
	}})
	if err != nil {
		t.Fatal("subscription core failed readiness check")
	}
	defer p.Stop()
	tags := config.NodeTags(in.Switchable())
	success, attempted := 0, 0
	for i, n := range nodes {
		t.Run(fmt.Sprintf("node-%02d-%s", i+1, variants[i]), func(t *testing.T) {
			attempted++
			logMu.Lock()
			clear(categories)
			logMu.Unlock()
			if err := api.SelectProxy(context.Background(), config.TagProxy, tags[n.ID]); err != nil {
				t.Fatal("selector update failed")
			}
			selected, err := api.SelectedProxy(context.Background(), config.TagProxy)
			if err != nil || selected != tags[n.ID] {
				t.Fatal("selector state mismatch")
			}
			proxyURL := &url.URL{Scheme: "http", Host: "127.0.0.1:" + strconv.Itoa(mixedPort)}
			transport := &http.Transport{Proxy: http.ProxyURL(proxyURL), DisableKeepAlives: true}
			defer transport.CloseIdleConnections()
			client := &http.Client{Transport: transport, Timeout: 8 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
			start := time.Now()
			resp, err := client.Get(s.TestURL)
			if err != nil {
				logMu.Lock()
				for kind := range categories {
					t.Logf("core_error_category=%s", kind)
				}
				logMu.Unlock()
				// The API probe dials this node directly, without the main
				// inbound's DNS/routing path. It helps separate transport and
				// application-routing failures without disclosing endpoints.
				ms, probeErr := api.Delay(context.Background(), tags[n.ID], s.TestURL, 8000)
				t.Logf("direct_outbound_probe_ok=%t latency_ms=%d", probeErr == nil, ms)
				t.Fatal("HTTPS request failed (details withheld)")
			}
			defer resp.Body.Close()
			_, err = io.Copy(io.Discard, io.LimitReader(resp.Body, 4096))
			if err != nil || resp.StatusCode != http.StatusNoContent {
				t.Fatalf("unexpected HTTPS result: status=%d", resp.StatusCode)
			}
			success++
			t.Logf("HTTPS_204=true elapsed_ms=%d", time.Since(start).Milliseconds())
		})
	}
	t.Logf("connected=%d attempted=%d imported=%d", success, attempted, len(nodes))
	p.Stop()
	select {
	case <-p.Done():
	default:
		t.Error("temporary core did not stop")
	}
}
