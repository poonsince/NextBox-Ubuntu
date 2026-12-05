// Package keyring uses the desktop Secret Service. Startup lookup never
// unlocks a collection; only an explicit user operation may show a prompt.
package keyring

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"github.com/godbus/dbus/v5"
	"os/exec"
	"strings"
	"time"
)

const destination = "org.freedesktop.secrets"
const iface = "org.freedesktop.Secret.Service"
const servicePath = dbus.ObjectPath("/org/freedesktop/secrets")

var ErrLocked = errors.New("桌面密钥环已锁定、不可用或密钥缺失；请解锁密钥环后重试，原数据保持不变")

func Lookup(ref string, interactive bool) ([]byte, error) {
	if interactive {
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
		defer cancel()
		b, err := exec.CommandContext(ctx, "secret-tool", "lookup", "application", "nextbox", "key-id", ref).Output()
		if err != nil {
			return nil, ErrLocked
		}
		return decode(strings.TrimSpace(string(b)))
	}
	conn, err := dbus.ConnectSessionBus()
	if err != nil {
		return nil, ErrLocked
	}
	defer conn.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	obj := conn.Object(destination, servicePath)
	var unlocked, locked []dbus.ObjectPath
	if err = obj.CallWithContext(ctx, iface+".SearchItems", 0, map[string]string{"application": "nextbox", "key-id": ref}).Store(&unlocked, &locked); err != nil || len(unlocked) != 1 {
		return nil, ErrLocked
	}
	var output dbus.Variant
	var session dbus.ObjectPath
	if err = obj.CallWithContext(ctx, iface+".OpenSession", 0, "plain", dbus.MakeVariant("")).Store(&output, &session); err != nil {
		return nil, ErrLocked
	}
	defer conn.Object(destination, session).Call("org.freedesktop.Secret.Session.Close", 0)
	var secret struct {
		Session     dbus.ObjectPath
		Parameters  []byte
		Value       []byte
		ContentType string
	}
	if err = conn.Object(destination, unlocked[0]).CallWithContext(ctx, "org.freedesktop.Secret.Item.GetSecret", 0, session).Store(&secret); err != nil {
		return nil, ErrLocked
	}
	return decode(string(secret.Value))
}
func decode(s string) ([]byte, error) {
	b, err := base64.StdEncoding.DecodeString(s)
	if err != nil || len(b) != 32 {
		return nil, ErrLocked
	}
	return b, nil
}
func Create() (ref string, key []byte, err error) {
	key = make([]byte, 32)
	id := make([]byte, 16)
	if _, err = rand.Read(key); err != nil {
		return
	}
	if _, err = rand.Read(id); err != nil {
		return
	}
	ref = hex.EncodeToString(id)
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	cmd := exec.CommandContext(ctx, "secret-tool", "store", "--label=NextBox profile encryption", "application", "nextbox", "key-id", ref)
	cmd.Stdin = bytes.NewBufferString(base64.StdEncoding.EncodeToString(key))
	if err = cmd.Run(); err != nil {
		return "", nil, ErrLocked
	}
	return
}
