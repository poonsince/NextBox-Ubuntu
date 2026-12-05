package core

import (
	"bufio"
	"context"
	"fmt"
	"net"
	"net/http"
	"strconv"
	"testing"
	"time"

	"nextbox/internal/config"
	"nextbox/internal/store"
)

func switchNamespaceTraffic(t *testing.T, bin string) {
	var nodes []store.Profile
	for i, identity := range []string{"first", "second"} {
		listener, err := net.Listen("tcp", "127.0.0.1:0")
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { listener.Close() })
		go func() {
			for {
				conn, err := listener.Accept()
				if err != nil {
					return
				}
				go func() {
					defer conn.Close()
					conn.SetDeadline(time.Now().Add(10 * time.Second))
					scan := bufio.NewScanner(conn)
					for scan.Scan() {
						fmt.Fprintln(conn, identity+":"+scan.Text())
					}
				}()
			}
		}()
		port, api := protocolPort(t, false), protocolAPI(t)
		protocolStart(t, bin, map[string]any{
			"inbounds":     []any{map[string]any{"type": "socks", "listen": "127.0.0.1", "listen_port": port}},
			"outbounds":    []any{map[string]any{"type": "direct", "tag": "direct"}},
			"route":        map[string]any{"rules": []any{map[string]any{"ip_cidr": []string{"203.0.113.80/32"}, "action": "route", "outbound": "direct", "override_address": "127.0.0.1", "override_port": listener.Addr().(*net.TCPAddr).Port}, map[string]any{"action": "reject"}}},
			"experimental": map[string]any{"clash_api": map[string]any{"external_controller": api.Addr, "secret": api.Secret}},
		}, api)
		nodes = append(nodes, store.Profile{ID: int64(i + 1), Name: identity, Type: "socks", Outbound: map[string]any{"type": "socks", "server": "127.0.0.1", "server_port": port, "bind_interface": "lo"}})
	}
	s := store.DefaultSettings()
	s.RouteMode, s.MixedPort = "global", protocolPort(t, false)
	s.DirectDNS = "udp://127.0.0.1:1"
	api := protocolAPI(t)
	in := config.Input{Settings: s, Node: &nodes[0], Nodes: nodes, ClashAPI: api.Addr, Secret: api.Secret, SkipMissingRuleSets: true}
	cfg, err := config.Build(in)
	if err != nil {
		t.Fatal(err)
	}
	proc := protocolStart(t, bin, cfg, api)
	pid := proc.b.(*childBackend).cmd.Process.Pid
	connect := func() (net.Conn, *bufio.Reader) {
		conn, err := net.DialTimeout("tcp", "127.0.0.1:"+strconv.Itoa(s.MixedPort), time.Second)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { conn.Close() })
		conn.SetDeadline(time.Now().Add(5 * time.Second))
		fmt.Fprint(conn, "CONNECT 203.0.113.80:80 HTTP/1.1\r\nHost: 203.0.113.80:80\r\n\r\n")
		reader := bufio.NewReader(conn)
		response, err := http.ReadResponse(reader, &http.Request{Method: http.MethodConnect})
		if err != nil {
			t.Fatal(err)
		}
		if response.StatusCode != http.StatusOK {
			t.Fatal(response.Status)
		}
		return conn, reader
	}
	exchange := func(conn net.Conn, reader *bufio.Reader, want string) {
		if _, err := fmt.Fprintln(conn, "probe"); err != nil {
			t.Fatal(err)
		}
		if line, err := reader.ReadString('\n'); err != nil || line != want+":probe\n" {
			t.Fatalf("traffic from %s: %q %v", want, line, err)
		}
	}
	first, firstReader := connect()
	exchange(first, firstReader, "first")
	tags := config.NodeTags(in.Switchable())
	if err := api.SelectProxy(context.Background(), config.TagProxy, tags[2]); err != nil {
		t.Fatal(err)
	}
	second, secondReader := connect()
	exchange(second, secondReader, "second")
	exchange(first, firstReader, "first")
	if err := api.SelectProxy(context.Background(), config.TagProxy, tags[1]); err != nil {
		t.Fatal(err)
	}
	exchange(second, secondReader, "second")
	third, thirdReader := connect()
	exchange(third, thirdReader, "first")
	select {
	case <-proc.Done():
		t.Fatal("core exited during switch")
	default:
	}
	if proc.b.(*childBackend).cmd.Process.Pid != pid {
		t.Fatal("core PID changed")
	}
	t.Log("new connections follow selection; existing first/second connections remain usable, core PID unchanged")
}
