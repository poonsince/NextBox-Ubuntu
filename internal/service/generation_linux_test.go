package service

import (
	"context"
	"errors"
	"testing"

	"github.com/godbus/dbus/v5"
)

type runBoundObject struct {
	dbus.BusObject
	t *testing.T
}

func (o runBoundObject) CallWithContext(_ context.Context, method string, _ dbus.Flags, args ...any) *dbus.Call {
	o.t.Helper()
	if method != BusInterface+".StopCore" || len(args) != 1 || args[0] != uint64(17) {
		return &dbus.Call{Err: errors.New("stop did not identify its original run")}
	}
	return &dbus.Call{}
}

func TestLinuxRemoteStopIdentifiesOriginalRun(t *testing.T) {
	r := &Remote{o: runBoundObject{t: t}, generation: 17}
	if err := r.Interrupt(); err != nil {
		t.Fatal(err)
	}
	if err := r.Kill(); err != nil {
		t.Fatal(err)
	}
}

func TestLinuxRunGenerationPreventsStaleControl(t *testing.T) {
	owner := linuxOwner{UID: 1000, Session: "session-one", Bus: ":1.10"}
	first := &linuxRun{owner: owner, generation: 1}
	s := &linuxServer{run: first}
	if got, err := s.ownedRun(owner.UID, dbus.Sender(owner.Bus), 1); err != nil || got != first {
		t.Fatalf("owner cannot access its run: %v", err)
	}
	second := &linuxRun{owner: owner, generation: 2, lines: []string{"new run log"}}
	s.run = second
	for _, generation := range []uint64{0, 1, 3} {
		if got, err := s.ownedRun(owner.UID, dbus.Sender(owner.Bus), generation); err == nil || got != nil {
			t.Fatalf("stale generation %d obtained replacement run", generation)
		}
	}
	for _, other := range []linuxOwner{{UID: 1001, Bus: owner.Bus}, {UID: owner.UID, Bus: ":1.11"}} {
		if got, err := s.ownedRun(other.UID, dbus.Sender(other.Bus), 2); err == nil || got != nil {
			t.Fatal("another controller obtained the current run")
		}
	}
	if got, err := s.ownedRun(owner.UID, dbus.Sender(owner.Bus), 2); err != nil || got != second {
		t.Fatalf("current owner cannot access replacement run: %v", err)
	}
}
