//go:build !linux

package app

import (
	"nextbox/internal/sys"
	"path/filepath"
)

func (a *App) dataDir() string    { return filepath.Join(a.baseDir, "config") }
func (a *App) runDir() string     { return filepath.Join(a.dataDir(), "run") }
func (a *App) cacheDir() string   { return filepath.Join(a.dataDir(), "cache") } // latency tests
func (a *App) ruleSetDir() string { return filepath.Join(a.dataDir(), "rule-set") }
func (a *App) logDir() string     { return filepath.Join(a.dataDir(), "logs") }
func (a *App) corePath() string   { return filepath.Join(a.baseDir, "core", sys.CoreBinaryName()) }

func (a *App) preparePaths() error { return nil }
func (a *App) stateDir() string    { return a.dataDir() }
