package service

import (
	"context"
	"errors"
	"github.com/godbus/dbus/v5"
	"time"
)

const loginName = "org.freedesktop.login1"
const loginPath = dbus.ObjectPath("/org/freedesktop/login1")

func busIdentity(conn *dbus.Conn, sender dbus.Sender) (uint32, uint32, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	var uid, pid uint32
	b := conn.BusObject()
	if err := b.CallWithContext(ctx, "org.freedesktop.DBus.GetConnectionUnixUser", 0, string(sender)).Store(&uid); err != nil {
		return 0, 0, err
	}
	if err := b.CallWithContext(ctx, "org.freedesktop.DBus.GetConnectionUnixProcessID", 0, string(sender)).Store(&pid); err != nil {
		return 0, 0, err
	}
	return uid, pid, nil
}
func sessionProps(conn *dbus.Conn, path dbus.ObjectPath) (map[string]dbus.Variant, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	var props map[string]dbus.Variant
	err := conn.Object(loginName, path).CallWithContext(ctx, "org.freedesktop.DBus.Properties.GetAll", 0, "org.freedesktop.login1.Session").Store(&props)
	return props, err
}
func validSession(props map[string]dbus.Variant, uid uint32, active bool) bool {
	var user struct {
		UID  uint32
		Path dbus.ObjectPath
	}
	if dbus.Store([]any{props["User"].Value()}, &user) != nil || user.UID != uid {
		return false
	}
	if props["Remote"].Value() != false || props["Type"].Value() != "x11" || props["Class"].Value() != "user" {
		return false
	}
	if props["State"].Value() == "closing" {
		return false
	}
	return !active || props["Active"].Value() == true
}
func ownerFor(conn *dbus.Conn, sender dbus.Sender) (linuxOwner, error) {
	uid, pid, err := busIdentity(conn, sender)
	if err != nil {
		return linuxOwner{}, err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	obj := conn.Object(loginName, loginPath)
	var path dbus.ObjectPath
	if err = obj.CallWithContext(ctx, loginName+".Manager.GetSessionByPID", 0, pid).Store(&path); err == nil {
		p, e := sessionProps(conn, path)
		if e == nil && validSession(p, uid, true) {
			id, _ := p["Id"].Value().(string)
			return linuxOwner{uid, id, string(sender)}, nil
		}
		return linuxOwner{}, errors.New("caller is not in an active local X11 session")
	}
	// GUI launched by systemd --user may have no PID session. Only a unique
	// active local X11 session of the authenticated UID is acceptable.
	var sessions []struct {
		ID   string
		UID  uint32
		User string
		Seat string
		Path dbus.ObjectPath
	}
	if err = obj.CallWithContext(ctx, loginName+".Manager.ListSessions", 0).Store(&sessions); err != nil {
		return linuxOwner{}, err
	}
	var found string
	for _, s := range sessions {
		if s.UID != uid {
			continue
		}
		p, e := sessionProps(conn, s.Path)
		if e == nil && validSession(p, uid, true) {
			if found != "" {
				return linuxOwner{}, errors.New("ambiguous graphical session")
			}
			found = s.ID
		}
	}
	if found == "" {
		return linuxOwner{}, errors.New("no active local X11 session")
	}
	return linuxOwner{uid, found, string(sender)}, nil
}
func sessionAlive(conn *dbus.Conn, owner linuxOwner) bool {
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	var path dbus.ObjectPath
	if conn.Object(loginName, loginPath).CallWithContext(ctx, loginName+".Manager.GetSession", 0, owner.Session).Store(&path) != nil {
		return false
	}
	p, err := sessionProps(conn, path)
	return err == nil && validSession(p, owner.UID, false)
}
func authorizePolkit(conn *dbus.Conn, sender dbus.Sender) error {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	subject := struct {
		Kind    string
		Details map[string]dbus.Variant
	}{"system-bus-name", map[string]dbus.Variant{"name": dbus.MakeVariant(string(sender))}}
	var result struct {
		Authorized bool
		Challenge  bool
		Details    map[string]string
	}
	err := conn.Object("org.freedesktop.PolicyKit1", "/org/freedesktop/PolicyKit1/Authority").CallWithContext(ctx, "org.freedesktop.PolicyKit1.Authority.CheckAuthorization", 0, subject, "org.nextbox.service.authorize", map[string]string{}, uint32(1), "").Store(&result)
	if err != nil {
		return err
	}
	if !result.Authorized {
		return ErrNotAllowed
	}
	return nil
}
