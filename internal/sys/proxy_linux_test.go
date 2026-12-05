package sys

import (
	"bufio"
	"errors"
	"os/exec"
	"testing"
)

// A private D-Bus daemon activates dconf with a temporary XDG_CONFIG_HOME;
// these are real gsettings writes, isolated from the logged-in desktop.
func TestGSettingsProxyRoundTripOnPrivateBus(t *testing.T) {
	if _, err := exec.LookPath("gsettings"); err != nil {
		t.Fatal("Ubuntu integration test requires gsettings")
	}
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	t.Setenv("GSETTINGS_BACKEND", "dconf")
	cmd := exec.Command("dbus-daemon", "--session", "--nofork", "--print-address=1")
	out, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err = cmd.Start(); err != nil {
		t.Fatal(err)
	}
	defer func() { cmd.Process.Kill(); cmd.Wait() }()
	sc := bufio.NewScanner(out)
	if !sc.Scan() {
		t.Fatal("no bus address")
	}
	t.Setenv("DBUS_SESSION_BUS_ADDRESS", sc.Text())
	g := gsettings{}
	mode := proxyKey{"org.gnome.system.proxy", "mode"}
	host := proxyKey{"org.gnome.system.proxy.http", "host"}
	for k, v := range map[proxyKey]string{mode: "'auto'", host: "'existing.example'"} {
		if err = g.set(k, v); err != nil {
			t.Fatal(err)
		}
	}
	before := map[proxyKey]string{}
	for k := range proxyValues("127.0.0.1", 23456) {
		v, err := g.get(k)
		if err != nil {
			t.Fatal(err)
		}
		before[k] = v
	}
	p := proxyLease{settings: g}
	if err = p.enable("127.0.0.1:23456"); err != nil {
		t.Fatal(err)
	}
	if v, err := g.get(mode); err != nil || v != "'manual'" {
		t.Fatal("proxy not enabled", v, err)
	}
	if err = g.set(host, "'external.example'"); err != nil {
		t.Fatal(err)
	}
	if err = p.restore(); err != nil {
		t.Fatal(err)
	}
	for k, want := range before {
		if k == host {
			want = "'external.example'"
		}
		v, err := g.get(k)
		if err != nil || v != want {
			t.Errorf("%v got %q want %q (%v)", k, v, want, err)
		}
	}
}

// A settings double is necessary: unit tests must not change the user's
// desktop proxy. It stores real GVariant strings and can reject writes.
type memorySettings struct {
	values map[proxyKey]string
	fail   *proxyKey
}

func (m *memorySettings) get(k proxyKey) (string, error) { return m.values[k], nil }
func (m *memorySettings) set(k proxyKey, v string) error {
	if m.fail != nil && k == *m.fail {
		return errors.New("locked setting")
	}
	m.values[k] = v
	return nil
}

func TestProxyRestoresOnlyOwnedFields(t *testing.T) {
	m := &memorySettings{values: map[proxyKey]string{}}
	for k := range proxyValues("127.0.0.1", 23456) {
		m.values[k] = "original"
	}
	p := proxyLease{settings: m}
	if err := p.enable("127.0.0.1:23456"); err != nil {
		t.Fatal(err)
	}
	host := proxyKey{"org.gnome.system.proxy.http", "host"}
	m.values[host] = "'external.example'"
	if err := p.restore(); err != nil {
		t.Fatal(err)
	}
	for k, v := range m.values {
		if k == host {
			if v != "'external.example'" {
				t.Fatal("external change overwritten")
			}
		} else if v != "original" {
			t.Fatalf("not restored: %v=%s", k, v)
		}
	}
}

func TestProxyWriteFailureRollsBack(t *testing.T) {
	m := &memorySettings{values: map[proxyKey]string{}}
	for k := range proxyValues("127.0.0.1", 23456) {
		m.values[k] = "original"
	}
	k := proxyKey{"org.gnome.system.proxy", "mode"}
	m.fail = &k
	p := proxyLease{settings: m}
	if err := p.enable("127.0.0.1:23456"); err == nil {
		t.Fatal("write failure hidden")
	}
	for k, v := range m.values {
		if v != "original" {
			t.Fatalf("partial proxy retained %v=%s", k, v)
		}
	}
}
