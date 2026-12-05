//go:build linux

package core

import (
	"bufio"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"nextbox/internal/config"
)

func dnsQUICBinary(t *testing.T) string {
	t.Helper()
	if os.Getenv("NEXTBOX_TEST_DNS_QUIC") != "1" {
		t.Skip("set NEXTBOX_TEST_DNS_QUIC=1 and run scripts/test-dns-quic-linux.sh for the independent QUIC DNS fixtures")
	}
	path := os.Getenv("NEXTBOX_TEST_DNS_QUIC_FIXTURE")
	if path == "" {
		t.Fatal("NEXTBOX_TEST_DNS_QUIC=1 requires NEXTBOX_TEST_DNS_QUIC_FIXTURE; run scripts/test-dns-quic-linux.sh")
	}
	path, err := filepath.Abs(path)
	if err != nil {
		t.Fatal(err)
	}
	info, err := os.Stat(path)
	if err != nil || info.IsDir() || info.Mode().Perm()&0111 == 0 {
		t.Fatalf("required QUIC DNS fixture is not executable: %s (%v)", path, err)
	}
	return path
}

// The fixture listens only on UDP. A distinct DNS answer and exact HTTP bytes
// prove that DoQ or HTTP/3 resolution carried the request to the chosen target.
func TestDNSQUICTransportsLocalTraffic(t *testing.T) {
	fixtureBin, core := dnsQUICBinary(t), dnsTransportCore(t)
	certs := protocolCertificates(t)
	for i, scheme := range []string{"quic", "h3"} {
		t.Run(scheme, func(t *testing.T) {
			host, answer := scheme+".quic-fixture.test", "127.0.0."+strconv.Itoa(i+6)
			listener, err := net.Listen("tcp", net.JoinHostPort(answer, "0"))
			if err != nil {
				t.Fatal(err)
			}
			want := "nextbox-quic-dns:" + RandomSecret()
			var hits atomic.Int64
			target := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.Host != net.JoinHostPort(host, strconv.Itoa(listener.Addr().(*net.TCPAddr).Port)) {
					t.Errorf("target Host = %q", r.Host)
				}
				hits.Add(1)
				fmt.Fprint(w, want)
			}))
			target.Listener.Close()
			target.Listener = listener
			target.Start()
			defer target.Close()
			fixture := startDNSQUICFixture(t, fixtureBin, scheme, certs, host, answer)
			s := dnsTransportSettings()
			s.DirectDNS, s.MixedPort = fixture.address, protocolPort(t, false)
			api := protocolAPI(t)
			cfg, err := config.Build(config.Input{Settings: s, ClashAPI: api.Addr, Secret: api.Secret})
			if err != nil {
				t.Fatal(err)
			}
			cfg["certificate"] = map[string]any{"store": "none", "certificate_path": []string{certs.ca}}
			proc := protocolStart(t, core, cfg, api)
			transport := &http.Transport{Proxy: http.ProxyURL(&url.URL{Scheme: "http", Host: net.JoinHostPort("127.0.0.1", strconv.Itoa(s.MixedPort))}), DisableKeepAlives: true}
			defer transport.CloseIdleConnections()
			client := &http.Client{Transport: transport, Timeout: 4 * time.Second}
			response, err := client.Get("http://" + net.JoinHostPort(host, strconv.Itoa(listener.Addr().(*net.TCPAddr).Port)) + "/resolved")
			if err != nil {
				t.Fatalf("QUIC DNS-backed request failed: %v\n%s\nfixture: %s", err, proc.Tail(), fixture.logs())
			}
			body, err := io.ReadAll(response.Body)
			response.Body.Close()
			if err != nil || response.StatusCode != http.StatusOK || string(body) != want || hits.Load() != 1 {
				t.Fatalf("resolution/response mismatch: status=%d body=%q target=%d err=%v\n%s", response.StatusCode, body, hits.Load(), err, proc.Tail())
			}
			select {
			case event := <-fixture.events:
				if event.Name != host+"." || event.Protocol != scheme {
					t.Fatalf("unexpected DNS fixture event: %+v", event)
				}
			case <-time.After(time.Second):
				t.Fatal("target bytes arrived without a validated QUIC DNS fixture query")
			}
			proc.Stop()
			if err := proc.ExitErr(); err != nil {
				t.Fatal("core did not stop normally: ", err)
			}
			t.Logf("%s resolved %s to %s using UDP-only fixture; exact target bytes verified", scheme, host, answer)
		})
	}
}

