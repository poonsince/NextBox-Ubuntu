package config

import (
	"crypto/ecdh"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"reflect"
	"strings"
	"testing"

	"nextbox/internal/store"
)

// Stored legacy WireGuard profiles must still produce a runnable main and
// latency configuration after the fixed core removed WireGuard outbounds.
func TestLegacyWireGuardAcceptedByPinnedCore(t *testing.T) {
	key, err := ecdh.X25519().GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	peer, err := ecdh.X25519().GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	node := store.Profile{ID: 1, Type: "wireguard", Outbound: map[string]any{
		"type": "wireguard", "server": "127.0.0.1", "server_port": 23456,
		"local_address":   []string{"10.90.0.2/32", "fd90::2/128"},
		"private_key":     base64.StdEncoding.EncodeToString(key.Bytes()),
		"peer_public_key": base64.StdEncoding.EncodeToString(peer.PublicKey().Bytes()),
		"reserved":        []int{1, 2, 3}, "mtu": 1408,
		"network": []string{"tcp", "udp"}, "peers": []any{},
	}}
	before, _ := json.Marshal(node.Outbound)
	s := store.DefaultSettings()
	s.RouteMode = "global"
	s.DirectDNS = "udp://127.0.0.1:1"
	for _, mode := range []string{"main", "latency"} {
		t.Run(mode, func(t *testing.T) {
			var cfg map[string]any
			var err error
			if mode == "main" {
				cfg, err = Build(Input{Settings: s, Node: &node, ClashAPI: "127.0.0.1:23457", Secret: "fixture-only", SkipMissingRuleSets: true})
			} else {
				cfg, err = BuildTest(s, []store.Profile{node}, nil, nil, "127.0.0.1:23457", "fixture-only", 23458)
			}
			if err != nil {
				t.Fatal(err)
			}
			check(t, singBox(t), cfg)
			after, _ := json.Marshal(node.Outbound)
			if !reflect.DeepEqual(before, after) {
				t.Fatal("configuration generation mutated stored profile")
			}
		})
	}
}

func TestWireGuardPeersAndChainConfiguration(t *testing.T) {
	key, err := ecdh.X25519().GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	peer, err := ecdh.X25519().GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	original := map[string]any{"type": "wireguard", "local_address": []string{"10.90.0.2/32"}, "private_key": base64.StdEncoding.EncodeToString(key.Bytes()), "peers": []any{map[string]any{"server": "peer.nextbox.test", "server_port": 23456, "public_key": base64.StdEncoding.EncodeToString(peer.PublicKey().Bytes()), "allowed_ips": []string{"0.0.0.0/0"}}}, "system_interface": false, "gso": true}
	original["server"] = "unused.nextbox.test"
	original["peer_public_key"] = ""
	original["pre_shared_key"] = ""
	before, _ := json.Marshal(original)
	wg := store.Profile{ID: 1, GroupID: 1, Type: "wireguard", Outbound: original}
	socks := store.Profile{ID: 2, Type: "socks", Outbound: map[string]any{"type": "socks", "server": "127.0.0.1", "server_port": 23459}}
	member := func(id int64) (store.Profile, bool) {
		if id == 1 {
			return wg, true
		}
		return socks, id == 2
	}
	s := store.DefaultSettings()
	s.RouteMode = "global"
	s.DirectDNS = "udp://127.0.0.1:1"
	for _, ids := range [][]int64{{1, 2}, {2, 1}} {
		node := store.Profile{ID: 3, Type: store.TypeChain, Chain: ids}
		cfg, err := Build(Input{Settings: s, Node: &node, Member: member, ClashAPI: "127.0.0.1:23457", Secret: "fixture-only", SkipMissingRuleSets: true})
		if err != nil {
			t.Fatal(err)
		}
		check(t, singBox(t), cfg)
	}
	after, _ := json.Marshal(original)
	if !reflect.DeepEqual(before, after) {
		t.Fatal("nested peer conversion mutated stored configuration")
	}
}

func TestWireGuardConflictingFormatsRejected(t *testing.T) {
	for _, ob := range []map[string]any{
		{"type": "wireguard", "local_address": []string{"10.0.0.1/32"}, "address": []string{"10.0.0.2/32"}},
		{"type": "wireguard", "peers": []any{map[string]any{"server": "old.example", "address": "new.example"}}},
	} {
		node := store.Profile{ID: 1, Type: "wireguard", Outbound: ob}
		if _, err := BuildTest(store.DefaultSettings(), []store.Profile{node}, nil, nil, "127.0.0.1:23457", "fixture-only", 23458); err == nil {
			t.Fatal("ambiguous WireGuard fields were silently discarded")
		}
	}
}

