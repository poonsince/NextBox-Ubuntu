package core

import (
	"context"
	"crypto/ecdh"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/base64"
	"encoding/pem"
	"fmt"
	"io"
	"log"
	"math/big"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"nextbox/internal/config"
	"nextbox/internal/store"
)

// TestLocalProtocolTraffic checks bytes through real local protocol servers.
// Readiness/config acceptance alone is deliberately not considered a pass.
func TestLocalProtocolTraffic(t *testing.T) {
	bin := coreBin(t)
	certs := protocolCertificates(t)
	for _, name := range []string{
		"shadowsocks", "vmess", "vless-ws-tls", "vless-reality",
		"vless-vision-tls", "vless-reality-vision", "trojan", "hysteria2",
		"tuic", "anytls", "http", "socks", "naive-h2", "naive-h3", "shadowtls",
	} {
		t.Run(name, func(t *testing.T) {
			protocolTraffic(t, bin, certs, name)
		})
	}
	// WireGuard runs in TestTUNNamespaceTraffic/wireguard because its UDP
	// listener binds wildcard addresses. CI explicitly enables that suite.
}

func protocolTraffic(t *testing.T, bin string, certs protocolCertFiles, name string) {
	t.Helper()
	if strings.Contains(name, "reality") || strings.Contains(name, "vision") || name == "naive-h3-direct" {
		for _, mode := range []string{"main", "latency"} {
			t.Run(mode, func(t *testing.T) { protocolTrafficMode(t, bin, certs, name, mode) })
		}
		return
	}
	protocolTrafficMode(t, bin, certs, name, "latency")
}

