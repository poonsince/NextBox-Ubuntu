package sys

import (
	"context"
	"errors"
	"fmt"
	"net"
	"os/exec"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
)

type proxyKey struct{ schema, key string }
type proxySettings interface {
	get(proxyKey) (string, error)
	set(proxyKey, string) error
}
type gsettings struct{}

func settingsCommand(args ...string) (string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	b, err := exec.CommandContext(ctx, "gsettings", args...).CombinedOutput()
	if err != nil {
		return "", fmt.Errorf("GNOME proxy settings: %w: %s", err, strings.TrimSpace(string(b)))
	}
	return strings.TrimSpace(string(b)), nil
}
func (gsettings) get(k proxyKey) (string, error) { return settingsCommand("get", k.schema, k.key) }
func (gsettings) set(k proxyKey, v string) error {
	_, err := settingsCommand("set", k.schema, k.key, v)
	return err
}

type proxyLease struct {
	settings        proxySettings
	before, written map[proxyKey]string
	addr            string
}

func proxyValues(host string, port int) map[proxyKey]string {
	m := map[proxyKey]string{
		{"org.gnome.system.proxy", "mode"}:                    "'manual'",
		{"org.gnome.system.proxy", "use-same-proxy"}:          "false",
		{"org.gnome.system.proxy", "ignore-hosts"}:            "['localhost', '127.0.0.0/8', '::1']",
		{"org.gnome.system.proxy.http", "use-authentication"}: "false",
	}
	for _, protocol := range []string{"http", "https", "ftp", "socks"} {
		schema := "org.gnome.system.proxy." + protocol
		m[proxyKey{schema, "host"}] = "'" + host + "'"
		m[proxyKey{schema, "port"}] = strconv.Itoa(port)
	}
	return m
}
func (p *proxyLease) enable(addr string) error {
	host, rawPort, err := net.SplitHostPort(addr)
	if err != nil {
		return err
	}
	ip := net.ParseIP(host)
	if ip == nil {
		return errors.New("desktop proxy address must be an IP address")
	}
	port, err := strconv.Atoi(rawPort)
	if err != nil || port < 1 || port > 65535 {
		return errors.New("invalid proxy port")
	}
	if len(p.written) > 0 {
		if p.addr == addr {
			return nil
		}
		if err := p.restore(); err != nil {
			return err
		}
	}
	values := proxyValues(ip.String(), port)
	p.before = map[proxyKey]string{}
	p.written = map[proxyKey]string{}
	keys := make([]proxyKey, 0, len(values))
	for k := range values {
		v, err := p.settings.get(k)
		if err != nil {
			return err
		}
		p.before[k] = v
		keys = append(keys, k)
	}
	// Enable mode last, after every endpoint has been configured.
	sort.Slice(keys, func(i, j int) bool {
		if keys[i].key == "mode" {
			return false
		}
		if keys[j].key == "mode" {
			return true
		}
		return keys[i].schema+keys[i].key < keys[j].schema+keys[j].key
	})
	for _, k := range keys {
		if err := p.settings.set(k, values[k]); err != nil {
			return errors.Join(err, p.restore())
		}
		p.written[k] = values[k]
	}
	p.addr = addr
	return nil
}
func (p *proxyLease) restore() error {
	var failures []error
	for k, written := range p.written {
		current, err := p.settings.get(k)
		if err == nil && current == written {
			err = p.settings.set(k, p.before[k])
		}
		if err != nil {
			failures = append(failures, err)
			continue
		}
		delete(p.written, k)
	}
	if len(p.written) == 0 {
		p.addr = ""
		p.before = nil
	}
	return errors.Join(failures...)
}

var desktopProxy = struct {
	sync.Mutex
	lease proxyLease
}{lease: proxyLease{settings: gsettings{}}}

func SetSystemProxy(addr string) error {
	desktopProxy.Lock()
	defer desktopProxy.Unlock()
	return desktopProxy.lease.enable(addr)
}
func ClearSystemProxy(addr string) error {
	desktopProxy.Lock()
	defer desktopProxy.Unlock()
	if desktopProxy.lease.addr != "" && desktopProxy.lease.addr != addr {
		return nil
	}
	return desktopProxy.lease.restore()
}
