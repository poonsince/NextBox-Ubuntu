package core

import (
	"context"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"reflect"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"golang.org/x/net/dns/dnsmessage"

	"nextbox/internal/config"
	"nextbox/internal/store"
)

// Removing useResolver from either builder must send a node's test-only name
// to the global resolver and fail the exact response and resolver assertions.
func TestSubscriptionDNSResolversLocalTraffic(t *testing.T) {
	bin := dnsTransportCore(t)
	for _, mode := range []string{"main", "latency"} {
		t.Run(mode, func(t *testing.T) {
			global := subscriptionDNSFixture(t, nil)
			resolvers := []*subscriptionDNSRecorder{
				subscriptionDNSFixture(t, map[string][4]byte{"node-a.subscription.test": {127, 0, 0, 1}}),
				subscriptionDNSFixture(t, map[string][4]byte{"node-b.subscription.test": {127, 0, 0, 1}}),
			}
			nodes := []store.Profile{
				subscriptionDNSNode(t, bin, 1, 7, "node-a.subscription.test", "subscription-a", nil),
				subscriptionDNSNode(t, bin, 2, 8, "node-b.subscription.test", "subscription-b", nil),
			}
			groups := map[int64]store.GroupDNS{7: {Resolver: resolvers[0].address}, 8: {Resolver: resolvers[1].address}}
			before, _ := json.Marshal(groups)
			s := dnsTransportSettings()
			s.RouteMode, s.MixedPort, s.DirectDNS, s.RemoteDNS = "global", protocolPort(t, false), global.address, global.address
			api := protocolAPI(t)
			var cfg map[string]any
			var err error
			if mode == "main" {
				cfg, err = config.Build(config.Input{Settings: s, Node: &nodes[0], Nodes: nodes, GroupDNS: groups, ClashAPI: api.Addr, Secret: api.Secret})
			} else {
				cfg, err = config.BuildTest(s, nodes, nil, groups, api.Addr, api.Secret, s.MixedPort)
			}
			if err != nil {
				t.Fatal(err)
			}
			proc := protocolStart(t, bin, cfg, api)
			tags := config.NodeTags(nodes)
			for i, node := range nodes {
				proxy := &url.URL{Scheme: "http", Host: net.JoinHostPort("127.0.0.1", strconv.Itoa(s.MixedPort))}
				if mode == "main" {
					if err := api.SelectProxy(context.Background(), config.TagProxy, tags[node.ID]); err != nil {
						t.Fatal(err)
					}
				} else {
					proxy.User = url.UserPassword(config.TestUser(node.ID), api.Secret)
				}
				subscriptionDNSFetch(t, proxy, "203.0.113.80", "subscription-"+string(rune('a'+i)), proc)
				if resolvers[i].queries()[node.Outbound["server"].(string)] == 0 {
					t.Fatalf("node %s did not query its subscription resolver", node.Name)
				}
				for j, resolver := range resolvers {
					wantNames := map[string]bool{nodes[j].Outbound["server"].(string): true}
					for name := range resolver.queries() {
						if !wantNames[name] {
							t.Fatalf("resolver %d received another subscription's name: %v", j, resolver.queries())
						}
					}
				}
			}
			if got := global.queries(); len(got) != 0 {
				t.Fatalf("global DNS received subscription node queries: %v", got)
			}
			if after, _ := json.Marshal(groups); string(after) != string(before) {
				t.Fatal("building or using the core changed subscription DNS settings")
			}
			subscriptionDNSStop(t, proc)
			t.Logf("both nodes returned distinct exact bytes; resolver A=%v B=%v global=%v", resolvers[0].queries(), resolvers[1].queries(), global.queries())
		})
	}
}

