package service

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/godbus/dbus/v5"
	"github.com/godbus/dbus/v5/introspect"
	"nextbox/internal/core"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"
)

const BusName = "org.nextbox.Service1"
const BusPath = dbus.ObjectPath("/org/nextbox/Service1")
const BusInterface = "org.nextbox.Service1"
const LinuxProtocol = 2
const LinuxCore = "/usr/lib/nextbox/core/sing-box"
const LinuxState = "/var/lib/nextbox"
const LinuxRuntime = "/run/nextbox"

type linuxStatus struct {
	Version    string `json:"version"`
	Protocol   int    `json:"protocol"`
	CoreHash   string `json:"coreHash"`
	Authorized bool   `json:"authorized"`
	Running    bool   `json:"running"`
	Busy       bool   `json:"busy"`
}
type corePoll struct {
	Running  bool     `json:"running"`
	Lines    []string `json:"lines"`
	Sequence uint64   `json:"sequence"`
	Exit     string   `json:"exit"`
}
type linuxRun struct {
	generation uint64
	owner      linuxOwner
	backend    core.Backend
	done       chan struct{}
	mu         sync.Mutex
	lines      []string
	sequence   uint64
	exit       string
	finished   bool
	stop       sync.Once
}

func (r *linuxRun) stopCore() {
	r.stop.Do(func() {
		r.backend.Interrupt()
		select {
		case <-r.done:
		case <-time.After(5 * time.Second):
			r.backend.Kill()
			<-r.done
		}
	})
}

type linuxServer struct {
	conn          *dbus.Conn
	version, hash string
	mu            sync.Mutex
	run           *linuxRun
}