func protocolTrafficMode(t *testing.T, bin string, certs protocolCertFiles, name, mode string) {
	t.Helper()
	var hits atomic.Int64
	want := "nextbox-local-protocol:" + RandomSecret()
	vision := strings.Contains(name, "vision")
	if vision {
		want = strings.Repeat(want, 2048) // Cross TLS records and Vision's initial filtering window.
	}
	target := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		w.Header().Set("Content-Type", "text/plain")
		fmt.Fprint(w, want)
	}))
	if vision {
		target.TLS = protocolTLSConfig(t, certs)
		target.StartTLS()
	} else {
		target.Start()
	}
	t.Cleanup(target.Close)

	serverPort := protocolPort(t, name == "hysteria2" || name == "tuic" || strings.HasPrefix(name, "naive-h3"))
	inbound := map[string]any{"type": name, "listen": "127.0.0.1", "listen_port": serverPort}
	outbound := map[string]any{"type": name, "server": "127.0.0.1", "server_port": serverPort}
	password := RandomSecret()
	uuid := protocolUUID(t)
	serverTLS := map[string]any{"enabled": true, "certificate_path": certs.cert, "key_path": certs.key}
	clientTLS := map[string]any{"enabled": true, "server_name": "localhost", "certificate_path": certs.ca}
	inbounds := []any{inbound}
	var transportOutbound map[string]any
	switch name {
	case "shadowsocks":
		inbound["method"], outbound["method"] = "aes-128-gcm", "aes-128-gcm"
		inbound["password"], outbound["password"] = password, password
	case "vmess", "vless-ws-tls", "vless-reality", "vless-vision-tls", "vless-reality-vision":
		inbound["users"] = []any{map[string]any{"uuid": uuid}}
		outbound["uuid"] = uuid
		if name == "vmess" {
			outbound["security"] = "auto"
		} else {
			inbound["type"], outbound["type"] = "vless", "vless"
			inbound["tls"], outbound["tls"] = serverTLS, clientTLS
			if name == "vless-ws-tls" {
				inbound["transport"] = map[string]any{"type": "ws", "path": "/fixture"}
				outbound["transport"] = map[string]any{"type": "ws", "path": "/fixture"}
			}
			if vision {
				inbound["users"].([]any)[0].(map[string]any)["flow"] = "xtls-rprx-vision"
				outbound["flow"] = "xtls-rprx-vision"
			}
			if strings.Contains(name, "reality") {
				key, err := ecdh.X25519().GenerateKey(rand.Reader)
				if err != nil {
					t.Fatal(err)
				}
				handshake := protocolTLSHandshake(t, certs)
				inbound["tls"] = map[string]any{
					"enabled": true, "server_name": "localhost",
					"reality": map[string]any{
						"enabled": true, "private_key": base64.RawURLEncoding.EncodeToString(key.Bytes()),
						"short_id":  []string{"0123456789abcdef"},
						"handshake": map[string]any{"server": "127.0.0.1", "server_port": handshake.Listener.Addr().(*net.TCPAddr).Port},
					},
				}
				clientTLS["utls"] = map[string]any{"enabled": true, "fingerprint": "chrome"}
				clientTLS["reality"] = map[string]any{"enabled": true, "public_key": base64.RawURLEncoding.EncodeToString(key.PublicKey().Bytes()), "short_id": "0123456789abcdef"}
			}
		}
	case "trojan", "hysteria2", "tuic", "anytls":
		user := map[string]any{"password": password}
		inbound["users"] = []any{user}
		outbound["password"] = password
		inbound["tls"], outbound["tls"] = serverTLS, clientTLS
		if name == "tuic" {
			user["uuid"], outbound["uuid"] = uuid, uuid
			serverTLS["alpn"], clientTLS["alpn"] = []string{"h3"}, []string{"h3"}
		}
	case "http", "socks", "naive-h2", "naive-h3", "naive-h3-direct":
		inbound["users"] = []any{map[string]any{"username": "fixture", "password": password}}
		outbound["username"], outbound["password"] = "fixture", password
		if name == "naive-h2" || strings.HasPrefix(name, "naive-h3") {
			inbound["type"], outbound["type"] = "naive", "naive"
			inbound["tls"], outbound["tls"] = serverTLS, clientTLS
			// Restrict the server to one transport to prevent fallback
			// from silently passing the wrong Naive variant.
			inbound["network"] = "tcp"
			if strings.HasPrefix(name, "naive-h3") {
				inbound["network"], outbound["quic"] = "udp", true
				// Cronet resolves "localhost" to ::1 itself. Match
				// the IPv4 listener and the certificate's IP SAN.
				clientTLS["server_name"] = "127.0.0.1"
				// Cronet probes IPv6 connectivity. A local SOCKS
				// transport confines every UDP dial to our server,
				// whose route rejects non-loopback destinations.
				if name != "naive-h3-direct" {
					transportPort := protocolPort(t, false)
					inbounds = append(inbounds, map[string]any{"type": "socks", "listen": "127.0.0.1", "listen_port": transportPort})
					transportOutbound = map[string]any{"type": "socks", "tag": "fixture-transport", "server": "127.0.0.1", "server_port": transportPort}
					outbound["detour"] = "fixture-transport"
				}
			}
		}
	case "shadowtls":
		// A local TLS 1.3 server supplies the camouflage handshake.
		handshake := protocolTLSHandshake(t, certs)
		inbound["version"], inbound["strict_mode"] = 3, true
		inbound["users"] = []any{map[string]any{"password": password}}
		inbound["handshake"] = map[string]any{"server": "127.0.0.1", "server_port": handshake.Listener.Addr().(*net.TCPAddr).Port}
		inbound["detour"] = "ss-inner"
		ssPassword := RandomSecret()
		inbounds = append(inbounds, map[string]any{
			"type": "shadowsocks", "tag": "ss-inner",
			"method": "aes-128-gcm", "password": ssPassword,
		})
		outbound["type"], outbound["method"], outbound["password"] = "shadowsocks", "aes-128-gcm", ssPassword
		// Exercise NextBox's own ShadowTLS transport expansion.
		outbound["shadowtls"] = map[string]any{
			"version": 3, "password": password, "server_name": "localhost",
		}
	}
	serverAPI := protocolAPI(t)
	serverCfg := map[string]any{
		"log":      map[string]any{"level": "error"},
		"inbounds": inbounds, "outbounds": []any{map[string]any{"type": "direct", "tag": "fixture-direct"}},
		"route": map[string]any{"rules": []any{
			map[string]any{"ip_cidr": []string{"203.0.113.80/32"}, "action": "route", "outbound": "fixture-direct", "override_address": "127.0.0.1", "override_port": target.Listener.Addr().(*net.TCPAddr).Port},
			map[string]any{"ip_cidr": []string{"127.0.0.0/8", "::1/128"}, "invert": true, "action": "reject"},
		}},
		"experimental": map[string]any{"clash_api": map[string]any{
			"external_controller": serverAPI.Addr, "secret": serverAPI.Secret,
		}},
	}
	server := protocolStart(t, bin, serverCfg, serverAPI)

	profile := store.Profile{ID: 1, Name: name, Type: outbound["type"].(string), Outbound: outbound}
	clientAPI := protocolAPI(t)
	mixedPort := protocolPort(t, false)
	settings := store.DefaultSettings()
	// IP-literal destinations require no DNS. Keep even accidental
	// resolver traffic on loopback rather than using public defaults.
	settings.DirectDNS = "udp://127.0.0.1:1"
	var clientCfg map[string]any
	var err error
	if mode == "main" {
		settings.RouteMode, settings.MixedPort = "global", mixedPort
		settings.RemoteDNS = "udp://127.0.0.1:1"
		clientCfg, err = config.Build(config.Input{Settings: settings, Node: &profile, ClashAPI: clientAPI.Addr, Secret: clientAPI.Secret, SkipMissingRuleSets: true})
	} else {
		clientCfg, err = config.BuildTest(settings, []store.Profile{profile}, nil, nil, clientAPI.Addr, clientAPI.Secret, mixedPort)
	}
	if err != nil {
		t.Fatal(err)
	}
	clientCfg["certificate"] = map[string]any{"store": "none", "certificate_path": []string{certs.ca}}
	if name == "naive-h3-direct" {
		// This namespace has no default route or physical interface.
		if outbound["detour"] != nil || transportOutbound != nil {
			t.Fatal("direct Naive HTTP/3 fixture unexpectedly uses a helper outbound")
		}
	}
	if transportOutbound != nil {
		clientCfg["outbounds"] = append(clientCfg["outbounds"].([]any), transportOutbound)
	}
	client := protocolStart(t, bin, clientCfg, clientAPI)
	proxyURL := &url.URL{
		Scheme: "http", Host: "127.0.0.1:" + strconv.Itoa(mixedPort),
		User: url.UserPassword(config.TestUser(profile.ID), clientAPI.Secret),
	}
	if mode == "main" {
		proxyURL.User = nil
	}
	targetURL, err := url.Parse(target.URL)
	if err != nil {
		t.Fatal(err)
	}
	// A documentation address forces the ordinary main routing path through
	// the selected node. Only the local protocol server maps it to the target.
	targetURL.Host = "203.0.113.80:" + targetURL.Port()
	fetch := func() (int, string, error) {
		transport := &http.Transport{Proxy: http.ProxyURL(proxyURL), DisableKeepAlives: true, TLSClientConfig: protocolTLSClientConfig(t, certs)}
		defer transport.CloseIdleConnections()
		httpClient := &http.Client{
			Transport: transport, Timeout: 3 * time.Second,
			CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
		}
		resp, err := httpClient.Get(targetURL.String() + "/through-protocol")
		if err != nil {
			return 0, "", err
		}
		defer resp.Body.Close()
		body, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
		return resp.StatusCode, string(body), err
	}
	status, body, err := fetch()
	if err != nil || status != http.StatusOK || body != want {
		t.Fatalf("protocol response: status=%d body=%q error=%v\nclient: %s\nserver: %s", status, body, err, client.Tail(), server.Tail())
	}
	if hits.Load() != 1 {
		t.Fatalf("target received %d requests, want 1", hits.Load())
	}
	// Stopping the protocol server must prevent the response endpoint
	// from receiving any further request, including through a direct bypass.
	server.Stop()
	status, _, err = fetch()
	if err == nil && status == http.StatusOK {
		t.Fatal("request succeeded after protocol server stopped: possible direct bypass")
	}
	if hits.Load() != 1 {
		t.Fatal("target was reached after protocol server stopped")
	}
	t.Log("exact response body verified; stopped-server control rejected direct bypass")
}

