//go:build linux

package core

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"

	"nextbox/internal/store"
)

// Cancel must end the in-flight probe without starting queued nodes, and must
// release the temporary core while an existing main-core stream stays open.
func TestURLCancellationReleasesTemporaryCoreKeepsMainStream(t *testing.T) {
	bin := coreBin(t)
	probeStarted := make(chan struct{}, 1)
	continueStream := make(chan struct{})
	target := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/stream":
			fmt.Fprintln(w, "before cancellation")
			w.(http.Flusher).Flush()
			select {
			case <-continueStream:
				fmt.Fprintln(w, "after cancellation")
			case <-r.Context().Done():
			}
		case "/probe":
			select {
			case probeStarted <- struct{}{}:
			default:
			}
			<-r.Context().Done()
		default:
			http.NotFound(w, r)
		}
	}))
	defer target.Close()

	mainPort, err := FreePort()
	if err != nil {
		t.Fatal(err)
	}
	cfg, mainAPI := runtimeConfig(t, mainPort)
	mainCore, err := Start(context.Background(), bin, t.TempDir(), cfg, mainAPI, Options{})
	if err != nil {
		t.Fatal(err)
	}
	defer mainCore.Stop()
	mainProxy, _ := url.Parse("http://127.0.0.1:" + strconv.Itoa(mainPort))
	transport := &http.Transport{Proxy: http.ProxyURL(mainProxy)}
	defer transport.CloseIdleConnections()
	client := &http.Client{Transport: transport, Timeout: 15 * time.Second}
	stream, err := client.Get(target.URL + "/stream")
	if err != nil {
		t.Fatal(err)
	}
	defer stream.Body.Close()
	reader := bufio.NewReader(stream.Body)
	if got, err := reader.ReadString('\n'); err != nil || got != "before cancellation\n" {
		t.Fatalf("initial main-core stream: %q, %v", got, err)
	}

	dir := t.TempDir()
	pidFile := filepath.Join(dir, "temporary.pid")
	wrapper := filepath.Join(dir, "sing-box")
	// exec preserves the PID, so /proc can prove the real temporary core exits.
	script := "#!/bin/sh\nprintf '%s\\n' \"$$\" > " + latencyShellQuote(pidFile) + "\nexec " + latencyShellQuote(bin) + " \"$@\"\n"
	if err := os.WriteFile(wrapper, []byte(script), 0700); err != nil {
		t.Fatal(err)
	}
	nodes := []store.Profile{
		{ID: 1, Type: "socks", Outbound: map[string]any{"type": "socks", "server": "127.0.0.1", "server_port": mainPort}},
		{ID: 2, Type: "socks", Outbound: map[string]any{"type": "socks", "server": "127.0.0.1", "server_port": mainPort}},
		{ID: 3, Type: "socks", Outbound: map[string]any{"type": "socks", "server": "127.0.0.1", "server_port": mainPort}},
	}
	s := store.DefaultSettings()
	s.SystemProxy, s.TunEnabled = false, false
	s.TestURL, s.TestTimeout, s.TestConcurrency = target.URL+"/probe", 20000, 1
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	var mu sync.Mutex
	var starts []int64
	var results []LatencyResult
	done := make(chan struct{})
	go func() {
		defer close(done)
		TestURL(ctx, wrapper, filepath.Join(dir, "work"), s, nodes, Progress{
			Start:  func(id int64) { mu.Lock(); starts = append(starts, id); mu.Unlock() },
			Result: func(r LatencyResult) { mu.Lock(); results = append(results, r); mu.Unlock() },
		})
	}()
	select {
	case <-probeStarted:
	case <-done:
		t.Fatal("latency test ended before reaching the local probe")
	case <-time.After(5 * time.Second):
		t.Fatal("latency test did not reach the local probe")
	}
	b, err := os.ReadFile(pidFile)
	if err != nil {
		t.Fatal(err)
	}
	pid, err := strconv.Atoi(strings.TrimSpace(string(b)))
	if err != nil {
		t.Fatal(err)
	}
	listeners := latencyProcessListeners(t, pid)
	if len(listeners) != 2 {
		t.Fatalf("temporary core listeners: got %v, want API and proxy", listeners)
	}
	cancel()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("cancellation did not finish the latency test")
	}
	if err := syscall.Kill(pid, 0); !errors.Is(err, syscall.ESRCH) {
		t.Errorf("temporary core PID %d still exists: %v", pid, err)
	}
	for _, addr := range listeners {
		l, err := net.Listen("tcp", addr)
		if err != nil {
			t.Errorf("temporary listener %s was not released: %v", addr, err)
			continue
		}
		l.Close()
	}
	if _, err := os.Stat(filepath.Join(dir, "work", "config.json")); !os.IsNotExist(err) {
		t.Errorf("temporary secret config persisted: %v", err)
	}
	if err := mainAPI.Ping(context.Background()); err != nil {
		t.Errorf("cancelling latency stopped the main API: %v", err)
	}
	close(continueStream)
	if got, err := reader.ReadString('\n'); err != nil || got != "after cancellation\n" {
		t.Errorf("existing main-core stream was interrupted: %q, %v", got, err)
	}
	if _, err := io.Copy(io.Discard, stream.Body); err != nil {
		t.Errorf("main stream completion: %v", err)
	}
	mu.Lock()
	defer mu.Unlock()
	if fmt.Sprint(starts) != "[1]" {
		t.Errorf("cancelled test started queued nodes: %v", starts)
	}
	if len(results) != 1 || results[0].ID != 1 || results[0].Latency != -1 || !strings.Contains(results[0].Error, "context canceled") {
		t.Errorf("cancelled probe result: %+v", results)
	}
}

