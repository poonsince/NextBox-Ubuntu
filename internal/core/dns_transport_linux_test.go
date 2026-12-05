package core

import (
	"bytes"
	"context"
	"crypto/tls"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"io"
	"log"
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

	"golang.org/x/net/dns/dnsmessage"

	"nextbox/internal/config"
	"nextbox/internal/store"
)

func dnsTransportCore(t *testing.T) string {
	t.Helper()
	bin, err := filepath.Abs("../../build/bin/core/sing-box")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(bin); err != nil {
		t.Fatal("required pinned core is unavailable: ", err)
	}
	return bin
}

func dnsTransportSettings() store.Settings {
	s := store.DefaultSettings()
	s.RouteMode, s.BlockAds, s.Scenes, s.Sniff = "direct", false, nil, false
	s.DirectDNS, s.RemoteDNS = "udp://127.0.0.1:1", "udp://127.0.0.1:1"
	return s
}

// This enumerates all generated transport forms, separately from the local
// wire fixtures below. A core check is not evidence of a successful DNS query.
func TestDNSTransportsGeneratedConfig(t *testing.T) {
	bin := dnsTransportCore(t)
	for scheme, typ := range map[string]string{
		"udp": "udp", "tcp": "tcp", "tls": "tls", "quic": "quic", "https": "https", "h3": "h3",
	} {
		t.Run(scheme, func(t *testing.T) {
			s := dnsTransportSettings()
			s.RouteMode = "global"
			s.DirectDNS = scheme + "://127.0.0.1:18531"
			if scheme == "https" || scheme == "h3" {
				s.DirectDNS += "/fixture-dns"
			}
			s.RemoteDNS = s.DirectDNS
			api := protocolAPI(t)
			node := &store.Profile{ID: 1, Name: "unused", Type: "socks", Outbound: map[string]any{"type": "socks", "server": "127.0.0.1", "server_port": 1}}
			cfg, err := config.Build(config.Input{Settings: s, Node: node, ClashAPI: api.Addr, Secret: api.Secret})
			if err != nil {
				t.Fatal(err)
			}
			servers := cfg["dns"].(map[string]any)["servers"].([]any)
			if len(servers) != 2 {
				t.Fatalf("want direct and remote DNS, got %v", servers)
			}
			for _, item := range servers {
				server := item.(map[string]any)
				if server["type"] != typ || server["server"] != "127.0.0.1" || server["server_port"] != 18531 {
					t.Fatalf("transport fields changed: %v", server)
				}
				if (scheme == "https" || scheme == "h3") && server["path"] != "/fixture-dns" {
					t.Fatalf("custom DNS path was lost: %v", server)
				}
			}
			body, err := json.Marshal(cfg)
			if err != nil {
				t.Fatal(err)
			}
			if bytes.Contains(body, []byte(`"insecure":true`)) {
				t.Fatal("generated DNS transport disabled TLS verification")
			}
			ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			defer cancel()
			cmd := exec.CommandContext(ctx, bin, "check", "-c", "stdin")
			cmd.Stdin = bytes.NewReader(body)
			cmd.Dir = t.TempDir()
			if output, err := cmd.CombinedOutput(); err != nil {
				t.Fatalf("fixed core rejected %s: %v\n%s", scheme, err, output)
			}
		})
	}
}

