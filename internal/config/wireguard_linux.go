package config

import (
	"encoding/json"
	"fmt"
)

// The pinned Linux core accepts WireGuard endpoints. Stored profiles retain
// their original JSON; only the generated runtime configuration is converted.
func preparePlatformEndpoints(cfg map[string]any) error {
	var outbounds, endpoints []any
	for _, raw := range cfg["outbounds"].([]any) {
		ob, ok := raw.(map[string]any)
		if !ok || ob["type"] != "wireguard" {
			outbounds = append(outbounds, raw)
			continue
		}
		ep, err := wireGuardEndpoint(ob)
		if err != nil {
			return err
		}
		endpoints = append(endpoints, ep)
	}
	cfg["outbounds"] = outbounds
	if len(endpoints) > 0 {
		cfg["endpoints"] = endpoints
	}
	return nil
}

func wireGuardEndpoint(ob map[string]any) (map[string]any, error) {
	ep := withTag(ob, fmt.Sprint(ob["tag"]))
	if network, exists := ep["network"]; exists {
		var networks []string
		if single, ok := network.(string); ok {
			networks = []string{single}
		} else {
			data, err := json.Marshal(network)
			if err != nil || json.Unmarshal(data, &networks) != nil {
				return nil, fmt.Errorf("invalid WireGuard network")
			}
		}
		seen := map[string]bool{}
		for _, value := range networks {
			if value != "tcp" && value != "udp" {
				return nil, fmt.Errorf("invalid WireGuard network")
			}
			seen[value] = true
		}
		if len(seen) == 1 {
			return nil, fmt.Errorf("WireGuard single-network constraint is not supported by the Linux endpoint; review the node's network restriction before changing it")
		}
		delete(ep, "network")
	}
	for old, newName := range map[string]string{"local_address": "address", "system_interface": "system", "interface_name": "name"} {
		if value, ok := ep[old]; ok {
			if _, exists := ep[newName]; exists {
				return nil, fmt.Errorf("WireGuard cannot combine %s and %s", old, newName)
			}
			ep[newName] = value
			delete(ep, old)
		}
	}
	// GSO was removed by the core; the endpoint's userspace stack handles packets.
	delete(ep, "gso")
	peers, ok := ep["peers"].([]any)
	if ep["peers"] != nil && !ok {
		return nil, fmt.Errorf("invalid WireGuard peers")
	}
	// Legacy outbounds prefer nonempty peers; empty/null peers fall back to
	// the top-level server. Ignore the unused single-peer fields in both cases.
	if server, hasServer := ep["server"]; len(peers) == 0 && hasServer {
		peer := map[string]any{"address": server, "allowed_ips": []string{"0.0.0.0/0", "::/0"}}
		for old, newName := range map[string]string{"server_port": "port", "peer_public_key": "public_key", "pre_shared_key": "pre_shared_key", "reserved": "reserved"} {
			if value, ok := ep[old]; ok {
				peer[newName] = value
			}
		}
		ep["peers"] = []any{peer}
	} else if len(peers) > 0 {
		converted := make([]any, 0, len(peers))
		for _, raw := range peers {
			peer, ok := raw.(map[string]any)
			if !ok {
				return nil, fmt.Errorf("invalid WireGuard peer")
			}
			next := make(map[string]any, len(peer))
			for k, v := range peer {
				next[k] = v
			}
			for old, newName := range map[string]string{"server": "address", "server_port": "port"} {
				if value, ok := next[old]; ok {
					if _, exists := next[newName]; exists {
						return nil, fmt.Errorf("WireGuard peer cannot combine %s and %s", old, newName)
					}
					next[newName] = value
					delete(next, old)
				}
			}
			converted = append(converted, next)
		}
		ep["peers"] = converted
	}
	for _, field := range []string{"server", "server_port", "peer_public_key", "pre_shared_key", "reserved"} {
		delete(ep, field)
	}
	return ep, nil
}
