package app

import (
	"bufio"
	"fmt"
	"os"
	"os/exec"
	"reflect"
	"strings"
	"testing"

	"fyne.io/systray"
	"github.com/godbus/dbus/v5"
	"nextbox/internal/store"
)

// Read the real exported menu on a private bus. No desktop tray or proxy is used.
func TestTrayKeepsExitVisibleWithManyNodes(t *testing.T) {
	if os.Getenv("NEXTBOX_TRAY_TEST_CHILD") != "1" {
		cmd := exec.Command(os.Args[0], "-test.run=^TestTrayKeepsExitVisibleWithManyNodes$", "-test.v")
		cmd.Env = append(os.Environ(), "NEXTBOX_TRAY_TEST_CHILD=1")
		if output, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("private tray test: %v\n%s", err, output)
		}
		return
	}
	bus := exec.Command("dbus-daemon", "--session", "--nofork", "--print-address=1")
	out, err := bus.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := bus.Start(); err != nil {
		t.Fatal(err)
	}
	defer func() { bus.Process.Kill(); bus.Wait() }()
	scanner := bufio.NewScanner(out)
	if !scanner.Scan() {
		t.Fatal("private bus did not report address")
	}
	t.Setenv("DBUS_SESSION_BUS_ADDRESS", scanner.Text())
	conn, err := dbus.ConnectSessionBus()
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	start, end := systray.RunWithExternalLoop(nil, nil)
	start()
	defer end()
	a := NewApp()
	a.store, err = store.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if a.tray.cancel != nil {
			a.tray.cancel()
		}
	}()
	readMenu := func() []string {
		t.Helper()
		a.rebuildTray()
		var revision uint32
		var layout struct {
			ID       int32
			Props    map[string]dbus.Variant
			Children []dbus.Variant
		}
		obj := conn.Object(fmt.Sprintf("org.kde.StatusNotifierItem-%d-1", os.Getpid()), "/StatusNotifierItem/menu")
		if err := obj.Call("com.canonical.dbusmenu.GetLayout", 0, int32(0), int32(-1), []string{}).Store(&revision, &layout); err != nil {
			t.Fatal(err)
		}
		var labels []string
		for _, raw := range layout.Children {
			var item struct {
				ID       int32
				Props    map[string]dbus.Variant
				Children []dbus.Variant
			}
			if err := dbus.Store([]any{raw.Value()}, &item); err != nil {
				t.Fatal(err)
			}
			label, _ := item.Props["label"].Value().(string)
			if label != "" {
				labels = append(labels, label)
			}
		}
		return labels
	}
	empty := readMenu()
	profiles := make([]store.Profile, 500)
	for i := range profiles {
		profiles[i] = store.Profile{Name: fmt.Sprintf("Fixture node %03d", i), Type: "socks", Outbound: map[string]any{"type": "socks", "server": "127.0.0.1", "server_port": 1}}
	}
	if _, err := a.store.AddProfiles(a.store.CurrentGroupID(), profiles); err != nil {
		t.Fatal(err)
	}
	populated := readMenu()
	if !reflect.DeepEqual(empty, populated) {
		t.Errorf("subscription size changed menu: empty=%v populated=%v", empty, populated)
	}
	if len(populated) < 3 || populated[1] != "显示主界面" || populated[2] != "退出" {
		t.Errorf("exit must immediately follow show window: %v", populated)
	}
	for _, label := range populated {
		if strings.Contains(label, "节点") || strings.Contains(label, "Fixture node") {
			t.Errorf("node list leaked into tray: %q", label)
		}
	}
}
