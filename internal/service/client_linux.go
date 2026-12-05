package service

import (
	"context"
	"encoding/json"
	"errors"
	"github.com/godbus/dbus/v5"
	"time"
)

var ErrNotRunning = errors.New("Ubuntu TUN 服务不可用，请安装完整 deb 并检查 nextbox-service")
var ErrNotAllowed = errors.New("当前用户尚未授权使用 Ubuntu TUN 服务")
var ClientVersion = "dev"

func systemObject() (dbus.BusObject, error) {
	c, err := dbus.SystemBus()
	if err != nil {
		return nil, ErrNotRunning
	}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	var owner string
	if err = c.BusObject().CallWithContext(ctx, "org.freedesktop.DBus.GetNameOwner", 0, BusName).Store(&owner); err != nil {
		return nil, ErrNotRunning
	}
	var uid uint32
	if err = c.BusObject().CallWithContext(ctx, "org.freedesktop.DBus.GetConnectionUnixUser", 0, owner).Store(&uid); err != nil || uid != 0 {
		return nil, errors.New("service bus name is not owned by root")
	}
	return c.Object(owner, BusPath), nil
}
func LinuxHello(ctx context.Context) (linuxStatus, error) {
	var st linuxStatus
	o, err := systemObject()
	if err != nil {
		return st, err
	}
	var raw string
	if err = o.CallWithContext(ctx, BusInterface+".Hello", 0).Store(&raw); err != nil {
		return st, err
	}
	err = json.Unmarshal([]byte(raw), &st)
	return st, err
}
func Hello(ctx context.Context) (*Status, error) {
	s, err := LinuxHello(ctx)
	if err != nil {
		return nil, err
	}
	if !s.Authorized {
		return nil, ErrNotAllowed
	}
	return &Status{Version: s.Version, Protocol: s.Protocol, Dir: "/usr/lib/nextbox", CoreHash: s.CoreHash, Running: s.Running}, nil
}
func Authorize(ctx context.Context) error {
	o, err := systemObject()
	if err != nil {
		return err
	}
	return o.CallWithContext(ctx, BusInterface+".AuthorizeCurrentUser", 0).Err
}
func Disable(ctx context.Context) error {
	o, err := systemObject()
	if err != nil {
		return err
	}
	return o.CallWithContext(ctx, BusInterface+".DisableCurrentUser", 0).Err
}
func SetAutostart(context.Context, string, bool) (*Status, error) {
	return nil, errors.New("Ubuntu autostart is managed by the desktop session")
}

type Remote struct {
	generation uint64
	o          dbus.BusObject
	done       chan struct{}
	err        error
}

func StartCore(ctx context.Context, cfg []byte, resources map[string][]byte, log func(string)) (*Remote, error) {
	o, err := systemObject()
	if err != nil {
		return nil, err
	}
	var generation uint64
	if err = o.CallWithContext(ctx, BusInterface+".StartCore", 0, ClientVersion, string(cfg), resources).Store(&generation); err != nil {
		return nil, err
	}
	if generation == 0 {
		return nil, errors.New("invalid service run identifier")
	}
	r := &Remote{o: o, generation: generation, done: make(chan struct{})}
	go func() {
		defer close(r.done)
		var sequence uint64
		for {
			ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			var raw string
			err := o.CallWithContext(ctx, BusInterface+".Poll", 0, r.generation, sequence).Store(&raw)
			cancel()
			if err != nil {
				r.err = errors.New("lost connection to Ubuntu core service")
				return
			}
			var p corePoll
			if json.Unmarshal([]byte(raw), &p) != nil {
				r.err = errors.New("invalid service response")
				return
			}
			for _, line := range p.Lines {
				log(line)
			}
			sequence = p.Sequence
			if !p.Running {
				if p.Exit != "" {
					r.err = errors.New(p.Exit)
				}
				return
			}
			time.Sleep(100 * time.Millisecond)
		}
	}()
	return r, nil
}
func (r *Remote) Interrupt() error {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	return r.o.CallWithContext(ctx, BusInterface+".StopCore", 0, r.generation).Err
}
func (r *Remote) Kill() error { return r.Interrupt() }
func (r *Remote) Wait() error { <-r.done; return r.err }
