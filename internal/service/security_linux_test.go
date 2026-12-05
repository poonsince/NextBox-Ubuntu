package service

import (
	"encoding/json"
	"testing"
)

func linuxFixture() map[string]any {
	var c map[string]any
	json.Unmarshal([]byte(`{"dns":{"servers":[{"type":"hosts","predefined":{"example.test":["192.0.2.4"]}}]},"inbounds":[{"type":"tun","interface_name":"nextbox0","auto_route":true}],"outbounds":[{"type":"direct"}],"route":{"rules":[{"process_path":["/usr/bin/curl"],"outbound":"direct"}]},"experimental":{"clash_api":{"external_controller":"127.0.0.1:23456","secret":"fixture-secret"}}}`), &c)
	return c
}
func TestLinuxInlineHostsAndProcessMatch(t *testing.T) {
	if _, err := SanitizeLinux(linuxFixture(), t.TempDir(), t.TempDir()); err != nil {
		t.Fatal(err)
	}
}
func TestLinuxServiceRejectsFileAndUntrustedAPI(t *testing.T) {
	for _, mutate := range []func(map[string]any){
		func(c map[string]any) {
			c["dns"].(map[string]any)["servers"].([]any)[0].(map[string]any)["path"] = []any{"/etc/shadow"}
		},
		func(c map[string]any) {
			c["experimental"].(map[string]any)["clash_api"].(map[string]any)["secret"] = ""
		},
		func(c map[string]any) {
			c["experimental"].(map[string]any)["clash_api"].(map[string]any)["external_controller"] = "127.0.0.1:22"
		},
		func(c map[string]any) {
			c["outbounds"] = []any{map[string]any{"type": "ssh", "private_key_path": "/root/.ssh/id_rsa"}}
		},
		func(c map[string]any) {
			c["outbounds"] = []any{map[string]any{"type": "direct", "netns": "/proc/1/ns/net"}}
		},
		func(c map[string]any) { c["services"] = []any{map[string]any{"type": "ssm-api"}} },
	} {
		c := linuxFixture()
		mutate(c)
		if _, err := SanitizeLinux(c, t.TempDir(), t.TempDir()); err == nil {
			t.Fatal("unsafe configuration accepted")
		}
	}
}
func TestServiceOwnerCannotBeTakenOver(t *testing.T) {
	o := linuxOwner{UID: 1000, Session: "one", Bus: ":1.1"}
	for _, other := range []linuxOwner{{1001, "one", ":1.1"}, {1000, "two", ":1.1"}, {1000, "one", ":1.2"}} {
		if o.same(other) {
			t.Fatal("ownership bypass")
		}
	}
}
