package core

import (
	"bufio"
	"context"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"nextbox/internal/config"
	"nextbox/internal/store"
)

// The requester stays in an ancestor PID namespace while only the core gets
// a private procfs. Socket lookup still succeeds in their shared net namespace,
// but the core cannot discover the requester's executable by scanning /proc.
func TestProcessIdentityNamespaceTraffic(t *testing.T) {
	if os.Getenv("NEXTBOX_TEST_PROCESS_NAMESPACE") != "1" {
		t.Skip("opt in with NEXTBOX_TEST_PROCESS_NAMESPACE=1")
	}
	own, err := os.Readlink("/proc/self/ns/net")
	if err != nil {
		t.Fatal(err)
	}
	parent := os.Getenv("NEXTBOX_TEST_PROCESS_PARENT_NETNS")
	if parent == "" {
		before := tunNetworkSnapshot(t)
		exe, err := os.Executable()
		if err != nil {
			t.Fatal(err)
		}
		ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
		defer cancel()
		cmd := exec.CommandContext(ctx, "unshare", "--user", "--map-root-user", "--net", exe,
			"-test.run=^TestProcessIdentityNamespaceTraffic$", "-test.v", "-test.timeout=40s")
		cmd.Env = append(os.Environ(), "NEXTBOX_TEST_PROCESS_PARENT_NETNS="+own)
		output, runErr := cmd.CombinedOutput()
		t.Logf("isolated process identity output:\n%s", output)
		if after := tunNetworkSnapshot(t); !reflect.DeepEqual(before, after) {
			t.Error("host network snapshot changed during process identity test")
		}
		if runErr != nil {
			t.Fatalf("isolated process identity test failed: %v", runErr)
		}
		// The compiled child emits ordinary testing output. Do not let a
		// skipped or accidentally removed child case make the outer gate pass.
		if strings.Contains(string(output), "--- SKIP:") {
			t.Fatal("isolated process identity test skipped a required case")
		}
		for _, name := range []string{"known", "unavailable-rule", "unavailable-default"} {
			if !strings.Contains(string(output), "--- PASS: TestProcessIdentityNamespaceTraffic/"+name+" (") {
				t.Fatalf("isolated process identity test did not pass required case %q", name)
			}
		}
		t.Log("host interfaces, IPv4/IPv6 routes/rules and resolver file unchanged")
		return
	}
	if own == parent {
		t.Fatal("refusing process identity test in parent network namespace")
	}
	interfaces, err := net.Interfaces()
	if err != nil {
		t.Fatal(err)
	}
	if len(interfaces) != 1 || interfaces[0].Name != "lo" {
		t.Fatal("refusing process identity test: namespace must initially contain only loopback")
	}
	for _, family := range []string{"-4", "-6"} {
		if routes := tunIP(t, family, "route", "show", "table", "all"); routes != "" {
			t.Fatalf("refusing process identity test: namespace has routes: %s", routes)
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
	for _, name := range []string{"known", "unavailable-rule", "unavailable-default"} {
		t.Run(name, func(t *testing.T) { processIdentityTraffic(t, bin, name) })
	}
}

func processIdentityTraffic(t *testing.T, bin, variant string) {
	t.Helper()
	baseline, nftBefore := tunNetworkSnapshot(t), tunNFT(t)
	executable, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	var nodes []store.Profile
	var inbounds, serverRules []any
	var releaseServerPorts []func()
	wants := map[string]string{}
	for i, name := range []string{"known", "rule", "default"} {
		want := "nextbox-process-identity:" + name + ":" + RandomSecret()
		wants[name] = want
		target := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			fmt.Fprint(w, want)
			w.(http.Flusher).Flush()
			<-r.Context().Done() // Keep the actual routed connection inspectable.
		}))
		t.Cleanup(target.Close)
		port, release := processIdentityReservePort(t)
		releaseServerPorts = append(releaseServerPorts, release)
		inbounds = append(inbounds, map[string]any{
			"type": "socks", "tag": name, "listen": "127.0.0.1", "listen_port": port,
		})
		serverRules = append(serverRules, map[string]any{
			"inbound": []string{name}, "action": "route", "outbound": "direct",
			"override_address": "127.0.0.1", "override_port": target.Listener.Addr().(*net.TCPAddr).Port,
		})
		nodes = append(nodes, store.Profile{ID: int64(i + 1), Name: name, Type: "socks", Outbound: map[string]any{
			"type": "socks", "server": "127.0.0.1", "server_port": port,
		}})
	}
	serverAPIPort, release := processIdentityReservePort(t)
	releaseServerPorts = append(releaseServerPorts, release)
	serverAPI := NewAPI(net.JoinHostPort("127.0.0.1", strconv.Itoa(serverAPIPort)), RandomSecret())
	for _, release := range releaseServerPorts {
		release()
	}
	server := protocolStart(t, bin, map[string]any{
		"log": map[string]any{"level": "error"}, "inbounds": inbounds,
		"outbounds": []any{map[string]any{"type": "direct", "tag": "direct"}},
		"route":     map[string]any{"rules": serverRules, "final": "direct"},
		"experimental": map[string]any{"clash_api": map[string]any{
			"external_controller": serverAPI.Addr, "secret": serverAPI.Secret,
		}},
	}, serverAPI)
	s := store.DefaultSettings()
	s.RouteMode, s.FindProcess, s.BlockAds, s.Scenes = "rule", true, false, nil
	var releaseMixed func()
	s.MixedPort, releaseMixed = processIdentityReservePort(t)
	s.DirectDNS, s.RemoteDNS = "udp://127.0.0.1:1", "udp://127.0.0.1:1"
	s.Rules = []store.Rule{
		{Kind: "process", Values: []string{filepath.Base(executable)}, Target: store.PolicyTarget(1)},
		{Kind: "cidr", Values: []string{"203.0.113.80/32"}, Target: store.PolicyTarget(2)},
	}
	if variant == "unavailable-default" {
		s.Rules[1].Values = []string{"203.0.113.81/32"}
	}
	apiPort, releaseAPI := processIdentityReservePort(t)
	api := NewAPI(net.JoinHostPort("127.0.0.1", strconv.Itoa(apiPort)), RandomSecret())
	cfg, err := config.Build(config.Input{
		Settings: s, Node: &nodes[2], Nodes: nodes, ClashAPI: api.Addr, Secret: api.Secret,
		RuleSetDir: t.TempDir(), SkipMissingRuleSets: true,
		Policies: []config.PolicyInput{
			{Policy: store.Policy{ID: 1, Name: "known-policy", Mode: store.PolicySelect, Selected: nodes[0].ID}, Members: nodes[:1]},
			{Policy: store.Policy{ID: 2, Name: "rule-policy", Mode: store.PolicySelect, Selected: nodes[1].ID}, Members: nodes[1:2]},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	if cfg["route"].(map[string]any)["find_process"] != true {
		t.Fatal("generated config disabled actual process lookup")
	}
	cfg["log"] = map[string]any{"level": "debug", "timestamp": false}
	var logMu sync.Mutex
	var lines []string
	options := Options{ReadyTimeout: 5 * time.Second, OnLog: func(line string) {
		logMu.Lock()
		lines = append(lines, line)
		logMu.Unlock()
	}}
	var p *Process
	var isolated *processIdentityBackend
	releaseMixed()
	releaseAPI()
	if variant == "known" {
		p, err = Start(context.Background(), bin, t.TempDir(), cfg, api, options)
	} else {
		p, isolated, err = processIdentityStartIsolated(t, bin, cfg, api, options)
	}
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(p.Stop)
	if isolated != nil {
		processIdentityAssertProcView(t, isolated.process.Pid, bin)
	}
	conn, err := net.DialTimeout("tcp", net.JoinHostPort("127.0.0.1", strconv.Itoa(s.MixedPort)), 3*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { conn.Close() })
	if err := conn.SetDeadline(time.Now().Add(5 * time.Second)); err != nil {
		t.Fatal(err)
	}
	sourcePort := strconv.Itoa(conn.LocalAddr().(*net.TCPAddr).Port)
	if _, err := fmt.Fprintf(conn, "GET http://203.0.113.80/process-identity HTTP/1.1\r\nHost: 203.0.113.80\r\n\r\n"); err != nil {
		t.Fatal(err)
	}
	response, err := http.ReadResponse(bufio.NewReader(conn), &http.Request{Method: http.MethodGet})
	if err != nil {
		t.Fatalf("read routed response: %v\n%s", err, p.Tail())
	}
	wantName, wantStep := "known", config.StepTag(config.Entries(s)[0])
	if variant == "unavailable-rule" {
		wantName, wantStep = "rule", config.StepTag(config.Entries(s)[1])
	} else if variant == "unavailable-default" {
		wantName, wantStep = "default", config.TagProxy
	}
	body := make([]byte, len(wants[wantName]))
	if _, err := io.ReadFull(response.Body, body); err != nil || response.StatusCode != http.StatusOK || string(body) != wants[wantName] {
		t.Fatalf("routed response: status=%d body=%q error=%v, want outlet %q\n%s", response.StatusCode, body, err, wantName, p.Tail())
	}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	connections, err := api.Connections(ctx)
	if err != nil {
		t.Fatal(err)
	}
	var found *Connection
	for i := range connections.Connections {
		candidate := &connections.Connections[i]
		if candidate.Metadata.SourcePort == sourcePort {
			if found != nil {
				t.Fatal("source port matched multiple live connections")
			}
			found = candidate
		}
	}
	if found == nil {
		t.Fatalf("live requester source port %s missing from connection API", sourcePort)
	}
	var raw Connections
	if err := api.getJSON(ctx, "/connections", &raw); err != nil {
		t.Fatal(err)
	}
	for _, candidate := range raw.Connections {
		if candidate.Metadata.SourcePort == sourcePort {
			t.Logf("raw core processPath=%q; NextBox processPath=%q", candidate.Metadata.ProcessPath, found.Metadata.ProcessPath)
		}
	}
	if !slices.Contains(found.Chains, wantName) || !slices.Contains(found.Chains, wantStep) {
		t.Fatalf("API chains %v do not identify outlet %q and route %q", found.Chains, wantName, wantStep)
	}
	if variant == "known" {
		if found.Metadata.ProcessPath != executable && !(strings.HasPrefix(found.Metadata.ProcessPath, executable+" (") && strings.HasSuffix(found.Metadata.ProcessPath, ")")) {
			t.Fatalf("known requester processPath=%q, want %q", found.Metadata.ProcessPath, executable)
		}
	} else {
		if found.Metadata.ProcessPath != "" {
			t.Fatalf("API invented unavailable process identity: %q", found.Metadata.ProcessPath)
		}
		logMu.Lock()
		logs := strings.Join(lines, "\n")
		logMu.Unlock()
		var failures []string
		for _, line := range strings.Split(logs, "\n") {
			if strings.Contains(line, "find process path:") && strings.Contains(line, "not found") {
				failures = append(failures, line)
			}
		}
		if len(failures) == 0 {
			t.Fatalf("missing real process-path lookup failure in core debug log:\n%s", logs)
		}
		t.Logf("actual lookup evidence: %s", strings.Join(failures, "\n"))
	}
	if _, err := os.Stat(fmt.Sprintf("/proc/%d/exe", os.Getpid())); err != nil {
		t.Fatalf("requester exited before connection inspection: %v", err)
	}
	t.Logf("live source_port=%s processPath=%q outlet=%s chains=%v; requester pid=%d remained alive", sourcePort, found.Metadata.ProcessPath, wantName, found.Chains, os.Getpid())
	conn.Close()
	p.Stop()
	if p.ExitErr() != nil {
		t.Fatalf("core did not stop normally: %v\n%s", p.ExitErr(), p.Tail())
	}
	if isolated != nil && isolated.killed {
		t.Fatal("isolated core required forced termination")
	}
	server.Stop()
	if server.ExitErr() != nil {
		t.Fatalf("fixture server did not stop normally: %v", server.ExitErr())
	}
	if after := tunNetworkSnapshot(t); !reflect.DeepEqual(baseline, after) {
		t.Fatal("namespace network snapshot changed after normal stop")
	}
	if after := tunNFT(t); nftBefore != after {
		t.Fatal("namespace nftables changed after normal stop")
	}
	t.Log("core and fixture server stopped normally; namespace interfaces, routes/rules, resolver and nftables unchanged")
}

// Reserve every pending listener until its core is about to bind it. Merely
// asking for successive free ports can return the same still-unused port.
func processIdentityReservePort(t *testing.T) (int, func()) {
	t.Helper()
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	var once sync.Once
	release := func() { once.Do(func() { listener.Close() }) }
	t.Cleanup(release)
	return listener.Addr().(*net.TCPAddr).Port, release
}

// Keep production lifecycle/API handling while directing Interrupt to the
// actual core, rather than unshare's waiting parent process.
type processIdentityBackend struct {
	Backend
	process *os.Process
	killed  bool
}

func (b *processIdentityBackend) Interrupt() error { return b.process.Signal(os.Interrupt) }
func (b *processIdentityBackend) Kill() error {
	b.killed = true
	b.process.Kill()
	return b.Backend.Kill()
}

func processIdentityStartIsolated(t *testing.T, bin string, cfg map[string]any, api *API, options Options) (*Process, *processIdentityBackend, error) {
	t.Helper()
	dir := t.TempDir()
	wrapper := filepath.Join(dir, "isolated-core")
	quotedBin := "'" + strings.ReplaceAll(bin, "'", "'\\''") + "'"
	script := "#!/bin/sh\nexec unshare --mount --pid --fork --mount-proc --kill-child=SIGKILL " + quotedBin + " \"$@\"\n"
	if err := os.WriteFile(wrapper, []byte(script), 0o700); err != nil {
		return nil, nil, err
	}
	var isolated *processIdentityBackend
	p, err := Start(context.Background(), wrapper, dir, cfg, api, options)
	if err != nil {
		return nil, nil, err
	}
	child := p.b.(*childBackend)
	children, err := os.ReadFile(fmt.Sprintf("/proc/%d/task/%d/children", child.cmd.Process.Pid, child.cmd.Process.Pid))
	if err != nil {
		p.Stop()
		return nil, nil, err
	}
	pids := strings.Fields(string(children))
	if len(pids) != 1 {
		p.Stop()
		return nil, nil, fmt.Errorf("unshare has %d children, want the single isolated core", len(pids))
	}
	pid, err := strconv.Atoi(pids[0])
	if err != nil {
		p.Stop()
		return nil, nil, err
	}
	process, err := os.FindProcess(pid)
	if err != nil {
		p.Stop()
		return nil, nil, err
	}
	isolated = &processIdentityBackend{Backend: p.b, process: process}
	p.b = isolated
	return p, isolated, nil
}

func processIdentityAssertProcView(t *testing.T, pid int, bin string) {
	t.Helper()
	for _, namespace := range []string{"pid", "mnt", "net"} {
		parent, err := os.Readlink("/proc/self/ns/" + namespace)
		if err != nil {
			t.Fatal(err)
		}
		child, err := os.Readlink(fmt.Sprintf("/proc/%d/ns/%s", pid, namespace))
		if err != nil {
			t.Fatal(err)
		}
		if (parent == child) != (namespace == "net") {
			t.Fatalf("unexpected %s namespace relationship: requester=%s core=%s", namespace, parent, child)
		}
		t.Logf("%s namespace: requester=%s core=%s", namespace, parent, child)
	}
	procRoot := fmt.Sprintf("/proc/%d/root/proc", pid)
	coreExe, err := os.Readlink(filepath.Join(procRoot, "1/exe"))
	if err != nil || coreExe != bin {
		t.Fatalf("core private proc PID 1 exe=%q error=%v, want %q", coreExe, err, bin)
	}
	if _, err := os.Stat(filepath.Join(procRoot, strconv.Itoa(os.Getpid()), "exe")); !os.IsNotExist(err) {
		t.Fatalf("requester must be absent from core private proc view: %v", err)
	}
	t.Logf("core private /proc/1/exe=%s; requester /proc/%d/exe is absent from that view", coreExe, os.Getpid())
}
