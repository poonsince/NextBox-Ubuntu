package main

import (
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"
)

// Version inspection is used during packaging and must work as an ordinary
// user without connecting to the installed system service or creating state.
func TestVersionCommandIsStandalone(t *testing.T) {
	bin := filepath.Join(t.TempDir(), "nextbox-service")
	build := exec.Command("go", "build", "-trimpath", "-ldflags=-X main.Version=9.8.7-test", "-o", bin, ".")
	if b, err := build.CombinedOutput(); err != nil {
		t.Fatalf("build: %v: %s", err, b)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, bin, "--version")
	cmd.Env = append(os.Environ(), "DBUS_SYSTEM_BUS_ADDRESS=unix:path=/nonexistent-nextbox-test-bus")
	b, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("--version must work without service privileges or D-Bus: %v: %s", err, b)
	}
	var info struct {
		Version  string `json:"version"`
		Protocol int    `json:"protocol"`
	}
	if err := json.Unmarshal(b, &info); err != nil {
		t.Fatal(err)
	}
	if info.Version != "9.8.7-test" || info.Protocol != 2 {
		t.Fatalf("unexpected build info: %+v", info)
	}
}