// A queued TCP probe must stay unstarted once cancellation is requested, so its
// previous latency can remain untouched by the App's progress consumer.
func TestTCPPingCancellationDoesNotStartQueuedNodes(t *testing.T) {
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer listener.Close()
	port := listener.Addr().(*net.TCPAddr).Port
	var nodes []store.Profile
	for _, id := range []int64{1, 2, 3} {
		nodes = append(nodes, store.Profile{ID: id, Type: "socks", Outbound: map[string]any{"type": "socks", "server": "127.0.0.1", "server_port": port}})
	}
	s := store.DefaultSettings()
	s.TestConcurrency = 1
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	firstStarted, releaseFirst := make(chan struct{}), make(chan struct{})
	var starts []int64
	var results []LatencyResult
	done := make(chan struct{})
	go func() {
		defer close(done)
		TCPPing(ctx, s, nodes, Progress{
			Start: func(id int64) {
				starts = append(starts, id)
				if id == 1 {
					close(firstStarted)
					<-releaseFirst
				}
			},
			Result: func(r LatencyResult) { results = append(results, r) },
		})
	}()
	select {
	case <-firstStarted:
	case <-time.After(time.Second):
		t.Fatal("TCP test did not start")
	}
	cancel()
	close(releaseFirst)
	select {
	case <-done:
	case <-time.After(time.Second):
		t.Fatal("TCP cancellation did not finish")
	}
	if fmt.Sprint(starts) != "[1]" {
		t.Errorf("cancelled TCP test started queued nodes: %v", starts)
	}
	if len(results) != 1 || results[0].ID != 1 || results[0].Latency != -1 || !strings.Contains(results[0].Error, "canceled") {
		t.Errorf("cancelled TCP result: %+v", results)
	}
}

func latencyShellQuote(s string) string { return "'" + strings.ReplaceAll(s, "'", "'\"'\"'") + "'" }

func latencyProcessListeners(t *testing.T, pid int) []string {
	t.Helper()
	fdDir := fmt.Sprintf("/proc/%d/fd", pid)
	fds, err := os.ReadDir(fdDir)
	if err != nil {
		t.Fatal(err)
	}
	inodes := map[string]bool{}
	for _, fd := range fds {
		link, err := os.Readlink(filepath.Join(fdDir, fd.Name()))
		if err == nil && strings.HasPrefix(link, "socket:[") {
			inodes[strings.TrimSuffix(strings.TrimPrefix(link, "socket:["), "]")] = true
		}
	}
	b, err := os.ReadFile(fmt.Sprintf("/proc/%d/net/tcp", pid))
	if err != nil {
		t.Fatal(err)
	}
	var addrs []string
	for _, line := range strings.Split(string(b), "\n") {
		fields := strings.Fields(line)
		if len(fields) < 10 || fields[3] != "0A" || !inodes[fields[9]] {
			continue
		}
		host, portHex, _ := strings.Cut(fields[1], ":")
		if host != "0100007F" {
			t.Fatalf("temporary core exposed non-loopback listener: %s", fields[1])
		}
		port, err := strconv.ParseUint(portHex, 16, 16)
		if err != nil {
			t.Fatal(err)
		}
		addrs = append(addrs, "127.0.0.1:"+strconv.Itoa(int(port)))
	}
	return addrs
}
