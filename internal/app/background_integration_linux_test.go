//go:build linux

package app

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"io/fs"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"

	"nextbox/internal/core"
	"nextbox/internal/store"
	"nextbox/internal/update"
)

// These cases catch treating an app API error as success, hiding a valid app
// update when the optional core request fails, and reporting older releases as
// upgrades. Real local HTTP responses go through the exported App method.
func TestCheckUpdateControlledResponses(t *testing.T) {
	for _, tc := range []struct {
		name                  string
		appStatus, coreStatus int
		appBody, coreBody     string
		appLatest, coreLatest string
		appUpdate, coreUpdate bool
		wantError             string
		wantCoreRequests      int32
	}{
		{name: "new app and core", appStatus: 200, coreStatus: 200, appBody: `{"tag_name":"v99.1.0","html_url":"https://example.invalid/app"}`, coreBody: `{"tag_name":"v99.2.0","html_url":"https://example.invalid/core"}`, appLatest: "99.1.0", coreLatest: "99.2.0", appUpdate: true, coreUpdate: true, wantCoreRequests: 1},
		{name: "older releases", appStatus: 200, coreStatus: 200, appBody: `{"tag_name":"v0.1.0","html_url":"https://example.invalid/app"}`, coreBody: `{"tag_name":"v0.1.0","html_url":"https://example.invalid/core"}`, appLatest: "0.1.0", coreLatest: "0.1.0", wantCoreRequests: 1},
		{name: "core failure is optional", appStatus: 200, coreStatus: 503, appBody: `{"tag_name":"v99.1.0","html_url":"https://example.invalid/app"}`, appLatest: "99.1.0", appUpdate: true, wantCoreRequests: 1},
		{name: "app rate limit", appStatus: 403, coreStatus: 200, appBody: `{"message":"rate limit exceeded"}`, wantError: "GitHub: HTTP 403"},
		{name: "malformed app response", appStatus: 200, coreStatus: 200, appBody: `{"tag_name":`, wantError: "unexpected end of JSON input"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			a, root := updateTestApp(t)
			var appRequests, coreRequests atomic.Int32
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.Method != http.MethodGet || r.Header.Get("Accept") != "application/vnd.github+json" || r.Header.Get("User-Agent") != "NextBox" {
					t.Errorf("unexpected update request: %s %s %v", r.Method, r.URL.Path, r.Header)
				}
				switch r.URL.Path {
				case "/repos/Efah-Dev/NextBox/releases/latest":
					appRequests.Add(1)
					w.WriteHeader(tc.appStatus)
					fmt.Fprint(w, tc.appBody)
				case "/repos/SagerNet/sing-box/releases/latest":
					coreRequests.Add(1)
					w.WriteHeader(tc.coreStatus)
					fmt.Fprint(w, tc.coreBody)
				default:
					t.Errorf("unexpected update endpoint: %s", r.URL.Path)
					http.NotFound(w, r)
				}
			}))
			defer server.Close()
			oldAPI := update.API
			update.API = server.URL
			defer func() { update.API = oldAPI }()
			before := updateTreeSnapshot(t, root)
			installed := a.GetCoreInfo()
			if !installed.Found || installed.Version == "" {
				t.Fatal("verified local core version is unavailable")
			}
			info, err := a.CheckUpdate()
			if tc.wantError != "" {
				if err == nil || !strings.Contains(err.Error(), tc.wantError) {
					t.Fatalf("update error: got %v, want %q", err, tc.wantError)
				}
			} else {
				if err != nil {
					t.Fatal(err)
				}
				if info.App.Current != Version || info.App.Latest != tc.appLatest || info.App.HasUpdate != tc.appUpdate || info.App.URL != "https://example.invalid/app" {
					t.Errorf("app update result: %+v", info.App)
				}
				if info.Core.Current != installed.Version || info.Core.Latest != tc.coreLatest || info.Core.HasUpdate != tc.coreUpdate {
					t.Errorf("core update result: %+v", info.Core)
				}
				wantCoreURL := ""
				if tc.coreLatest != "" {
					wantCoreURL = "https://example.invalid/core"
				}
				if info.Core.URL != wantCoreURL {
					t.Errorf("core release URL: %q", info.Core.URL)
				}
			}
			if appRequests.Load() != 1 || coreRequests.Load() != tc.wantCoreRequests {
				t.Errorf("release requests: app=%d core=%d", appRequests.Load(), coreRequests.Load())
			}
			if after := updateTreeSnapshot(t, root); !reflect.DeepEqual(before, after) {
				t.Errorf("checking versions changed application/user files\nbefore=%v\nafter=%v", before, after)
			}
		})
	}
}

