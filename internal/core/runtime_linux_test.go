package core

import (
	"context"
	"net"
	"os"
	"path/filepath"
	"strconv"
	"testing"
	"time"
)

func runtimeConfig(t *testing.T, port int) (map[string]any, *API) {
	t.Helper()
	p, err := FreePort()
	if err != nil {
		t.Fatal(err)
	}
	a := NewAPI("127.0.0.1:"+strconv.Itoa(p), RandomSecret())
	return map[string]any{
		"inbounds":     []any{map[string]any{"type": "mixed", "listen": "127.0.0.1", "listen_port": port}},
		"outbounds":    []any{map[string]any{"type": "direct"}},
		"experimental": map[string]any{"clash_api": map[string]any{"external_controller": a.Addr, "secret": a.Secret}},
	}, a
}

func TestRuntimeBusyPortAndIndependentStop(t *testing.T) {
	bin := coreBin(t)
	busy, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer busy.Close()
	cfg, api := runtimeConfig(t, busy.Addr().(*net.TCPAddr).Port)
	if p, err := Start(context.Background(), bin, t.TempDir(), cfg, api, Options{}); err == nil {
		p.Stop()
		t.Fatal("busy port reported ready")
	}
	port, _ := FreePort()
	cfg, api = runtimeConfig(t, port)
	dir := t.TempDir()
	main, err := Start(context.Background(), bin, dir, cfg, api, Options{})
	if err != nil {
		t.Fatal(err)
	}
	defer main.Stop()
	if _, err := os.Stat(filepath.Join(dir, "config.json")); !os.IsNotExist(err) {
		t.Fatal("secret config persisted")
	}
	wrong := NewAPI(api.Addr, "incorrect")
	if wrong.Ping(context.Background()) == nil {
		t.Fatal("unauthenticated API accepted")
	}
	port, _ = FreePort()
	cfg, testAPI := runtimeConfig(t, port)
	child, err := Start(context.Background(), bin, t.TempDir(), cfg, testAPI, Options{})
	if err != nil {
		t.Fatal(err)
	}
	child.Stop()
	if err := api.Ping(context.Background()); err != nil {
		t.Fatal("stopping test core stopped main", err)
	}
	main.Stop()
	select {
	case <-main.Done():
	case <-time.After(time.Second):
		t.Fatal("core did not stop")
	}
}

func TestNaiveStartsOutsideDevelopmentCache(t *testing.T) {
	source := coreBin(t)
	dir := t.TempDir()
	for _, name := range []string{"sing-box", "libcronet.so"} {
		b, err := os.ReadFile(filepath.Join(filepath.Dir(source), name))
		if err != nil {
			t.Fatal(err)
		}
		if err = os.WriteFile(filepath.Join(dir, name), b, 0700); err != nil {
			t.Fatal(err)
		}
	}
	for _, quic := range []bool{false, true} {
		port, _ := FreePort()
		cfg, api := runtimeConfig(t, port)
		cfg["outbounds"] = []any{map[string]any{"type": "naive", "server": "127.0.0.1", "server_port": 443, "username": "fixture", "password": "fixture", "quic": quic, "tls": map[string]any{"enabled": true, "server_name": "localhost"}}}
		p, err := Start(context.Background(), filepath.Join(dir, "sing-box"), t.TempDir(), cfg, api, Options{})
		if err != nil {
			t.Fatal(err)
		}
		p.Stop()
	}
}