func protocolPort(t *testing.T, udp bool) int {
	t.Helper()
	if udp {
		c, err := net.ListenPacket("udp", "127.0.0.1:0")
		if err != nil {
			t.Fatal(err)
		}
		port := c.LocalAddr().(*net.UDPAddr).Port
		c.Close()
		return port
	}
	port, err := FreePort()
	if err != nil {
		t.Fatal(err)
	}
	return port
}

func protocolAPI(t *testing.T) *API {
	t.Helper()
	return NewAPI("127.0.0.1:"+strconv.Itoa(protocolPort(t, false)), RandomSecret())
}

func protocolStart(t *testing.T, bin string, cfg map[string]any, api *API) *Process {
	t.Helper()
	p, err := Start(context.Background(), bin, t.TempDir(), cfg, api, Options{ReadyTimeout: 5 * time.Second})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(p.Stop)
	return p
}

func protocolUUID(t *testing.T) string {
	t.Helper()
	b := make([]byte, 16)
	if _, err := rand.Read(b); err != nil {
		t.Fatal(err)
	}
	b[6], b[8] = (b[6]&0x0f)|0x40, (b[8]&0x3f)|0x80
	return fmt.Sprintf("%x-%x-%x-%x-%x", b[:4], b[4:6], b[6:8], b[8:10], b[10:])
}

