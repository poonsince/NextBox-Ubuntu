package service

import (
	"errors"
	"fmt"
	"math"
	"net"
	"path/filepath"
	"strconv"
	"strings"
)

type linuxOwner struct {
	UID     uint32
	Session string
	Bus     string
}

func (o linuxOwner) same(other linuxOwner) bool { return o == other && o.Bus != "" && o.Session != "" }

func SanitizeLinux(cfg map[string]any, work, sets string) ([]string, error) {
	for k := range cfg {
		if !allowedTop[k] {
			return nil, fmt.Errorf("unsupported top-level field: %s", k)
		}
	}
	// Every root-run core needs an authenticated loopback API, even if a
	// caller bypasses the GUI. Privileged ports are never part of this API.
	ex, ok := cfg["experimental"].(map[string]any)
	if !ok {
		return nil, errors.New("authenticated API required")
	}
	api, ok := ex["clash_api"].(map[string]any)
	if !ok {
		return nil, errors.New("authenticated API required")
	}
	addr, _ := api["external_controller"].(string)
	host, port, err := net.SplitHostPort(addr)
	n, e := strconv.Atoi(port)
	secret, _ := api["secret"].(string)
	if err != nil || e != nil || host != "127.0.0.1" || n < 1024 || n > 65535 || len(secret) < 8 {
		return nil, errors.New("invalid authenticated loopback API")
	}
	if err = checkLinuxFields(cfg, ""); err != nil {
		return nil, err
	}
	// Validate hosts before the common sanitizer; its Windows policy rejects
	// all hosts servers. Temporarily exclude only these validated inline ones.
	dns, _ := cfg["dns"].(map[string]any)
	servers, _ := dns["servers"].([]any)
	var filtered []any
	for _, raw := range servers {
		m, ok := raw.(map[string]any)
		if !ok {
			return nil, errors.New("invalid DNS server")
		}
		if m["type"] != "hosts" {
			filtered = append(filtered, raw)
			continue
		}
		for k := range m {
			if k != "type" && k != "tag" && k != "predefined" {
				return nil, errors.New("hosts may only contain inline addresses")
			}
		}
		pre, ok := m["predefined"].(map[string]any)
		if !ok {
			return nil, errors.New("inline hosts required")
		}
		for name, value := range pre {
			if name == "" || strings.ContainsAny(name, "/\\ \n\r\t") {
				return nil, errors.New("invalid hosts name")
			}
			ips, ok := value.([]any)
			if !ok {
				return nil, errors.New("invalid hosts IP list")
			}
			for _, ip := range ips {
				v, ok := ip.(string)
				if !ok || net.ParseIP(v) == nil {
					return nil, errors.New("invalid hosts IP")
				}
			}
		}
	}
	if dns != nil {
		dns["servers"] = filtered
		defer func() { dns["servers"] = servers }()
	}
	// The common path check must distinguish process matching from file IO.
	return Sanitize(cfg, work, sets)
}

func checkLinuxFields(v any, at string) error {
	switch m := v.(type) {
	case map[string]any:
		for k, sub := range m {
			p := at + "." + k
			if at == ".log" && k == "output" {
				return errors.New("log file output rejected")
			}
			if k == "path" && at == ".experimental.cache_file" {
				if sub != "cache.db" {
					return errors.New("only the managed cache file can be used")
				}
				continue // Sanitize rewrites this to the private run directory.
			}
			if k == "path" && at == ".route.rule_set[]" {
				path, ok := sub.(string)
				if !ok || !resourceName(filepath.Base(path)) || strings.Contains(path, "\\") {
					return errors.New("invalid rule resource path")
				}
				for _, part := range strings.Split(path, "/") {
					if part == ".." {
						return errors.New("rule resource traversal rejected")
					}
				}
			}
			if k == "process_path" || k == "process_path_regex" {
				continue
			}
			if strings.HasSuffix(k, "_path") || k == "netns" || k == "network_namespace" || k == "command" || k == "acme" || k == "external_ui" || k == "external_ui_download_url" {
				return fmt.Errorf("unsupported resource field: %s", p)
			}
			if k == "path" && !strings.Contains(at, ".route.rule_set[]") && !strings.HasSuffix(at, ".transport") && !strings.Contains(at, ".dns.servers[]") {
				return fmt.Errorf("file access rejected: %s", p)
			}
			if k == "listen_port" {
				n, ok := sub.(float64)
				if !ok || n < 1024 || n > 65535 || math.Trunc(n) != n {
					return errors.New("privileged or invalid listen port")
				}
			}
			if err := checkLinuxFields(sub, p); err != nil {
				return err
			}
		}
	case []any:
		for _, sub := range m {
			if err := checkLinuxFields(sub, at+"[]"); err != nil {
				return err
			}
		}
	}
	return nil
}

func resourceName(name string) bool {
	return filepath.Base(name) == name && !strings.Contains(name, "..") && ruleSetFile.MatchString(name)
}