func FileHash(path string) string {
	b, err := os.ReadFile(path)
	if err != nil {
		return ""
	}
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:])
}
func protectedPath(path string) error {
	st, err := os.Lstat(path)
	if err != nil {
		return err
	}
	u, ok := st.Sys().(*syscall.Stat_t)
	if !ok || u.Uid != 0 || st.Mode()&os.ModeSymlink != 0 || st.Mode().Perm()&0022 != 0 {
		return fmt.Errorf("service resource must be root owned and not writable by users: %s", path)
	}
	return nil
}
func allowedUID(uid uint32) bool {
	p := filepath.Join(LinuxState, "authorized", strconv.FormatUint(uint64(uid), 10))
	if protectedPath(p) != nil {
		return false
	}
	b, err := os.ReadFile(p)
	return err == nil && string(b) == "authorized\n"
}
func (s *linuxServer) Hello(sender dbus.Sender) (string, *dbus.Error) {
	uid, _, err := busIdentity(s.conn, sender)
	if err != nil {
		return "", dbus.MakeFailedError(err)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	st := linuxStatus{Version: s.version, Protocol: LinuxProtocol, CoreHash: s.hash, Authorized: allowedUID(uid)}
	if s.run != nil {
		s.run.mu.Lock()
		st.Running = !s.run.finished
		s.run.mu.Unlock()
		st.Busy = st.Running && (s.run.owner.UID != uid || s.run.owner.Bus != string(sender))
	}
	b, _ := json.Marshal(st)
	return string(b), nil
}
func (s *linuxServer) AuthorizeCurrentUser(sender dbus.Sender) *dbus.Error {
	owner, err := ownerFor(s.conn, sender)
	if err != nil {
		return dbus.MakeFailedError(err)
	}
	if err = authorizePolkit(s.conn, sender); err != nil {
		return dbus.MakeFailedError(err)
	}
	// Re-resolve the actual connection after the interactive prompt.
	current, err := ownerFor(s.conn, sender)
	if err != nil || !owner.same(current) {
		return dbus.MakeFailedError(errors.New("caller session changed during authorization"))
	}
	dir := filepath.Join(LinuxState, "authorized")
	if err = os.MkdirAll(dir, 0700); err != nil {
		return dbus.MakeFailedError(err)
	}
	if err = protectedPath(dir); err != nil {
		return dbus.MakeFailedError(err)
	}
	p := filepath.Join(dir, strconv.FormatUint(uint64(owner.UID), 10))
	if err = os.WriteFile(p+".new", []byte("authorized\n"), 0600); err == nil {
		err = os.Rename(p+".new", p)
	}
	if err != nil {
		return dbus.MakeFailedError(err)
	}
	return nil
}
func (s *linuxServer) DisableCurrentUser(sender dbus.Sender) *dbus.Error {
	uid, _, err := busIdentity(s.conn, sender)
	if err != nil {
		return dbus.MakeFailedError(err)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.run != nil {
		s.run.mu.Lock()
		active := !s.run.finished
		s.run.mu.Unlock()
		if active && (s.run.owner.UID != uid || s.run.owner.Bus != string(sender)) {
			return dbus.MakeFailedError(errors.New("core belongs to another controller"))
		}
		if active {
			s.run.stopCore()
		}
	}
	err = os.Remove(filepath.Join(LinuxState, "authorized", strconv.FormatUint(uint64(uid), 10)))
	if err != nil && !os.IsNotExist(err) {
		return dbus.MakeFailedError(err)
	}
	return nil
}
func (s *linuxServer) StartCore(sender dbus.Sender, version string, configJSON string, resources map[string][]byte) (uint64, *dbus.Error) {
	if version != s.version {
		return 0, dbus.MakeFailedError(errors.New("application/service version mismatch"))
	}
	owner, err := ownerFor(s.conn, sender)
	if err != nil {
		return 0, dbus.MakeFailedError(err)
	}
	if !allowedUID(owner.UID) {
		return 0, dbus.MakeFailedError(ErrNotAllowed)
	}
	if len(configJSON) > 4<<20 || len(resources) > 256 {
		return 0, dbus.MakeFailedError(errors.New("request too large"))
	}
	total := 0
	for name, b := range resources {
		total += len(b)
		if !resourceName(name) || len(b) > 32<<20 || total > 128<<20 {
			return 0, dbus.MakeFailedError(errors.New("invalid or excessive rule resources"))
		}
	}
	var cfg map[string]any
	if json.Unmarshal([]byte(configJSON), &cfg) != nil {
		return 0, dbus.MakeFailedError(errors.New("invalid config JSON"))
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.run != nil {
		s.run.mu.Lock()
		active := !s.run.finished
		s.run.mu.Unlock()
		if active {
			return 0, dbus.MakeFailedError(errors.New("TUN core is already owned by a controller"))
		}
	}
	for _, p := range []string{filepath.Dir(LinuxCore), LinuxCore, filepath.Join(filepath.Dir(LinuxCore), "libcronet.so")} {
		if err = protectedPath(p); err != nil {
			return 0, dbus.MakeFailedError(err)
		}
	}
	work, err := os.MkdirTemp(LinuxRuntime, "core-")
	if err != nil {
		return 0, dbus.MakeFailedError(err)
	}
	started := false
	defer func() {
		if !started {
			os.RemoveAll(work)
		}
	}()
	sets := filepath.Join(work, "rules")
	if err = os.Mkdir(sets, 0700); err != nil {
		return 0, dbus.MakeFailedError(err)
	}
	names, err := SanitizeLinux(cfg, work, sets)
	if err != nil {
		return 0, dbus.MakeFailedError(err)
	}
	for _, name := range names {
		b, ok := resources[name]
		if !ok {
			return 0, dbus.MakeFailedError(errors.New("missing rule resource"))
		}
		if err = os.WriteFile(filepath.Join(sets, name), b, 0600); err != nil {
			return 0, dbus.MakeFailedError(err)
		}
	}
	b, err := json.Marshal(cfg)
	if err != nil {
		return 0, dbus.MakeFailedError(errors.New("cannot encode configuration"))
	}
	generation := uint64(1)
	if s.run != nil {
		generation = s.run.generation + 1
	}
	r := &linuxRun{owner: owner, generation: generation, done: make(chan struct{})}
	redact := secretRedactor(cfg)
	r.backend, err = core.StartChild(LinuxCore, work, b, func(line string) {
		r.mu.Lock()
		defer r.mu.Unlock()
		r.sequence++
		r.lines = append(r.lines, redact(line))
		if len(r.lines) > 500 {
			r.lines = r.lines[len(r.lines)-500:]
		}
	})
	if err != nil {
		return 0, dbus.MakeFailedError(errors.New("cannot start packaged core"))
	}
	s.run = r
	started = true
	go func() {
		err := r.backend.Wait()
		r.mu.Lock()
		r.finished = true
		if err != nil {
			r.exit = "core exited unsuccessfully"
		}
		r.mu.Unlock()
		os.RemoveAll(work)
		close(r.done)
	}()
	go func() {
		tick := time.NewTicker(time.Second)
		defer tick.Stop()
		for {
			select {
			case <-r.done:
				return
			case <-tick.C:
				if !sessionAlive(s.conn, r.owner) {
					r.stopCore()
					return
				}
			}
		}
	}()
	return generation, nil
}
func (s *linuxServer) owned(sender dbus.Sender, generation uint64) (*linuxRun, error) {
	uid, _, err := busIdentity(s.conn, sender)
	if err != nil {
		return nil, err
	}
	if !allowedUID(uid) {
		return nil, ErrNotAllowed
	}
	return s.ownedRun(uid, sender, generation)
}

func (s *linuxServer) ownedRun(uid uint32, sender dbus.Sender, generation uint64) (*linuxRun, error) {
	if s.run == nil {
		return nil, nil
	}
	if s.run.owner.UID != uid || s.run.owner.Bus != string(sender) {
		return nil, errors.New("core belongs to another controller")
	}
	if generation == 0 || generation != s.run.generation {
		return nil, errors.New("core run is no longer current")
	}
	return s.run, nil
}
func (s *linuxServer) StopCore(sender dbus.Sender, generation uint64) *dbus.Error {
	s.mu.Lock()
	defer s.mu.Unlock()
	r, err := s.owned(sender, generation)
	if err != nil {
		return dbus.MakeFailedError(err)
	}
	if r != nil {
		r.stopCore()
	}
	return nil
}
func (s *linuxServer) Poll(sender dbus.Sender, generation uint64, after uint64) (string, *dbus.Error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	r, err := s.owned(sender, generation)
	if err != nil {
		return "", dbus.MakeFailedError(err)
	}
	p := corePoll{Lines: []string{}}
	if r != nil {
		r.mu.Lock()
		defer r.mu.Unlock()
		p.Running = !r.finished
		p.Sequence = r.sequence
		p.Exit = r.exit
		start := r.sequence - uint64(len(r.lines))
		if after > start {
			start = after
		}
		if start < r.sequence {
			p.Lines = append(p.Lines, r.lines[len(r.lines)-int(r.sequence-start):]...)
		}
	}
	b, _ := json.Marshal(p)
	return string(b), nil
}
func secretRedactor(cfg any) func(string) string {
	var secrets []string
	var collect func(any)
	collect = func(v any) {
		switch value := v.(type) {
		case string:
			if value != "" {
				secrets = append(secrets, value)
			}
		case []any:
			for _, item := range value {
				collect(item)
			}
		}
	}
	var walk func(any)
	walk = func(v any) {
		switch m := v.(type) {
		case map[string]any:
			for k, x := range m {
				if strings.Contains(k, "password") || strings.Contains(k, "secret") || strings.Contains(k, "private_key") || strings.Contains(k, "token") || k == "uuid" || k == "username" || k == "pre_shared_key" {
					collect(x)
				}
				walk(x)
			}
		case []any:
			for _, x := range m {
				walk(x)
			}
		}
	}
	walk(cfg)
	// Replace longer credentials first so a shared prefix cannot expose a suffix.
	sort.Slice(secrets, func(i, j int) bool { return len(secrets[i]) > len(secrets[j]) })
	return func(line string) string {
		for _, secret := range secrets {
			line = strings.ReplaceAll(line, secret, "[redacted]")
		}
		return line
	}
}
func RunLinux(ctx context.Context, version string) error {
	if os.Geteuid() != 0 {
		return errors.New("nextbox-service must be started by systemd as root")
	}
	// Never pass GUI environment or arbitrary library paths to the core.
	os.Clearenv()
	os.Setenv("PATH", "/usr/sbin:/usr/bin:/sbin:/bin")
	os.Setenv("HOME", LinuxState)
	for _, dir := range []string{LinuxState, LinuxRuntime} {
		if err := os.MkdirAll(dir, 0700); err != nil {
			return err
		}
		if err := protectedPath(dir); err != nil {
			return err
		}
	}
	conn, err := dbus.ConnectSystemBus()
	if err != nil {
		return err
	}
	defer conn.Close()
	s := &linuxServer{conn: conn, version: version, hash: FileHash(LinuxCore)}
	if err = conn.Export(s, BusPath, BusInterface); err != nil {
		return err
	}
	conn.Export(introspect.NewIntrospectable(&introspect.Node{Interfaces: []introspect.Interface{{Name: BusInterface, Methods: introspect.Methods(s)}}}), BusPath, "org.freedesktop.DBus.Introspectable")
	reply, err := conn.RequestName(BusName, dbus.NameFlagDoNotQueue)
	if err != nil {
		return err
	}
	if reply != dbus.RequestNameReplyPrimaryOwner {
		return errors.New("service bus name already owned")
	}
	if err = conn.AddMatchSignal(dbus.WithMatchInterface("org.freedesktop.DBus"), dbus.WithMatchMember("NameOwnerChanged")); err != nil {
		return err
	}
	signals := make(chan *dbus.Signal, 16)
	conn.Signal(signals)
	defer func() {
		s.mu.Lock()
		defer s.mu.Unlock()
		if s.run != nil {
			s.run.stopCore()
		}
	}()
	for {
		select {
		case <-ctx.Done():
			return nil
		case sig := <-signals:
			if sig == nil {
				return errors.New("system bus disconnected")
			}
			if len(sig.Body) != 3 {
				continue
			}
			name, _ := sig.Body[0].(string)
			next, _ := sig.Body[2].(string)
			if next == "" {
				s.mu.Lock()
				if s.run != nil && s.run.owner.Bus == name {
					s.run.stopCore()
				}
				s.mu.Unlock()
			}
		}
	}
}
