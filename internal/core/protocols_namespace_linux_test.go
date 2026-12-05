package core

import (
	"context"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"
)

// Cronet probes public IPv6 connectivity even when the Naive proxy is local.
// Direct dialing therefore runs only inside a fresh namespace with no uplink.
func TestProtocolNamespaceTraffic(t *testing.T) {
	if os.Getenv("NEXTBOX_TEST_PROTOCOL_NAMESPACE") != "1" {
		t.Skip("opt in with NEXTBOX_TEST_PROTOCOL_NAMESPACE=1")
	}
	own, err := os.Readlink("/proc/self/ns/net")
	if err != nil {
		t.Fatal(err)
	}
	parent := os.Getenv("NEXTBOX_TEST_PROTOCOL_PARENT_NETNS")
	if parent == "" {
		before := tunNetworkSnapshot(t)
		exe, err := os.Executable()
		if err != nil {
			t.Fatal(err)
		}
		ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
		defer cancel()
		cmd := exec.CommandContext(ctx, "unshare", "--user", "--map-root-user", "--net", exe, "-test.run=^TestProtocolNamespaceTraffic$", "-test.v", "-test.timeout=40s")
		cmd.Env = append(os.Environ(), "NEXTBOX_TEST_PROTOCOL_PARENT_NETNS="+own)
		output, runErr := cmd.CombinedOutput()
		t.Logf("isolated protocol output:\n%s", output)
		if after := tunNetworkSnapshot(t); !reflect.DeepEqual(before, after) {
			t.Error("host network snapshot changed during protocol test")
		}
		if runErr != nil {
			t.Fatalf("isolated protocol test failed: %v", runErr)
		}
		if strings.Contains(string(output), "--- SKIP:") {
			t.Fatal("isolated protocol test skipped a required case")
		}
		for _, name := range []string{"naive-h3-direct/main", "naive-h3-direct/latency"} {
			if !strings.Contains(string(output), "--- PASS: TestProtocolNamespaceTraffic/"+name+" (") {
				t.Fatalf("isolated protocol test did not pass required case %q", name)
			}
		}
		t.Log("host interfaces, IPv4/IPv6 routes/rules and resolver file unchanged")
		return
	}
	if own == parent {
		t.Fatal("refusing protocol test in parent network namespace")
	}
	interfaces, err := net.Interfaces()
	if err != nil {
		t.Fatal(err)
	}
	if len(interfaces) != 1 || interfaces[0].Name != "lo" {
		t.Fatal("refusing protocol test: namespace must initially contain only loopback")
	}
	for _, family := range []string{"-4", "-6"} {
		if routes := tunIP(t, family, "route", "show", "table", "all"); routes != "" {
			t.Fatalf("refusing protocol test: namespace has routes: %s", routes)
		}
	}
	tunIP(t, "link", "set", "lo", "up")
	bin, err := filepath.Abs("../../build/bin/core/sing-box")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(bin); err != nil {
		t.Fatal(err)
	}
	t.Run("naive-h3-direct", func(t *testing.T) {
		protocolTraffic(t, bin, protocolCertificates(t), "naive-h3-direct")
	})
}
