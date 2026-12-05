package config

import (
	"nextbox/internal/store"
	"testing"
)

func TestLinuxTunUsesOwnedRoutingAndDNS(t *testing.T) {
	s := store.DefaultSettings()
	s.TunEnabled = true
	s.RouteMode = "direct"
	c, err := Build(Input{Settings: s, ClashAPI: "127.0.0.1:23456", Secret: "fixture-secret", RuleSetDir: t.TempDir(), SkipMissingRuleSets: true})
	if err != nil {
		t.Fatal(err)
	}
	tun := c["inbounds"].([]any)[1].(map[string]any)
	if tun["auto_redirect"] != true || tun["dns_mode"] != "hijack" || tun["interface_name"] != "nextbox0" {
		t.Fatalf("Linux TUN settings absent: %v", tun)
	}
	check(t, singBox(t), c)
}