func TestWireGuardLegacyPeerPrecedence(t *testing.T) {
	for _, tc := range []struct {
		name  string
		peers any
		want  string
	}{
		{"empty", []any{}, "fallback.test"},
		{"null", nil, "fallback.test"},
		{"explicit", []any{map[string]any{"server": "chosen.test", "server_port": 2000, "public_key": "chosen-key", "allowed_ips": []string{"0.0.0.0/0"}}}, "chosen.test"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ob := map[string]any{"type": "wireguard", "tag": "test", "server": "fallback.test", "server_port": 1000, "peer_public_key": "fallback-key", "pre_shared_key": "", "reserved": []int{0, 0, 0}, "peers": tc.peers}
			before, _ := json.Marshal(ob)
			ep, err := wireGuardEndpoint(ob)
			if err != nil {
				t.Fatal(err)
			}
			peers := ep["peers"].([]any)
			if len(peers) != 1 || peers[0].(map[string]any)["address"] != tc.want {
				t.Fatalf("incorrect peer selection: %#v", peers)
			}
			for _, field := range []string{"server", "server_port", "peer_public_key", "pre_shared_key", "reserved"} {
				if _, exists := ep[field]; exists {
					t.Fatalf("obsolete endpoint field %s survived", field)
				}
			}
			after, _ := json.Marshal(ob)
			if !reflect.DeepEqual(before, after) {
				t.Fatal("modified stored peers")
			}
		})
	}
}

func TestWireGuardLegacyNetwork(t *testing.T) {
	for _, network := range []any{nil, []any{}, []any{"tcp", "udp"}, []string{"udp", "tcp"}} {
		ep, err := wireGuardEndpoint(map[string]any{"type": "wireguard", "network": network})
		if err != nil {
			t.Fatal(err)
		}
		if _, ok := ep["network"]; ok {
			t.Fatal("endpoint retained removed network field")
		}
	}
	// Older cores used this to restrict routed traffic. Until equivalent
	// constraints exist, fail explicitly instead of silently allowing both.
	for _, network := range []any{"tcp", "udp", []any{"tcp"}, []string{"udp"}} {
		if _, err := wireGuardEndpoint(map[string]any{"type": "wireguard", "network": network}); err == nil || !strings.Contains(err.Error(), "network constraint") {
			t.Fatalf("single-network constraint not explained: %v", err)
		}
	}
	for _, network := range []any{"", "icmp", 1, []any{"tcp", 1}} {
		if _, err := wireGuardEndpoint(map[string]any{"type": "wireguard", "network": network}); err == nil {
			t.Fatal("invalid network accepted")
		}
	}
}

// A policy restriction must never disappear in either runtime builder or when
// WireGuard is a chain hop. Conversion errors must leave stored JSON intact.
func TestWireGuardNetworkConstraintPreservedByBuilders(t *testing.T) {
	for _, network := range []string{"tcp", "udp"} {
		t.Run(network, func(t *testing.T) {
			wg := store.Profile{ID: 1, Type: "wireguard", Outbound: map[string]any{
				"type": "wireguard", "network": network, "server": "127.0.0.1", "server_port": 23456,
				"local_address": []string{"10.90.0.2/32"}, "private_key": "fixture-private", "peer_public_key": "fixture-public",
			}}
			socks := store.Profile{ID: 2, Type: "socks", Outbound: map[string]any{"type": "socks", "server": "127.0.0.1", "server_port": 23459}}
			member := func(id int64) (store.Profile, bool) {
				if id == wg.ID {
					return wg, true
				}
				return socks, id == socks.ID
			}
			before, err := json.Marshal(wg.Outbound)
			if err != nil {
				t.Fatal(err)
			}
			s := store.DefaultSettings()
			s.RouteMode = "global"
			for _, selected := range []store.Profile{wg,
				{ID: 3, Type: store.TypeChain, Chain: []int64{1, 2}},
				{ID: 4, Type: store.TypeChain, Chain: []int64{2, 1}},
			} {
				for _, mode := range []string{"main", "latency"} {
					var err error
					if mode == "main" {
						_, err = Build(Input{Settings: s, Node: &selected, Member: member, ClashAPI: "127.0.0.1:23457", Secret: "fixture-only", SkipMissingRuleSets: true})
					} else {
						_, err = BuildTest(s, []store.Profile{selected}, member, nil, "127.0.0.1:23457", "fixture-only", 23458)
					}
					if err == nil || !strings.Contains(err.Error(), "network constraint") {
						t.Fatalf("%s node %d silently relaxed %s restriction: %v", mode, selected.ID, network, err)
					}
				}
			}
			after, err := json.Marshal(wg.Outbound)
			if err != nil {
				t.Fatal(err)
			}
			if !reflect.DeepEqual(before, after) {
				t.Fatal("failed conversion mutated the stored network restriction")
			}
		})
	}
}
