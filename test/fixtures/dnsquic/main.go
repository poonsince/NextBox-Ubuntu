// dnsquic is an independent UDP-only DoQ/HTTP3 DNS fixture. It is deliberately
// outside the application module so no QUIC server dependencies ship in NextBox.
package main

import (
	"context"
	"crypto/tls"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"os/signal"
	"sync"
	"syscall"
	"time"

	quic "github.com/sagernet/quic-go"
	"github.com/sagernet/quic-go/http3"
	"golang.org/x/net/dns/dnsmessage"
)

type fixture struct {
	name, scheme string
	answer       [4]byte
	mu           sync.Mutex
	encoder      *json.Encoder
}

func (f *fixture) emit(event map[string]any) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if err := f.encoder.Encode(event); err != nil {
		fmt.Fprintln(os.Stderr, "fixture event:", err)
	}
}

func (f *fixture) respond(body []byte) ([]byte, error) {
	var query dnsmessage.Message
	if err := query.Unpack(body); err != nil {
		return nil, err
	}
	if query.Header.Response || len(query.Questions) != 1 {
		return nil, errors.New("fixture expects one DNS question")
	}
	if f.scheme == "quic" && query.ID != 0 {
		return nil, errors.New("DoQ message ID must be zero")
	}
	q := query.Questions[0]
	if q.Name.String() != f.name+"." {
		return nil, fmt.Errorf("unexpected DNS name %s", q.Name.String())
	}
	response := dnsmessage.Message{
		Header:    dnsmessage.Header{ID: query.ID, Response: true, RecursionDesired: query.RecursionDesired, RecursionAvailable: true},
		Questions: query.Questions,
	}
	if q.Type == dnsmessage.TypeA {
		response.Answers = []dnsmessage.Resource{{
			Header: dnsmessage.ResourceHeader{Name: q.Name, Type: q.Type, Class: dnsmessage.ClassINET},
			Body:   &dnsmessage.AResource{A: f.answer},
		}}
	}
	packed, err := response.Pack()
	if err == nil {
		f.emit(map[string]any{"kind": "query", "protocol": f.scheme, "name": q.Name.String(), "type": q.Type})
	}
	return packed, err
}

func (f *fixture) handleHTTP(w http.ResponseWriter, r *http.Request) {
	if r.ProtoMajor != 3 || r.TLS == nil || r.TLS.NegotiatedProtocol != http3.NextProtoH3 {
		http.Error(w, "HTTP/3 is required", http.StatusBadRequest)
		return
	}
	if r.URL.Path != "/fixture-dns" {
		http.Error(w, "wrong DoH path", http.StatusNotFound)
		return
	}
	var body []byte
	var err error
	switch {
	case r.Method == http.MethodGet:
		body, err = base64.RawURLEncoding.DecodeString(r.URL.Query().Get("dns"))
	case r.Method == http.MethodPost && r.Header.Get("Content-Type") == "application/dns-message":
		body, err = io.ReadAll(io.LimitReader(r.Body, 65536))
	default:
		err = errors.New("invalid DoH method or content type")
	}
	if err == nil {
		body, err = f.respond(body)
	}
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	w.Header().Set("Content-Type", "application/dns-message")
	w.Write(body)
}

func (f *fixture) serveDoQ(ctx context.Context, listener *quic.Listener) error {
	for {
		conn, err := listener.Accept(ctx)
		if err != nil {
			return err
		}
		go func() {
			defer conn.CloseWithError(0, "fixture stopped")
			if conn.ConnectionState().TLS.NegotiatedProtocol != "doq" {
				return
			}
			for {
				stream, err := conn.AcceptStream(ctx)
				if err != nil {
					return
				}
				go func() {
					defer stream.Close()
					stream.SetDeadline(time.Now().Add(5 * time.Second))
					var size uint16
					if err := binary.Read(stream, binary.BigEndian, &size); err != nil || size == 0 {
						return
					}
					body := make([]byte, size)
					if _, err := io.ReadFull(stream, body); err != nil {
						return
					}
					body, err := f.respond(body)
					if err != nil {
						fmt.Fprintln(os.Stderr, "DoQ query:", err)
						return
					}
					if err := binary.Write(stream, binary.BigEndian, uint16(len(body))); err == nil {
						stream.Write(body)
					}
				}()
			}
		}()
	}
}

func run() error {
	scheme := flag.String("scheme", "", "quic or h3")
	cert := flag.String("cert", "", "server certificate PEM")
	key := flag.String("key", "", "server private key PEM")
	name := flag.String("name", "", "the only accepted DNS name")
	answer := flag.String("answer", "", "IPv4 answer")
	flag.Parse()
	if (*scheme != "quic" && *scheme != "h3") || *name == "" {
		return errors.New("fixture requires -scheme quic|h3 and -name")
	}
	ip := net.ParseIP(*answer).To4()
	if ip == nil || !net.IP(ip).IsLoopback() {
		return errors.New("fixture answer must be a loopback IPv4 address")
	}
	pair, err := tls.LoadX509KeyPair(*cert, *key)
	if err != nil {
		return err
	}
	tlsConfig := &tls.Config{Certificates: []tls.Certificate{pair}, MinVersion: tls.VersionTLS13}
	packet, err := net.ListenPacket("udp", "127.0.0.1:0")
	if err != nil {
		return err
	}
	defer packet.Close()
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	f := &fixture{name: *name, scheme: *scheme, encoder: json.NewEncoder(os.Stdout)}
	copy(f.answer[:], ip)
	serveErr := make(chan error, 1)
	var closeServer func() error
	address := *scheme + "://" + packet.LocalAddr().String()
	if *scheme == "quic" {
		tlsConfig.NextProtos = []string{"doq"}
		listener, err := quic.Listen(packet, tlsConfig, &quic.Config{})
		if err != nil {
			return err
		}
		closeServer = listener.Close
		go func() { serveErr <- f.serveDoQ(ctx, listener) }()
	} else {
		server := &http3.Server{TLSConfig: tlsConfig, Handler: http.HandlerFunc(f.handleHTTP)}
		closeServer = server.Close
		address += "/fixture-dns"
		go func() { serveErr <- server.Serve(packet) }()
	}
	defer closeServer()
	f.emit(map[string]any{"kind": "ready", "address": address})
	select {
	case <-ctx.Done():
		return nil
	case err := <-serveErr:
		return err
	}
}

func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
