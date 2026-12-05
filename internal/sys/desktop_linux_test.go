package sys

import (
	"bufio"
	"github.com/godbus/dbus/v5"
	"github.com/godbus/dbus/v5/prop"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

func TestDesktopAutostartOnlyManagesOwnFile(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	dir := filepath.Join(os.Getenv("XDG_CONFIG_HOME"), "autostart")
	os.MkdirAll(dir, 0700)
	other := filepath.Join(dir, "other.desktop")
	os.WriteFile(other, []byte("other app"), 0600)
	if err := SetAutoStart("xdg"); err != nil {
		t.Fatal(err)
	}
	i := GetAutoStart()
	if i.Method != "xdg" || !SameExe(i.Path) || i.Disabled {
		t.Fatalf("autostart not usable: %+v", i)
	}
	if err := SetAutoStart(""); err != nil {
		t.Fatal(err)
	}
	if GetAutoStart().Method != "" {
		t.Fatal("autostart not disabled")
	}
	if b, _ := os.ReadFile(other); string(b) != "other app" {
		t.Fatal("modified another startup item")
	}
}

func TestTrayRequiresRegisteredHost(t *testing.T) {
	cmd := exec.Command("dbus-daemon", "--session", "--nofork", "--print-address=1")
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err = cmd.Start(); err != nil {
		t.Fatal(err)
	}
	defer func() { cmd.Process.Kill(); cmd.Wait() }()
	sc := bufio.NewScanner(stdout)
	if !sc.Scan() {
		t.Fatal("no bus address")
	}
	t.Setenv("DBUS_SESSION_BUS_ADDRESS", sc.Text())
	if TaskbarReady() {
		t.Fatal("missing watcher reported usable")
	}
	conn, err := dbus.ConnectSessionBus()
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	_, err = conn.RequestName("org.kde.StatusNotifierWatcher", dbus.NameFlagDoNotQueue)
	if err != nil {
		t.Fatal(err)
	}
	props, err := prop.Export(conn, "/StatusNotifierWatcher", map[string]map[string]*prop.Prop{"org.kde.StatusNotifierWatcher": {"IsStatusNotifierHostRegistered": {Value: true, Writable: false, Emit: prop.EmitTrue}}})
	if err != nil {
		t.Fatal(err)
	}
	if !TaskbarReady() {
		t.Fatal("registered host reported unavailable")
	}
	props.SetMust("org.kde.StatusNotifierWatcher", "IsStatusNotifierHostRegistered", false)
	if TaskbarReady() {
		t.Fatal("watcher without host reported usable")
	}
}
func TestRunningProgramsIncludesCurrentExecutable(t *testing.T) {
	list, err := RunningPrograms()
	if err != nil {
		t.Fatal(err)
	}
	exe, _ := os.Executable()
	for _, p := range list {
		if p.Path == exe && p.Name == filepath.Base(exe) {
			return
		}
	}
	t.Fatal("current Linux process not enumerated")
}
