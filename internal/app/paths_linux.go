package app

import (
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"syscall"
)

func userPath(variable, fallback string) string {
	base := os.Getenv(variable)
	if !filepath.IsAbs(base) {
		home, _ := os.UserHomeDir()
		base = filepath.Join(home, fallback)
	}
	return filepath.Join(base, "nextbox")
}
func (a *App) dataDir() string  { return userPath("XDG_CONFIG_HOME", ".config") }
func (a *App) stateDir() string { return userPath("XDG_STATE_HOME", ".local/state") }
func (a *App) cacheDir() string { return userPath("XDG_CACHE_HOME", ".cache") }
func (a *App) ruleSetDir() string {
	return filepath.Join(userPath("XDG_DATA_HOME", ".local/share"), "rule-set")
}
func (a *App) logDir() string { return filepath.Join(a.stateDir(), "logs") }
func (a *App) runDir() string {
	base := os.Getenv("XDG_RUNTIME_DIR")
	if !filepath.IsAbs(base) {
		base = filepath.Join("/run/user", strconv.Itoa(os.Getuid()))
	}
	return filepath.Join(base, "nextbox")
}
func (a *App) corePath() string { return filepath.Join(a.baseDir, "core", "sing-box") }

func (a *App) preparePaths() error {
	for _, p := range []string{a.dataDir(), a.stateDir(), filepath.Dir(a.ruleSetDir()), a.ruleSetDir(), a.logDir(), a.cacheDir(), a.runDir()} {
		if err := os.MkdirAll(p, 0700); err != nil {
			return err
		}
		st, err := os.Lstat(p)
		if err != nil {
			return err
		}
		owner, ok := st.Sys().(*syscall.Stat_t)
		if !st.IsDir() || !ok || owner.Uid != uint32(os.Getuid()) {
			return fmt.Errorf("unsafe user directory: %s", p)
		}
		if err := os.Chmod(p, 0700); err != nil {
			return err
		}
	}
	return nil
}