// A unique DNS answer selects a distinct loopback listener for each transport.
// Exact response bytes and fixture query counts prove resolution and traffic.
func TestDNSTransportsLocalTraffic(t *testing.T) {
	bin := dnsTransportCore(t)
	certs := protocolCertificates(t)
	for i, scheme := range []string{"udp", "tcp", "tls", "https"} {
		t.Run(scheme, func(t *testing.T) {
			host := scheme + ".fixture.test"
			answer := [4]byte{127, 0, 0, byte(i + 2)}
			listener, err := net.Listen("tcp", net.JoinHostPort(net.IP(answer[:]).String(), "0"))
			if err != nil {
				t.Fatal(err)
			}
			want := "nextbox-dns:" + RandomSecret()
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
			fixture := dnsTransportFixture(t, scheme, certs, host, answer)
			s := dnsTransportSettings()
			s.DirectDNS = fixture.address
			s.MixedPort = protocolPort(t, false)
			api := protocolAPI(t)
			cfg, err := config.Build(config.Input{Settings: s, ClashAPI: api.Addr, Secret: api.Secret})
			if err != nil {
				t.Fatal(err)
			}
			cfg["certificate"] = map[string]any{"store": "none", "certificate_path": []string{certs.ca}}
			proc := protocolStart(t, bin, cfg, api)
			transport := &http.Transport{Proxy: http.ProxyURL(&url.URL{Scheme: "http", Host: net.JoinHostPort("127.0.0.1", strconv.Itoa(s.MixedPort))}), DisableKeepAlives: true}
			defer transport.CloseIdleConnections()
			client := &http.Client{Transport: transport, Timeout: 3 * time.Second}
			response, err := client.Get("http://" + net.JoinHostPort(host, strconv.Itoa(listener.Addr().(*net.TCPAddr).Port)) + "/resolved")
			if err != nil {
				t.Fatalf("DNS-backed request failed: %v\n%s", err, proc.Tail())
			}
			body, err := io.ReadAll(response.Body)
			response.Body.Close()
			if err != nil || response.StatusCode != http.StatusOK || string(body) != want || hits.Load() != 1 || fixture.queries.Load() == 0 {
				t.Fatalf("resolution/response mismatch: status=%d body=%q target=%d DNS=%d err=%v\n%s", response.StatusCode, body, hits.Load(), fixture.queries.Load(), err, proc.Tail())
			}
			proc.Stop()
			if err := proc.ExitErr(); err != nil {
				t.Fatal("core did not stop normally: ", err)
			}
			t.Logf("%s returned %s and carried exact target bytes; DNS queries=%d", scheme, net.IP(answer[:]), fixture.queries.Load())
		})
	}
}

func TestDNSTLSRejectsUntrustedCertificate(t *testing.T) {
	bin := dnsTransportCore(t)
	certs, otherCA := protocolCertificates(t), protocolCertificates(t)
	for _, scheme := range []string{"tls", "https"} {
		t.Run(scheme, func(t *testing.T) {
			fixture := dnsTransportFixture(t, scheme, certs, "untrusted.fixture.test", [4]byte{127, 0, 0, 1})
			s := dnsTransportSettings()
			s.DirectDNS, s.MixedPort = fixture.address, protocolPort(t, false)
			api := protocolAPI(t)
			cfg, err := config.Build(config.Input{Settings: s, ClashAPI: api.Addr, Secret: api.Secret})
			if err != nil {
				t.Fatal(err)
			}
			cfg["certificate"] = map[string]any{"store": "none", "certificate_path": []string{otherCA.ca}}
			proc := protocolStart(t, bin, cfg, api)
			transport := &http.Transport{Proxy: http.ProxyURL(&url.URL{Scheme: "http", Host: net.JoinHostPort("127.0.0.1", strconv.Itoa(s.MixedPort))}), DisableKeepAlives: true}
			defer transport.CloseIdleConnections()
			client := &http.Client{Transport: transport, Timeout: 2 * time.Second}
			response, err := client.Get("http://untrusted.fixture.test:1/")
			if err == nil {
				response.Body.Close()
				if response.StatusCode == http.StatusOK {
					t.Fatal("untrusted DNS certificate produced a successful request")
				}
			}
			// Stop waits for the child and drains its asynchronous output before
			// checking the certificate error emitted after the proxy response.
			proc.Stop()
			if fixture.queries.Load() != 0 || !strings.Contains(proc.Tail(), "certificate signed by unknown authority") {
				t.Fatalf("DNS failed without proving certificate rejection: queries=%d\n%s", fixture.queries.Load(), proc.Tail())
			}
			if err := proc.ExitErr(); err != nil {
				t.Fatal("core did not stop normally: ", err)
			}
		})
	}
}

