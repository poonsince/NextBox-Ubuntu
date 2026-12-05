package sys

import (
	"context"
	"github.com/godbus/dbus/v5"
	"log"
	"os"
	"time"
)

func OnSessionEnd(fn func()) {
	conn, err := dbus.SessionBus()
	if err != nil {
		log.Print("GNOME session lifecycle unavailable")
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	var path dbus.ObjectPath
	manager := conn.Object("org.gnome.SessionManager", "/org/gnome/SessionManager")
	err = manager.CallWithContext(ctx, "org.gnome.SessionManager.RegisterClient", 0, "org.nextbox.NextBox", os.Getenv("DESKTOP_AUTOSTART_ID")).Store(&path)
	if err != nil {
		log.Print("GNOME session registration unavailable: ", err)
		return
	}
	iface := "org.gnome.SessionManager.ClientPrivate"
	err = conn.AddMatchSignal(dbus.WithMatchObjectPath(path), dbus.WithMatchInterface(iface), dbus.WithMatchSender("org.gnome.SessionManager"))
	if err != nil {
		log.Print("GNOME session subscription unavailable: ", err)
		return
	}
	ch := make(chan *dbus.Signal, 8)
	conn.Signal(ch)
	go func() {
		for sig := range ch {
			if sig == nil {
				return
			}
			if sig.Path != path {
				continue
			}
			client := conn.Object("org.gnome.SessionManager", path)
			switch sig.Name {
			case iface + ".QueryEndSession":
				client.Call(iface+".EndSessionResponse", 0, true, "")
			case iface + ".EndSession":
				fn()
				client.Call(iface+".EndSessionResponse", 0, true, "")
			case iface + ".Stop":
				fn()
				return
			}
		}
	}()
}
