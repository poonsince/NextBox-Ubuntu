package app

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"nextbox/internal/core"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"

	"nextbox/internal/store"
	"nextbox/internal/sys"
)

// Replace only the external settings command so a transient dconf write error
// can be exercised without changing the user's actual desktop settings.
func TestProxyRestoreRetriesAfterSettingsFailure(t *testing.T) {
	dir := t.TempDir()
	command := `#!/usr/bin/python3
import json, os, pathlib, sys
p = pathlib.Path(os.environ['NEXTBOX_TEST_SETTINGS'])
s = json.loads(p.read_text()) if p.exists() else {}
k = sys.argv[2] + '/' + sys.argv[3]
if sys.argv[1] == 'get':
    print(s.get(k, "'original'"))
else:
    if p.with_suffix('.fail').exists():
        sys.exit(1)
    s[k] = sys.argv[4]
    p.write_text(json.dumps(s))
`
	if err := os.WriteFile(filepath.Join(dir, "gsettings"), []byte(command), 0700); err != nil {
		t.Fatal(err)
	}
	state := filepath.Join(dir, "settings.json")
	t.Setenv("PATH", dir+":"+os.Getenv("PATH"))
	t.Setenv("NEXTBOX_TEST_SETTINGS", state)
	a := NewApp()
	s := store.DefaultSettings()
	s.MixedPort = 23456
	if err := a.applySystemProxy(s, true); err != nil {
		t.Fatal(err)
	}
	failure := filepath.Join(dir, "settings.fail")
	t.Cleanup(func() {
		os.Remove(failure)
		sys.ClearSystemProxy(proxyAddr(s))
	})
	if err := os.WriteFile(failure, nil, 0600); err != nil {
		t.Fatal(err)
	}
	if err := a.applySystemProxy(s, false); err == nil {
		t.Fatal("settings restoration failure was hidden")
	}
	if a.sysProxyAddr == "" {
		t.Fatal("failed restoration discarded ownership needed for retry")
	}
	os.Remove(failure)
	// A second disconnect must retry even when the core has already stopped.
	a.stopLocked()
	if a.sysProxyAddr != "" {
		t.Fatal("disconnect without a core did not retry pending restoration")
	}
	b, err := os.ReadFile(state)
	if err != nil {
		t.Fatal(err)
	}
	var values map[string]string
	if err := json.Unmarshal(b, &values); err != nil {
		t.Fatal(err)
	}
	for key, value := range values {
		if value != "'original'" {
			t.Fatalf("%s was not restored", key)
		}
	}
}

// Disconnect/shutdown must clear the runtime TUN state even if the core has
// already ended; saved preferences are independent of the active tunnel.
func TestStopClearsActiveTUNState(t *testing.T) {
	a := NewApp()
	a.tunActive = true
	a.stopLocked()
	if a.tunActive {
		t.Fatal("stopping left the runtime TUN flag active")
	}
}

// A quit must stop only its attached core and restore its proxy lease, while
// preserving changes another proxy client made after NextBox connected.
func TestShutdownStopsOwnedCoreAndPreservesExternalProxy(t *testing.T) {
	dir := t.TempDir()
	script := `#!/usr/bin/python3
import json, os, pathlib, sys
p = pathlib.Path(os.environ['NEXTBOX_TEST_SETTINGS'])
s = json.loads(p.read_text()) if p.exists() else {}
k = sys.argv[2] + '/' + sys.argv[3]
if sys.argv[1] == 'get':
    print(s.get(k, "'original'"))
else:
    s[k] = sys.argv[4]
    p.write_text(json.dumps(s))
`
	if err := os.WriteFile(filepath.Join(dir, "gsettings"), []byte(script), 0700); err != nil {
		t.Fatal(err)
	}
	state := filepath.Join(dir, "settings.json")
	t.Setenv("PATH", dir+":"+os.Getenv("PATH"))
	t.Setenv("NEXTBOX_TEST_SETTINGS", state)
	a := NewApp()
	var err error
	a.store, err = store.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	settings := a.store.Settings()
	settings.MixedPort = 23456
	if err := a.applySystemProxy(settings, true); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { sys.ClearSystemProxy(proxyAddr(settings)) })
	data, err := os.ReadFile(state)
	if err != nil {
		t.Fatal(err)
	}
	var values map[string]string
	if err := json.Unmarshal(data, &values); err != nil {
		t.Fatal(err)
	}
	// Another client takes this endpoint; shutdown must not overwrite it.
	values["org.gnome.system.proxy.http/port"] = "34567"
	data, _ = json.Marshal(values)
	if err := os.WriteFile(state, data, 0600); err != nil {
		t.Fatal(err)
	}
	api := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { fmt.Fprint(w, `{"version":"fixture"}`) }))
	defer api.Close()
	backend := &exitTestBackend{done: make(chan struct{})}
	proc, err := core.Attach(context.Background(), core.NewAPI(strings.TrimPrefix(api.URL, "http://"), ""), core.Options{}, func(func(string)) (core.Backend, error) { return backend, nil })
	if err != nil {
		t.Fatal(err)
	}
	defer proc.Stop()
	a.proc = proc
	a.runningID = 42
	a.tunActive = true
	a.loaded = map[int64]loadedNode{42: {tag: "fixture"}}
	trafficCtx, cancelTraffic := context.WithCancel(context.Background())
	a.stopTraffic = cancelTraffic
	testCtx, cancelTest := context.WithCancel(context.Background())
	a.testCancel = cancelTest
	a.shutdown(context.Background())
	select {
	case <-proc.Done():
	default:
		t.Fatal("shutdown left its core running")
	}
	if !backend.interrupted.Load() || backend.killed.Load() {
		t.Fatal("shutdown did not gracefully interrupt its own core")
	}
	if trafficCtx.Err() == nil || testCtx.Err() == nil {
		t.Fatal("shutdown left background work active")
	}
	if a.proc != nil || a.runningID != 0 || a.tunActive || len(a.loaded) > 0 || a.sysProxyAddr != "" {
		t.Fatal("shutdown retained active connection state")
	}
	data, err = os.ReadFile(state)
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(data, &values); err != nil {
		t.Fatal(err)
	}
	for k, v := range values {
		want := "'original'"
		if k == "org.gnome.system.proxy.http/port" {
			want = "34567"
		}
		if v != want {
			t.Errorf("%s: got %q want %q", k, v, want)
		}
	}
}

type exitTestBackend struct {
	done                chan struct{}
	once                sync.Once
	interrupted, killed atomic.Bool
}

func (b *exitTestBackend) Interrupt() error {
	b.interrupted.Store(true)
	b.once.Do(func() { close(b.done) })
	return nil
}
func (b *exitTestBackend) Kill() error {
	b.killed.Store(true)
	b.once.Do(func() { close(b.done) })
	return nil
}
func (b *exitTestBackend) Wait() error { <-b.done; return nil }
