package app

import (
	"nextbox/internal/store"
	"os"
	"path/filepath"
	"testing"
)

func TestLinuxStorageUsesPrivateUserDirectories(t *testing.T) {
	root := t.TempDir()
	for _, pair := range [][2]string{{"XDG_CONFIG_HOME", "config"}, {"XDG_DATA_HOME", "data"}, {"XDG_STATE_HOME", "state"}, {"XDG_CACHE_HOME", "cache"}, {"XDG_RUNTIME_DIR", "runtime"}} {
		p := filepath.Join(root, pair[1])
		os.MkdirAll(p, 0700)
		t.Setenv(pair[0], p)
	}
	a := NewApp()
	programDir := filepath.Join(root, "usr", "lib", "nextbox")
	if err := os.MkdirAll(programDir, 0755); err != nil {
		t.Fatal(err)
	}
	a.baseDir = programDir
	if a.dataDir() != filepath.Join(root, "config", "nextbox") {
		t.Fatalf("config is not per-user: %s", a.dataDir())
	}
	if a.logDir() != filepath.Join(root, "state", "nextbox", "logs") {
		t.Fatal(a.logDir())
	}
	if a.ruleSetDir() != filepath.Join(root, "data", "nextbox", "rule-set") {
		t.Fatal(a.ruleSetDir())
	}
	if a.cacheDir() != filepath.Join(root, "cache", "nextbox") {
		t.Fatal(a.cacheDir())
	}
	if a.runDir() != filepath.Join(root, "runtime", "nextbox") {
		t.Fatal(a.runDir())
	}
	if err := a.preparePaths(); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(programDir, 0555); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(programDir, 0755) })
	s, err := store.Open(a.dataDir())
	if err != nil {
		t.Fatal(err)
	}
	settings := s.Settings()
	settings.MixedPort = 23456
	group, err := s.AddGroup(store.Group{Name: "private-fixture"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.SaveProfile(store.Profile{GroupID: group.ID, Name: "profile-fixture", Type: "shadowsocks", Outbound: map[string]any{"type": "shadowsocks", "server": "127.0.0.1", "server_port": 1, "password": "fixture-only"}}); err != nil {
		t.Fatal(err)
	}
	if err = s.SaveSettings(settings); err != nil {
		t.Fatal(err)
	}
	s, err = store.Open(a.dataDir())
	if err != nil || s.Settings().MixedPort != 23456 {
		t.Fatal("cannot reopen user configuration", err)
	}
	if got, ok := s.Group(group.ID); !ok || got.Name != group.Name {
		t.Fatal("cannot reopen profile data outside the program directory")
	}
	if entries, err := os.ReadDir(programDir); err != nil || len(entries) != 0 {
		t.Fatal("user data was written under the read-only program directory", err)
	}
	for _, p := range []string{a.dataDir(), a.logDir(), a.runDir(), a.cacheDir(), a.ruleSetDir()} {
		st, err := os.Stat(p)
		if err != nil || st.Mode().Perm() != 0700 {
			t.Fatalf("directory %s is not private", p)
		}
	}
	profiles, err := os.Stat(filepath.Join(a.dataDir(), "profiles.json"))
	if err != nil || profiles.Mode().Perm() != 0600 {
		t.Fatalf("sensitive profiles file is not private: %v %v", profiles, err)
	}
}