func TestDNSQUICRejectsUntrustedCertificate(t *testing.T) {
	fixtureBin, core := dnsQUICBinary(t), dnsTransportCore(t)
	certs, otherCA := protocolCertificates(t), protocolCertificates(t)
	for _, scheme := range []string{"quic", "h3"} {
		t.Run(scheme, func(t *testing.T) {
			var hits atomic.Int64
			target := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				hits.Add(1)
				fmt.Fprint(w, "unexpected DNS certificate bypass")
			}))
			defer target.Close()
			host := "untrusted-" + scheme + ".quic-fixture.test"
			fixture := startDNSQUICFixture(t, fixtureBin, scheme, certs, host, "127.0.0.1")
			s := dnsTransportSettings()
			s.DirectDNS, s.MixedPort = fixture.address, protocolPort(t, false)
			api := protocolAPI(t)
			cfg, err := config.Build(config.Input{Settings: s, ClashAPI: api.Addr, Secret: api.Secret})
			if err != nil {
				t.Fatal(err)
			}
			cfg["certificate"] = map[string]any{"store": "none", "certificate_path": []string{otherCA.ca}}
			proc := protocolStart(t, core, cfg, api)
			transport := &http.Transport{Proxy: http.ProxyURL(&url.URL{Scheme: "http", Host: net.JoinHostPort("127.0.0.1", strconv.Itoa(s.MixedPort))}), DisableKeepAlives: true}
			defer transport.CloseIdleConnections()
			client := &http.Client{Transport: transport, Timeout: 4 * time.Second}
			response, err := client.Get("http://" + net.JoinHostPort(host, strconv.Itoa(target.Listener.Addr().(*net.TCPAddr).Port)) + "/untrusted")
			if err == nil {
				response.Body.Close()
				if response.StatusCode == http.StatusOK {
					t.Error("untrusted QUIC DNS certificate produced a successful request")
				}
			}
			proc.Stop()
			if hits.Load() != 0 || fixture.queries.Load() != 0 || !strings.Contains(proc.Tail(), "certificate signed by unknown authority") {
				t.Fatalf("DNS failed without proving certificate rejection: target=%d DNS=%d\n%s\nfixture: %s", hits.Load(), fixture.queries.Load(), proc.Tail(), fixture.logs())
			}
			if err := proc.ExitErr(); err != nil {
				t.Fatal("core did not stop normally: ", err)
			}
			t.Logf("%s rejected unknown CA before DNS query and target traffic", scheme)
		})
	}
}

type dnsQUICEvent struct {
	Kind     string `json:"kind"`
	Address  string `json:"address"`
	Name     string `json:"name"`
	Protocol string `json:"protocol"`
}

type dnsQUICFixture struct {
	address string
	queries atomic.Int64
	events  chan dnsQUICEvent
	logPath string
}

func (f *dnsQUICFixture) logs() string {
	body, _ := os.ReadFile(f.logPath)
	return string(body)
}

func startDNSQUICFixture(t *testing.T, binary, scheme string, certs protocolCertFiles, host, answer string) *dnsQUICFixture {
	t.Helper()
	f := &dnsQUICFixture{events: make(chan dnsQUICEvent, 16), logPath: filepath.Join(t.TempDir(), "fixture.log")}
	logFile, err := os.Create(f.logPath)
	if err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command(binary, "-scheme", scheme, "-cert", certs.cert, "-key", certs.key, "-name", host, "-answer", answer)
	cmd.Stderr = logFile
	out, err := cmd.StdoutPipe()
	if err != nil {
		logFile.Close()
		t.Fatal(err)
	}
	if err := cmd.Start(); err != nil {
		logFile.Close()
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() { done <- cmd.Wait() }()
	t.Cleanup(func() {
		cmd.Process.Signal(os.Interrupt)
		select {
		case err := <-done:
			if err != nil {
				t.Errorf("QUIC DNS fixture did not stop normally: %v\n%s", err, f.logs())
			}
		case <-time.After(5 * time.Second):
			cmd.Process.Kill()
			<-done
			t.Error("QUIC DNS fixture did not stop after interrupt")
		}
		logFile.Close()
	})
	ready, decodeErr := make(chan string, 1), make(chan error, 1)
	go func() {
		scanner := bufio.NewScanner(out)
		for scanner.Scan() {
			var event dnsQUICEvent
			if err := json.Unmarshal(scanner.Bytes(), &event); err != nil {
				decodeErr <- err
				return
			}
			switch event.Kind {
			case "ready":
				ready <- event.Address
			case "query":
				f.queries.Add(1)
				select {
				case f.events <- event:
				default:
				}
			}
		}
		decodeErr <- scanner.Err()
	}()
	select {
	case f.address = <-ready:
	case err := <-decodeErr:
		t.Fatalf("QUIC DNS fixture closed before readiness: %v\n%s", err, f.logs())
	case <-time.After(5 * time.Second):
		t.Fatalf("QUIC DNS fixture readiness timed out\n%s", f.logs())
	}
	return f
}