// Dropping the selected subscription's Remote override must return the global
// sentinel answer. Editing A must leave B's resolver and remote traffic intact.
func TestSubscriptionDNSRemoteIsolationLocalTraffic(t *testing.T) {
	bin := dnsTransportCore(t)
	const appHost = "application.subscription.test"
	remoteA := subscriptionDNSFixture(t, map[string][4]byte{appHost: {203, 0, 113, 71}})
	remoteB := subscriptionDNSFixture(t, map[string][4]byte{appHost: {203, 0, 113, 72}})
	remoteEditedA := subscriptionDNSFixture(t, map[string][4]byte{appHost: {203, 0, 113, 73}})
	global := subscriptionDNSFixture(t, map[string][4]byte{appHost: {203, 0, 113, 90}})
	resolverA := subscriptionDNSFixture(t, map[string][4]byte{"node-a.subscription.test": {127, 0, 0, 1}})
	resolverB := subscriptionDNSFixture(t, map[string][4]byte{"node-b.subscription.test": {127, 0, 0, 1}})
	resolverEditedA := subscriptionDNSFixture(t, map[string][4]byte{"node-a.subscription.test": {127, 0, 0, 1}})
	resolvers := []*subscriptionDNSRecorder{resolverA, resolverB, resolverEditedA}
	remotes := []*subscriptionDNSRecorder{remoteA, remoteB, remoteEditedA, global}
	// Each remote listens only on 127.0.0.1. Its virtual loopback address is
	// reachable only after the SOCKS fixture rewrites the destination; a
	// direct DNS bypass cannot reach it, and no host route is required.
	virtuals := map[string]*subscriptionDNSRecorder{}
	for i, remote := range remotes {
		u, _ := url.Parse(remote.address)
		virtuals[net.JoinHostPort("127.0.0."+strconv.Itoa(71+i), u.Port())] = remote
	}
	virtual := func(remote *subscriptionDNSRecorder) string {
		for address, candidate := range virtuals {
			if candidate == remote {
				return "udp://" + address
			}
		}
		t.Fatal("remote fixture not registered")
		return ""
	}
	nodes := []store.Profile{
		subscriptionDNSNode(t, bin, 1, 7, "node-a.subscription.test", "subscription-a", virtuals),
		subscriptionDNSNode(t, bin, 2, 8, "node-b.subscription.test", "subscription-b", virtuals),
	}
	groups := map[int64]store.GroupDNS{7: {Resolver: resolverA.address, Remote: virtual(remoteA)}, 8: {Resolver: resolverB.address, Remote: virtual(remoteB)}}
	originalB := groups[8]
	for _, phase := range []struct {
		name     string
		selected int
		editA    bool
		remote   *subscriptionDNSRecorder
		want     [4]byte
	}{
		{"selected-a", 0, false, remoteA, [4]byte{203, 0, 113, 71}},
		{"selected-b", 1, false, remoteB, [4]byte{203, 0, 113, 72}},
		{"edited-a", 0, true, remoteEditedA, [4]byte{203, 0, 113, 73}},
		{"b-after-a-edit", 1, false, remoteB, [4]byte{203, 0, 113, 72}},
	} {
		t.Run(phase.name, func(t *testing.T) {
			if phase.editA {
				groups[7] = store.GroupDNS{Resolver: resolverEditedA.address, Remote: virtual(remoteEditedA)}
			}
			resolverBefore := make([]map[string]int, len(resolvers))
			for i, resolver := range resolvers {
				resolverBefore[i] = resolver.queries()
			}
			before := make([]map[string]int, len(remotes))
			for i, remote := range remotes {
				before[i] = remote.queries()
			}
			s := dnsTransportSettings()
			s.RouteMode, s.MixedPort, s.DirectDNS, s.RemoteDNS = "global", protocolPort(t, false), global.address, virtual(global)
			api := protocolAPI(t)
			cfg, err := config.Build(config.Input{Settings: s, Node: &nodes[phase.selected], Nodes: nodes, GroupDNS: groups, ClashAPI: api.Addr, Secret: api.Secret})
			if err != nil {
				t.Fatal(err)
			}
			// Expose the generated DNS router on loopback without TUN or OS DNS.
			dnsPort := protocolPort(t, false)
			cfg["inbounds"] = append(cfg["inbounds"].([]any), map[string]any{"type": "direct", "tag": "fixture-dns", "listen": "127.0.0.1", "listen_port": dnsPort, "network": "tcp"})
			route := cfg["route"].(map[string]any)
			route["rules"] = append([]any{map[string]any{"inbound": []string{"fixture-dns"}, "action": "hijack-dns"}}, route["rules"].([]any)...)
			proc := protocolStart(t, bin, cfg, api)
			got := subscriptionDNSQuery(t, dnsPort, appHost)
			if got != phase.want {
				t.Fatalf("selected subscription DNS answered %v, want %v\n%s", got, phase.want, proc.Tail())
			}
			proxy := &url.URL{Scheme: "http", Host: net.JoinHostPort("127.0.0.1", strconv.Itoa(s.MixedPort))}
			subscriptionDNSFetch(t, proxy, net.IP(got[:]).String(), "subscription-"+string(rune('a'+phase.selected)), proc)
			for i, remote := range remotes {
				after := remote.queries()
				if remote == phase.remote {
					if after[appHost] <= before[i][appHost] {
						t.Fatal("selected remote received no application query")
					}
				} else if !reflect.DeepEqual(after, before[i]) {
					t.Fatalf("unselected/global remote received DNS: before=%v after=%v", before[i], after)
				}
			}
			selectedResolver := resolverA
			if phase.selected == 1 {
				selectedResolver = resolverB
			} else if phase.editA {
				selectedResolver = resolverEditedA
			}
			for i, resolver := range resolvers {
				after := resolver.queries()
				if resolver == selectedResolver {
					host := nodes[phase.selected].Outbound["server"].(string)
					if after[host] <= resolverBefore[i][host] {
						t.Fatal("selected node did not use its subscription resolver")
					}
				} else if !reflect.DeepEqual(after, resolverBefore[i]) {
					t.Fatalf("unselected subscription resolver changed: before=%v after=%v", resolverBefore[i], after)
				}
			}
			if groups[8] != originalB {
				t.Fatal("editing subscription A changed subscription B")
			}
			subscriptionDNSStop(t, proc)
			t.Logf("selected remote returned %v through its node; other remote/global counters unchanged", got)
		})
	}
	for i, resolver := range resolvers {
		wantHost := []string{"node-a.subscription.test", "node-b.subscription.test", "node-a.subscription.test"}[i]
		if resolver.queries()[wantHost] == 0 {
			t.Fatalf("resolver %d was never used for its node", i)
		}
		for host := range resolver.queries() {
			if host != wantHost {
				t.Fatalf("resolver %d received unrelated query %s", i, host)
			}
		}
	}
}

