package app

import "testing"

func TestLinuxInstanceKeySeparatesDesktopSessions(t *testing.T) {
	t.Setenv("XDG_SESSION_ID", "session-a")
	t.Setenv("DISPLAY", ":0")
	a := instanceID()
	if instanceID() != a {
		t.Fatal("instance key is not stable within session")
	}
	t.Setenv("XDG_SESSION_ID", "session-b")
	if instanceID() == a {
		t.Fatal("another login session shares controller lock")
	}
	t.Setenv("XDG_SESSION_ID", "session-a")
	t.Setenv("DISPLAY", ":99")
	if instanceID() == a {
		t.Fatal("another X11 display shares controller lock")
	}
	t.Setenv("DISPLAY", ":0.0")
	if instanceID() != a {
		t.Fatal("same X11 display screen alias creates competing controller")
	}
}