type dnsTransportServer struct {
	address string
	queries atomic.Int64
}

func dnsTransportFixture(t *testing.T, scheme string, certs protocolCertFiles, host string, answer [4]byte) *dnsTransportServer {
	t.Helper()
	f := &dnsTransportServer{}
	respond := func(body []byte) ([]byte, error) {
		var query dnsmessage.Message
		if err := query.Unpack(body); err != nil {
			return nil, err
		}
		response := dnsmessage.Message{Header: dnsmessage.Header{ID: query.ID, Response: true, RecursionDesired: query.RecursionDesired, RecursionAvailable: true}, Questions: query.Questions}
		for _, q := range query.Questions {
			if q.Name.String() != host+"." {
				return nil, fmt.Errorf("unexpected DNS name %s", q.Name.String())
			}
			f.queries.Add(1)
			if q.Type == dnsmessage.TypeA {
				response.Answers = append(response.Answers, dnsmessage.Resource{Header: dnsmessage.ResourceHeader{Name: q.Name, Type: q.Type, Class: dnsmessage.ClassINET}, Body: &dnsmessage.AResource{A: answer}})
			}
		}
		return response.Pack()
	}
	if scheme == "https" {
		server := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Path != "/fixture-dns" {
				http.Error(w, "wrong DoH path", http.StatusNotFound)
				return
			}
			var body []byte
			var err error
			if r.Method == http.MethodGet {
				body, err = base64.RawURLEncoding.DecodeString(r.URL.Query().Get("dns"))
			} else if r.Method == http.MethodPost && r.Header.Get("Content-Type") == "application/dns-message" {
				body, err = io.ReadAll(io.LimitReader(r.Body, 65536))
			} else {
				http.Error(w, "invalid DoH request", http.StatusBadRequest)
				return
			}
			if err == nil {
				body, err = respond(body)
			}
			if err != nil {
				http.Error(w, err.Error(), http.StatusBadRequest)
				return
			}
			w.Header().Set("Content-Type", "application/dns-message")
			w.Write(body)
		}))
		server.Config.ErrorLog = log.New(io.Discard, "", 0) // The unknown-CA control deliberately fails its handshake.
		server.TLS = protocolTLSConfig(t, certs)
		server.StartTLS()
		t.Cleanup(server.Close)
		f.address = server.URL + "/fixture-dns"
		return f
	}
	if scheme == "udp" {
		listener, err := net.ListenPacket("udp", "127.0.0.1:0")
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { listener.Close() })
		f.address = "udp://" + listener.LocalAddr().String()
		go func() {
			buffer := make([]byte, 65536)
			for {
				n, peer, err := listener.ReadFrom(buffer)
				if err != nil {
					return
				}
				if response, err := respond(buffer[:n]); err == nil {
					listener.WriteTo(response, peer)
				}
			}
		}()
		return f
	}
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	if scheme == "tls" {
		listener = tls.NewListener(listener, protocolTLSConfig(t, certs))
	}
	t.Cleanup(func() { listener.Close() })
	f.address = scheme + "://" + listener.Addr().String()
	go func() {
		for {
			conn, err := listener.Accept()
			if err != nil {
				return
			}
			go func() {
				defer conn.Close()
				conn.SetDeadline(time.Now().Add(5 * time.Second))
				for {
					var size uint16
					if err := binary.Read(conn, binary.BigEndian, &size); err != nil {
						return
					}
					body := make([]byte, size)
					if _, err := io.ReadFull(conn, body); err != nil {
						return
					}
					response, err := respond(body)
					if err != nil {
						return
					}
					if err := binary.Write(conn, binary.BigEndian, uint16(len(response))); err != nil {
						return
					}
					if _, err := conn.Write(response); err != nil {
						return
					}
				}
			}()
		}
	}()
	return f
}