type protocolCertFiles struct{ ca, cert, key string }

func protocolCertificates(t *testing.T) protocolCertFiles {
	t.Helper()
	dir := t.TempDir()
	files := protocolCertFiles{filepath.Join(dir, "ca.pem"), filepath.Join(dir, "server.pem"), filepath.Join(dir, "key.pem")}
	caKey, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	ca := &x509.Certificate{
		SerialNumber: big.NewInt(1), Subject: pkix.Name{CommonName: "NextBox fixture CA"},
		NotBefore: time.Now().Add(-time.Hour), NotAfter: time.Now().Add(time.Hour),
		IsCA: true, BasicConstraintsValid: true, KeyUsage: x509.KeyUsageCertSign,
	}
	leaf := &x509.Certificate{
		SerialNumber: big.NewInt(2), Subject: pkix.Name{CommonName: "localhost"},
		NotBefore: ca.NotBefore, NotAfter: ca.NotAfter,
		DNSNames: []string{"localhost"}, IPAddresses: []net.IP{net.ParseIP("127.0.0.1")},
		KeyUsage: x509.KeyUsageDigitalSignature, ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
	}
	rootDER, err := x509.CreateCertificate(rand.Reader, ca, ca, &caKey.PublicKey, caKey)
	if err != nil {
		t.Fatal(err)
	}
	leafDER, err := x509.CreateCertificate(rand.Reader, leaf, ca, &key.PublicKey, caKey)
	if err != nil {
		t.Fatal(err)
	}
	keyDER, err := x509.MarshalECPrivateKey(key)
	if err != nil {
		t.Fatal(err)
	}
	for path, block := range map[string]*pem.Block{
		files.ca:   {Type: "CERTIFICATE", Bytes: rootDER},
		files.cert: {Type: "CERTIFICATE", Bytes: leafDER},
		files.key:  {Type: "EC PRIVATE KEY", Bytes: keyDER},
	} {
		if err := os.WriteFile(path, pem.EncodeToMemory(block), 0600); err != nil {
			t.Fatal(err)
		}
	}
	return files
}

func protocolTLSConfig(t *testing.T, certs protocolCertFiles) *tls.Config {
	t.Helper()
	pair, err := tls.LoadX509KeyPair(certs.cert, certs.key)
	if err != nil {
		t.Fatal(err)
	}
	return &tls.Config{Certificates: []tls.Certificate{pair}, MinVersion: tls.VersionTLS13, CurvePreferences: []tls.CurveID{tls.X25519}}
}

func protocolTLSClientConfig(t *testing.T, certs protocolCertFiles) *tls.Config {
	t.Helper()
	data, err := os.ReadFile(certs.ca)
	if err != nil {
		t.Fatal(err)
	}
	roots := x509.NewCertPool()
	if !roots.AppendCertsFromPEM(data) {
		t.Fatal("fixture CA is invalid")
	}
	return &tls.Config{RootCAs: roots, ServerName: "localhost", MinVersion: tls.VersionTLS13}
}

func protocolTLSHandshake(t *testing.T, certs protocolCertFiles) *httptest.Server {
	t.Helper()
	handshake := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(http.StatusNoContent) }))
	handshake.Config.ErrorLog = log.New(io.Discard, "", 0) // Reality aborts the camouflage handshake after inspecting it.
	handshake.TLS = protocolTLSConfig(t, certs)
	handshake.StartTLS()
	t.Cleanup(handshake.Close)
	return handshake
}
