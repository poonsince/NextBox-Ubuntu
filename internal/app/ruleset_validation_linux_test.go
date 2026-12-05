package app

import (
	"bytes"
	"context"
	"crypto/sha256"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"nextbox/internal/config"
	"nextbox/internal/core"
	"nextbox/internal/ruleset"
	"nextbox/internal/store"
)

func ruleSetValidationApp(t *testing.T) *App {
	t.Helper()
	base, err := filepath.Abs("../../build/bin")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(base, "core", "sing-box")); err != nil {
		t.Fatal("required pinned core is unavailable: ", err)
	}
	t.Setenv("XDG_DATA_HOME", t.TempDir())
	a := NewApp()
	a.baseDir, a.ctx = base, context.Background()
	return a
}

// The HTTP source and application resource update are real; only a final route
// translates the two documentation addresses to a local response fixture.
func TestRuleSetURLFormatsUpdateTrafficAndPreserveOnFailure(t *testing.T) {
	for _, format := range []string{"srs", "source-json", "clash", "plain"} {
		t.Run(format, func(t *testing.T) {
			a := ruleSetValidationApp(t)
			var err error
			a.store, err = store.Open(t.TempDir())
			if err != nil {
				t.Fatal(err)
			}
			defer a.store.Flush()
			var mu sync.Mutex
			status, body := http.StatusOK, ruleSetValidationBody(t, a, format, "203.0.113.80/32")
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				mu.Lock()
				defer mu.Unlock()
				w.WriteHeader(status)
				w.Write(body)
			}))
			defer server.Close()
			s := store.DefaultSettings()
			s.RouteMode, s.BlockAds, s.Scenes = "rule", false, nil
			s.DirectDNS, s.RemoteDNS = "udp://127.0.0.1:1", "udp://127.0.0.1:1"
			s.Rules = []store.Rule{{Kind: store.KindSet, Name: "fixture", Target: store.TargetBlock,
				Items: []store.RuleItem{{Kind: store.KindURL, Values: []string{server.URL}}}}}
			if err := a.store.SaveSettings(s); err != nil {
				t.Fatal(err)
			}
			if err := a.CheckRuleSetURL("  " + server.URL + "  "); err != nil {
				t.Fatal(err)
			}
			dest := filepath.Join(a.ruleSetDir(), config.URLRuleSetTag(server.URL)+".srs")
			initial := ruleSetValidationRead(t, dest)
			if !bytes.HasPrefix(initial, []byte("SRS")) {
				t.Fatal("download was not stored as a binary rule-set")
			}
			if err := ruleset.Install(config.ForeignSites, filepath.Join(a.ruleSetDir(), config.ForeignSites+".srs")); err != nil {
				t.Fatal(err)
			}
			ruleSetValidationTraffic(t, a, s, "203.0.113.80", "203.0.113.81")
			updatedBody := ruleSetValidationBody(t, a, format, "203.0.113.81/32")
			mu.Lock()
			body = updatedBody
			mu.Unlock()
			if _, err := a.UpdateRuleSets(); err != nil {
				t.Fatal(err)
			}
			updated := ruleSetValidationRead(t, dest)
			if bytes.Equal(initial, updated) {
				t.Fatal("updated content kept the old binary resource")
			}
			ruleSetValidationTraffic(t, a, s, "203.0.113.81", "203.0.113.80")
			for _, failure := range []struct {
				name   string
				status int
				body   string
			}{
				{"http-503", http.StatusServiceUnavailable, "unavailable"},
				{"html", http.StatusOK, "<!DOCTYPE html><html>not a rule-set</html>"},
				{"invalid-source", http.StatusOK, `{"version":2,"rules":[{"invalid_field":true}]}`},
				{"corrupt-srs", http.StatusOK, "SRS\x03corrupt"},
			} {
				t.Run(failure.name, func(t *testing.T) {
					mu.Lock()
					status, body = failure.status, []byte(failure.body)
					mu.Unlock()
					if _, err := a.UpdateRuleSets(); err == nil {
						t.Fatal("failed update was reported as successful")
					}
					if !bytes.Equal(updated, ruleSetValidationRead(t, dest)) {
						t.Fatal("failed update replaced the usable resource")
					}
					for _, suffix := range []string{".src", ".compiled", ".src.download"} {
						if _, err := os.Stat(dest + suffix); !os.IsNotExist(err) {
							t.Fatalf("temporary download remained: %s (%v)", suffix, err)
						}
					}
				})
			}
			// A failed replacement must leave a resource the actual core can load,
			// with the updated match rather than merely the same bytes on disk.
			ruleSetValidationTraffic(t, a, s, "203.0.113.81", "203.0.113.80")
			t.Logf("initial sha256=%x updated sha256=%x; failures retained updated traffic", sha256.Sum256(initial), sha256.Sum256(updated))
		})
	}
}

func ruleSetValidationBody(t *testing.T, a *App, format, cidr string) []byte {
	t.Helper()
	source := []byte(fmt.Sprintf(`{"version":2,"rules":[{"ip_cidr":[%q]}]}`, cidr))
	switch format {
	case "srs":
		dir := t.TempDir()
		path := filepath.Join(dir, "source.json")
		if err := os.WriteFile(path, source, 0600); err != nil {
			t.Fatal(err)
		}
		if err := compileRuleSet(a.ctx, a.corePath(), path, filepath.Join(dir, "source.srs")); err != nil {
			t.Fatal(err)
		}
		return ruleSetValidationRead(t, filepath.Join(dir, "source.srs"))
	case "source-json":
		return source
	case "clash":
		return []byte("payload:\n  - IP-CIDR," + cidr + ",no-resolve\n")
	case "plain":
		return []byte("# fixture CIDR\n" + cidr + "\n")
	default:
		t.Fatal("unknown rule-set fixture format")
		return nil
	}
}

