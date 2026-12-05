package service

import (
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"

	"nextbox/internal/config"
	"nextbox/internal/store"
)

func TestLinuxSanitizeGeneratedConfig(t *testing.T) {
	for _, tun := range []bool{false, true} {
		s := store.DefaultSettings()
		s.RouteMode, s.Scenes, s.TunEnabled = "rule", nil, tun
		s.Rules = []store.Rule{{Kind: "process", Values: []string{"/usr/bin/curl"}, Target: store.TargetDirect}}
		s.DNSOverrides = []store.DNSOverride{{Domains: []string{"nas.home.arpa"}, IPs: []string{"192.0.2.4", "2001:db8::4"}}}
		node := store.Profile{ID: 1, Outbound: map[string]any{"type": "socks", "server": "127.0.0.1", "server_port": 1080}}
		cfg, err := config.Build(config.Input{Settings: s, Node: &node, ClashAPI: "127.0.0.1:23456", Secret: "fixture-secret"})
		if err != nil {
			t.Fatal(err)
		}
		// The service receives JSON, including float64 ports and []any hosts.
		b, err := json.Marshal(cfg)
		if err != nil {
			t.Fatal(err)
		}
		if err = json.Unmarshal(b, &cfg); err != nil {
			t.Fatal(err)
		}
		work := t.TempDir()
		if _, err = SanitizeLinux(cfg, work, t.TempDir()); err != nil {
			t.Fatalf("TUN=%v: %v", tun, err)
		}
		cache := cfg["experimental"].(map[string]any)["cache_file"].(map[string]any)
		if cache["path"] != filepath.Join(work, "cache.db") {
			t.Fatal("cache escaped the run directory")
		}
		b, _ = json.Marshal(cfg)
		for _, want := range []string{`"predefined":{"nas.home.arpa":["192.0.2.4","2001:db8::4"]}`, `/usr/bin/curl`} {
			if !strings.Contains(string(b), want) {
				t.Fatalf("sanitizer lost generated setting %s", want)
			}
		}
		if tun && !strings.Contains(string(b), `"interface_name":"nextbox0"`) {
			t.Fatal("TUN configuration lost")
		}
	}
}

func TestLinuxRejectsUnsafePathsAndPorts(t *testing.T) {
	for name, mutate := range map[string]func(map[string]any){
		"cache traversal": func(c map[string]any) {
			c["experimental"].(map[string]any)["cache_file"] = map[string]any{"path": "../cache.db"}
		},
		"cache absolute": func(c map[string]any) {
			c["experimental"].(map[string]any)["cache_file"] = map[string]any{"path": "/etc/shadow"}
		},
		"log output": func(c map[string]any) { c["log"] = map[string]any{"output": "/etc/shadow"} },
		"rules traversal": func(c map[string]any) {
			c["route"].(map[string]any)["rule_set"] = []any{map[string]any{"type": "local", "path": "../../private.srs"}}
		},
		"fractional port": func(c map[string]any) { c["inbounds"] = []any{map[string]any{"type": "mixed", "listen_port": 1024.5}} },
	} {
		t.Run(name, func(t *testing.T) {
			c := linuxFixture()
			mutate(c)
			if _, err := SanitizeLinux(c, t.TempDir(), t.TempDir()); err == nil {
				t.Fatal("unsafe configuration accepted")
			}
		})
	}
}

func TestLinuxRedactsCredentialCollections(t *testing.T) {
	for _, field := range []string{"password", "secret", "private_key", "pre_shared_key", "token", "uuid", "username"} {
		t.Run(field, func(t *testing.T) {
			for _, value := range []any{"credential-unique", []any{"credential-unique"}} {
				redact := secretRedactor(map[string]any{"outbounds": []any{map[string]any{field: value}}})
				if got := redact("error: credential-unique"); got != "error: [redacted]" {
					t.Fatalf("credential exposed: %q", got)
				}
			}
		})
	}
}

func TestLinuxRedactsOverlappingCredentials(t *testing.T) {
	for i := 0; i < 100; i++ {
		redact := secretRedactor(map[string]any{"password": "shared-prefix", "secret": "shared-prefix-sensitive-suffix"})
		if got := redact("shared-prefix-sensitive-suffix"); got != "[redacted]" {
			t.Fatalf("partial credential exposed: %q", got)
		}
	}
}

func TestLinuxRuleResourceRewritesWithoutReadingSource(t *testing.T) {
	cfg := linuxFixture()
	cfg["route"].(map[string]any)["rule_set"] = []any{map[string]any{"type": "local", "path": "/unreadable/user/config/geosite-cn.srs"}}
	sets := t.TempDir()
	names, err := SanitizeLinux(cfg, t.TempDir(), sets)
	if err != nil {
		t.Fatal(err)
	}
	if len(names) != 1 || names[0] != "geosite-cn.srs" {
		t.Fatalf("unexpected resources: %v", names)
	}
	path := cfg["route"].(map[string]any)["rule_set"].([]any)[0].(map[string]any)["path"]
	if path != filepath.Join(sets, "geosite-cn.srs") {
		t.Fatal("rule resource escaped the private directory")
	}
}