type subscriptionDNSRecorder struct {
	address string
	mu      sync.Mutex
	names   map[string]int
}

func (f *subscriptionDNSRecorder) queries() map[string]int {
	f.mu.Lock()
	defer f.mu.Unlock()
	out := make(map[string]int, len(f.names))
	for name, count := range f.names {
		out[name] = count
	}
	return out
}

func subscriptionDNSFixture(t *testing.T, records map[string][4]byte) *subscriptionDNSRecorder {
	t.Helper()
	listener, err := net.ListenPacket("udp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { listener.Close() })
	f := &subscriptionDNSRecorder{address: "udp://" + listener.LocalAddr().String(), names: map[string]int{}}
	go func() {
		buffer := make([]byte, 65536)
		for {
			n, peer, err := listener.ReadFrom(buffer)
			if err != nil {
				return
			}
			var query dnsmessage.Message
			if query.Unpack(buffer[:n]) != nil {
				continue
			}
			response := dnsmessage.Message{Header: dnsmessage.Header{ID: query.ID, Response: true, RecursionDesired: query.RecursionDesired, RecursionAvailable: true}, Questions: query.Questions}
			for _, question := range query.Questions {
				name := strings.TrimSuffix(question.Name.String(), ".")
				f.mu.Lock()
				f.names[name]++
				f.mu.Unlock()
				answer, exists := records[name]
				if !exists {
					response.RCode = dnsmessage.RCodeNameError
				} else if question.Type == dnsmessage.TypeA {
					response.Answers = append(response.Answers, dnsmessage.Resource{Header: dnsmessage.ResourceHeader{Name: question.Name, Type: dnsmessage.TypeA, Class: dnsmessage.ClassINET}, Body: &dnsmessage.AResource{A: answer}})
				}
			}
			if data, err := response.Pack(); err == nil {
				listener.WriteTo(data, peer)
			}
		}
	}()
	return f
}

func subscriptionDNSNode(t *testing.T, bin string, id, group int64, host, identity string, remotes map[string]*subscriptionDNSRecorder) store.Profile {
	t.Helper()
	target := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, identity)
	}))
	t.Cleanup(target.Close)
	port, api := protocolPort(t, false), protocolAPI(t)
	rules := []any{map[string]any{"ip_cidr": []string{"203.0.113.0/24"}, "action": "route", "outbound": "fixture-direct", "override_address": "127.0.0.1", "override_port": target.Listener.Addr().(*net.TCPAddr).Port}}
	for address, remote := range remotes {
		virtualHost, virtualPort, _ := net.SplitHostPort(address)
		u, _ := url.Parse(remote.address)
		actualPort, _ := strconv.Atoi(u.Port())
		wantPort, _ := strconv.Atoi(virtualPort)
		rules = append(rules, map[string]any{"ip_cidr": []string{virtualHost + "/32"}, "port": []int{wantPort}, "action": "route", "outbound": "fixture-direct", "override_address": "127.0.0.1", "override_port": actualPort})
	}
	rules = append(rules, map[string]any{"action": "reject"})
	protocolStart(t, bin, map[string]any{
		"log":          map[string]any{"level": "error"},
		"inbounds":     []any{map[string]any{"type": "socks", "listen": "127.0.0.1", "listen_port": port}},
		"outbounds":    []any{map[string]any{"type": "direct", "tag": "fixture-direct"}},
		"route":        map[string]any{"rules": rules},
		"experimental": map[string]any{"clash_api": map[string]any{"external_controller": api.Addr, "secret": api.Secret}},
	}, api)
	return store.Profile{ID: id, GroupID: group, Name: identity, Type: "socks", Outbound: map[string]any{"type": "socks", "server": host, "server_port": port}}
}