// A connected check must use the running mixed proxy. Stopping that core is the
// negative control: the same local API stays available but must not be reached.
func TestCheckUpdateUsesRunningCoreWithoutDirectFallback(t *testing.T) {
	a, root := updateTestApp(t)
	port, err := core.FreePort()
	if err != nil {
		t.Fatal(err)
	}
	apiPort, err := core.FreePort()
	if err != nil {
		t.Fatal(err)
	}
	s := a.store.Settings()
	s.MixedPort = port
	if err := a.store.SaveSettings(s); err != nil {
		t.Fatal(err)
	}
	api := core.NewAPI("127.0.0.1:"+strconv.Itoa(apiPort), core.RandomSecret())
	p, err := core.Start(a.ctx, a.corePath(), t.TempDir(), map[string]any{
		"log":          map[string]any{"level": "error"},
		"inbounds":     []any{map[string]any{"type": "mixed", "listen": "127.0.0.1", "listen_port": port}},
		"outbounds":    []any{map[string]any{"type": "direct"}},
		"experimental": map[string]any{"clash_api": map[string]any{"external_controller": api.Addr, "secret": api.Secret}},
	}, api, core.Options{})
	if err != nil {
		t.Fatal(err)
	}
	defer p.Stop()
	a.proc = p
	var requests atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests.Add(1)
		json.NewEncoder(w).Encode(map[string]string{"tag_name": "v99.0.0", "html_url": "https://example.invalid/release"})
	}))
	defer server.Close()
	oldAPI := update.API
	update.API = server.URL
	defer func() { update.API = oldAPI }()
	before := updateTreeSnapshot(t, root)
	info, err := a.CheckUpdate()
	if err != nil || !info.App.HasUpdate || !info.Core.HasUpdate || requests.Load() != 2 {
		t.Fatalf("update through running core: %+v, %v, requests=%d", info, err, requests.Load())
	}
	p.Stop()
	if _, err := a.CheckUpdate(); err == nil {
		t.Fatal("update bypassed the stopped main proxy")
	}
	if requests.Load() != 2 {
		t.Fatalf("stopped proxy fell back to direct HTTP: requests=%d", requests.Load())
	}
	if after := updateTreeSnapshot(t, root); !reflect.DeepEqual(before, after) {
		t.Errorf("checking versions changed application/user files\nbefore=%v\nafter=%v", before, after)
	}
}

func updateTestApp(t *testing.T) (*App, string) {
	t.Helper()
	corePath, err := filepath.Abs(filepath.Join("..", "..", "build", "bin", "core", "sing-box"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(corePath); err != nil {
		t.Skip("sing-box core not built: " + corePath)
	}
	root := t.TempDir()
	for _, pair := range [][2]string{{"XDG_CONFIG_HOME", "config"}, {"XDG_DATA_HOME", "data"}, {"XDG_STATE_HOME", "state"}, {"XDG_CACHE_HOME", "cache"}, {"XDG_RUNTIME_DIR", "runtime"}} {
		dir := filepath.Join(root, pair[1])
		if err := os.MkdirAll(dir, 0700); err != nil {
			t.Fatal(err)
		}
		t.Setenv(pair[0], dir)
	}
	t.Setenv("HTTP_PROXY", "")
	t.Setenv("HTTPS_PROXY", "")
	t.Setenv("ALL_PROXY", "")
	a := NewApp()
	a.ctx = context.Background()
	a.baseDir = filepath.Join(root, "program")
	if err := os.MkdirAll(filepath.Dir(a.corePath()), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(corePath, a.corePath()); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(a.baseDir, "nextbox"), []byte("installed application fixture\n"), 0700); err != nil {
		t.Fatal(err)
	}
	if err := a.preparePaths(); err != nil {
		t.Fatal(err)
	}
	a.store, err = store.Open(a.dataDir())
	if err != nil {
		t.Fatal(err)
	}
	s := a.store.Settings()
	s.SystemProxy, s.TunEnabled = false, false
	if err := a.store.SaveSettings(s); err != nil {
		t.Fatal(err)
	}
	return a, root
}

func updateTreeSnapshot(t *testing.T, root string) map[string]string {
	t.Helper()
	snapshot := map[string]string{}
	err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(root, path)
		if err != nil {
			return err
		}
		info, err := d.Info()
		if err != nil {
			return err
		}
		value := info.Mode().String()
		switch {
		case d.Type()&os.ModeSymlink != 0:
			dest, err := os.Readlink(path)
			if err != nil {
				return err
			}
			b, err := os.ReadFile(path)
			if err != nil {
				return err
			}
			value += fmt.Sprintf(":%s:%x", dest, sha256.Sum256(b))
		case d.Type().IsRegular():
			b, err := os.ReadFile(path)
			if err != nil {
				return err
			}
			value += fmt.Sprintf(":%x", sha256.Sum256(b))
		}
		snapshot[rel] = value
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return snapshot
}