func ruleSetValidationRead(t *testing.T, path string) []byte {
	t.Helper()
	body, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return body
}

func ruleSetValidationTraffic(t *testing.T, a *App, s store.Settings, blocked, allowed string) {
	t.Helper()
	want := "nextbox-ruleset:" + core.RandomSecret()
	var hits atomic.Int64
	target := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		hits.Add(1)
		fmt.Fprint(w, want)
	}))
	defer target.Close()
	var err error
	s.MixedPort, err = core.FreePort()
	if err != nil {
		t.Fatal(err)
	}
	apiPort, err := core.FreePort()
	if err != nil {
		t.Fatal(err)
	}
	api := core.NewAPI("127.0.0.1:"+strconv.Itoa(apiPort), core.RandomSecret())
	node := &store.Profile{ID: 1, Name: "unused", Type: "socks", Outbound: map[string]any{"type": "socks", "server": "127.0.0.1", "server_port": 1}}
	cfg, err := config.Build(config.Input{Settings: s, Node: node, ClashAPI: api.Addr, Secret: api.Secret, RuleSetDir: a.ruleSetDir()})
	if err != nil {
		t.Fatal(err)
	}
	route := cfg["route"].(map[string]any)
	route["rules"] = append(route["rules"].([]any), map[string]any{
		"ip_cidr": []string{"203.0.113.80/32", "203.0.113.81/32"}, "action": "route", "outbound": config.TagDirect,
		"override_address": "127.0.0.1", "override_port": target.Listener.Addr().(*net.TCPAddr).Port,
	}, map[string]any{"action": "reject"})
	proc, err := core.Start(context.Background(), a.corePath(), t.TempDir(), cfg, api, core.Options{})
	if err != nil {
		t.Fatal(err)
	}
	defer proc.Stop()
	transport := &http.Transport{Proxy: http.ProxyURL(&url.URL{Scheme: "http", Host: "127.0.0.1:" + strconv.Itoa(s.MixedPort)}), DisableKeepAlives: true}
	defer transport.CloseIdleConnections()
	client := &http.Client{Transport: transport, Timeout: 2 * time.Second}
	response, err := client.Get("http://" + blocked + "/ruleset")
	if err == nil {
		io.Copy(io.Discard, response.Body)
		response.Body.Close()
		if response.StatusCode == http.StatusOK {
			t.Fatal("rule-set matched address reached the target")
		}
	}
	if hits.Load() != 0 {
		t.Fatal("blocked request reached the local target")
	}
	response, err = client.Get("http://" + allowed + "/ruleset")
	if err != nil {
		t.Fatalf("nonmatching address did not reach fallback: %v\n%s", err, proc.Tail())
	}
	body, err := io.ReadAll(response.Body)
	response.Body.Close()
	if err != nil || response.StatusCode != http.StatusOK || string(body) != want || hits.Load() != 1 {
		t.Fatalf("fallback response mismatch: status=%d body=%q hits=%d error=%v", response.StatusCode, body, hits.Load(), err)
	}
	proc.Stop()
	if err := proc.ExitErr(); err != nil {
		t.Fatal("core did not stop normally: ", err)
	}
}

func TestRuleSetURLRejectsCorruptBinaryWithoutReplacing(t *testing.T) {
	a := ruleSetValidationApp(t)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Write([]byte("SRS\x03corrupt binary rule-set"))
	}))
	defer server.Close()
	if err := os.MkdirAll(a.ruleSetDir(), 0700); err != nil {
		t.Fatal(err)
	}
	dest := filepath.Join(a.ruleSetDir(), config.URLRuleSetTag(server.URL)+".srs")
	source := filepath.Join(t.TempDir(), "source.json")
	if err := os.WriteFile(source, []byte(`{"version":2,"rules":[{"ip_cidr":["203.0.113.80/32"]}]}`), 0600); err != nil {
		t.Fatal(err)
	}
	if err := compileRuleSet(a.ctx, a.corePath(), source, dest); err != nil {
		t.Fatal(err)
	}
	before, err := os.ReadFile(dest)
	if err != nil {
		t.Fatal(err)
	}
	if err := a.CheckRuleSetURL(server.URL); err == nil {
		t.Fatal("corrupt SRS download was accepted")
	}
	after, err := os.ReadFile(dest)
	if err != nil || !bytes.Equal(before, after) {
		t.Fatal("failed download replaced the previous usable rule-set")
	}
}

func TestRuleSetURLRejectsInvalidStructuredContent(t *testing.T) {
	a := ruleSetValidationApp(t)
	for _, body := range []string{
		"<!DOCTYPE html><html><body>service unavailable</body></html>",
		`{"version":2,"rules":[{"invalid_field":true}]}`,
	} {
		t.Run(body[:10], func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				w.Write([]byte(body))
			}))
			defer server.Close()
			if err := a.CheckRuleSetURL(server.URL); err == nil {
				t.Fatal("HTML or invalid source JSON was accepted as a plain domain list")
			}
		})
	}
}
