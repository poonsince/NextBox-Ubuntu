package sys

import (
	"context"
	"fmt"
	"github.com/godbus/dbus/v5"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"
)

func autoStartPath() (string, error) {
	dir, err := os.UserConfigDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, "autostart", "org.nextbox.NextBox.desktop"), nil
}

func desktopString(s string) string {
	return strings.NewReplacer("\\", "\\\\", "\n", "\\n", "\r", "\\r", "\t", "\\t").Replace(s)
}

func desktopExec(exe string) string {
	// Exec has its own quoting pass after desktop string unescaping.
	s := strings.NewReplacer("\\", "\\\\", "\"", "\\\"", "`", "\\`", "$", "\\$", "%", "%%").Replace(exe)
	return desktopString("\"" + s + "\" --minimized")
}

func SetAutoStart(method string) error {
	if method != "" && method != "xdg" {
		return errUnsupported()
	}
	path, err := autoStartPath()
	if err != nil {
		return err
	}
	if method == "" {
		err := os.Remove(path)
		if os.IsNotExist(err) {
			return nil
		}
		return err
	}
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	if err = os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		return err
	}
	body := "[Desktop Entry]\nType=Application\nName=NextBox\nExec=" + desktopExec(exe) + "\nIcon=nextbox\nTerminal=false\nHidden=false\nX-GNOME-Autostart-enabled=true\nX-NextBox-Executable=" + desktopString(exe) + "\n"
	f, err := os.CreateTemp(filepath.Dir(path), ".nextbox-*.desktop")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	_, err = f.WriteString(body)
	closeErr := f.Close()
	if err != nil {
		return err
	}
	if closeErr != nil {
		return closeErr
	}
	return os.Rename(f.Name(), path)
}

func GetAutoStart() AutoStartInfo {
	path, err := autoStartPath()
	if err != nil {
		return AutoStartInfo{}
	}
	body, err := os.ReadFile(path)
	if err != nil {
		return AutoStartInfo{}
	}
	values := map[string]string{}
	entry := false
	for _, line := range strings.Split(string(body), "\n") {
		line = strings.TrimSpace(line)
		if strings.HasPrefix(line, "[") {
			entry = line == "[Desktop Entry]"
			continue
		}
		if entry {
			if k, v, ok := strings.Cut(line, "="); ok {
				values[k] = v
			}
		}
	}
	exe := strings.NewReplacer("\\\\", "\\", "\\n", "\n", "\\r", "\r", "\\t", "\t").Replace(values["X-NextBox-Executable"])
	disabled := values["Hidden"] == "true" || values["X-GNOME-Autostart-enabled"] == "false" || values["Exec"] != desktopExec(exe) || values["Type"] != "Application" || values["OnlyShowIn"] != "" || values["NotShowIn"] != ""
	return AutoStartInfo{Method: "xdg", Path: exe, Disabled: disabled}
}

func RepairAutoStart() error { return SetAutoStart("xdg") }

func SameExe(path string) bool {
	exe, err := os.Executable()
	if err != nil {
		return false
	}
	a, err := os.Stat(exe)
	if err != nil {
		return false
	}
	b, err := os.Stat(path)
	return err == nil && os.SameFile(a, b)
}

func BootTime() time.Time {
	b, err := os.ReadFile("/proc/stat")
	if err != nil {
		return time.Time{}
	}
	for _, line := range strings.Split(string(b), "\n") {
		if strings.HasPrefix(line, "btime ") {
			seconds, err := strconv.ParseInt(strings.TrimSpace(strings.TrimPrefix(line, "btime ")), 10, 64)
			if err == nil {
				return time.Unix(seconds, 0)
			}
		}
	}
	return time.Time{}
}

func RunningPrograms() ([]RunningProgram, error) {
	entries, err := os.ReadDir("/proc")
	if err != nil {
		return nil, fmt.Errorf("read process list: %w", err)
	}
	seen := map[string]bool{}
	out := []RunningProgram{}
	for _, e := range entries {
		if _, err := strconv.Atoi(e.Name()); err != nil {
			continue
		}
		path, err := os.Readlink(filepath.Join("/proc", e.Name(), "exe"))
		if err != nil || !filepath.IsAbs(path) || strings.HasSuffix(path, " (deleted)") || seen[path] {
			continue
		}
		seen[path] = true
		out = append(out, RunningProgram{Name: filepath.Base(path), Path: path})
	}
	slices.SortFunc(out, func(a, b RunningProgram) int { return strings.Compare(a.Path, b.Path) })
	return out, nil
}

// A watcher alone does not mean a desktop can display an icon. GNOME without
// the indicator extension must keep the application's window accessible.
func TaskbarReady() bool {
	conn, err := dbus.ConnectSessionBus()
	if err != nil {
		return false
	}
	defer conn.Close()
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	var value dbus.Variant
	err = conn.Object("org.kde.StatusNotifierWatcher", "/StatusNotifierWatcher").CallWithContext(ctx, "org.freedesktop.DBus.Properties.Get", 0, "org.kde.StatusNotifierWatcher", "IsStatusNotifierHostRegistered").Store(&value)
	host, _ := value.Value().(bool)
	return err == nil && host
}

func WaitTaskbar(timeout time.Duration) bool {
	deadline := time.Now().Add(timeout)
	for {
		if TaskbarReady() {
			return true
		}
		if time.Now().After(deadline) {
			return false
		}
		time.Sleep(500 * time.Millisecond)
	}
}