func subscriptionDNSFetch(t *testing.T, proxy *url.URL, host, want string, proc *Process) {
	t.Helper()
	transport := &http.Transport{Proxy: http.ProxyURL(proxy), DisableKeepAlives: true}
	defer transport.CloseIdleConnections()
	client := &http.Client{Transport: transport, Timeout: 3 * time.Second}
	response, err := client.Get("http://" + net.JoinHostPort(host, "80") + "/subscription-dns")
	if err != nil {
		t.Fatalf("DNS-backed node traffic failed: %v\n%s", err, proc.Tail())
	}
	defer response.Body.Close()
	body, err := io.ReadAll(io.LimitReader(response.Body, 4096))
	if err != nil || response.StatusCode != http.StatusOK || string(body) != want {
		t.Fatalf("node response status=%d body=%q want=%q err=%v\n%s", response.StatusCode, body, want, err, proc.Tail())
	}
}

func subscriptionDNSQuery(t *testing.T, port int, host string) [4]byte {
	t.Helper()
	name, err := dnsmessage.NewName(host + ".")
	if err != nil {
		t.Fatal(err)
	}
	query := dnsmessage.Message{Header: dnsmessage.Header{ID: 0x51a7, RecursionDesired: true}, Questions: []dnsmessage.Question{{Name: name, Type: dnsmessage.TypeA, Class: dnsmessage.ClassINET}}}
	data, err := query.Pack()
	if err != nil {
		t.Fatal(err)
	}
	conn, err := net.DialTimeout("tcp", net.JoinHostPort("127.0.0.1", strconv.Itoa(port)), time.Second)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	conn.SetDeadline(time.Now().Add(3 * time.Second))
	if err := binary.Write(conn, binary.BigEndian, uint16(len(data))); err != nil {
		t.Fatal(err)
	}
	if _, err := conn.Write(data); err != nil {
		t.Fatal(err)
	}
	var length uint16
	if err := binary.Read(conn, binary.BigEndian, &length); err != nil {
		t.Fatal("DNS response length: ", err)
	}
	data = make([]byte, length)
	if _, err := io.ReadFull(conn, data); err != nil {
		t.Fatal(err)
	}
	var response dnsmessage.Message
	if err := response.Unpack(data); err != nil {
		t.Fatal(err)
	}
	if response.ID != query.ID || response.RCode != dnsmessage.RCodeSuccess || len(response.Answers) != 1 {
		t.Fatalf("unexpected DNS response: %+v", response)
	}
	answer, ok := response.Answers[0].Body.(*dnsmessage.AResource)
	if !ok {
		t.Fatalf("not an A answer: %+v", response.Answers[0])
	}
	return answer.A
}

func subscriptionDNSStop(t *testing.T, proc *Process) {
	t.Helper()
	select {
	case <-proc.Done():
		t.Fatalf("core exited before normal stop: %v", proc.ExitErr())
	default:
	}
	proc.Stop()
	if err := proc.ExitErr(); err != nil {
		t.Fatal("core did not stop normally: ", err)
	}
}
