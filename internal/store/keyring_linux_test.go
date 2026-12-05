package store

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

func TestLockedKeyringPreservesCiphertext(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, "profiles.json")
	b := []byte(`{"app":"NextBox","encrypted":true,"kdf":"LINUX-SECRET-SERVICE-AES256GCM","keyRef":"missing-test-reference","iv":"","data":"ciphertext"}`)
	os.WriteFile(p, b, 0600)
	t.Setenv("DBUS_SESSION_BUS_ADDRESS", "unix:path=/nonexistent/nextbox-test-bus")
	s, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	if !s.Locked() || s.Encryption() != EncryptKeyring || s.LockReason() == "" {
		t.Fatal("missing keyring did not lock")
	}
	if err = s.SetEncryption(EncryptPassword, "new-password"); err == nil {
		t.Fatal("locked ciphertext converted")
	}
	s.Flush()
	after, _ := os.ReadFile(p)
	if !bytes.Equal(b, after) {
		t.Fatal("ciphertext changed")
	}
}

func TestDesktopKeyringRoundTrip(t *testing.T) {
	if os.Getenv("NEXTBOX_TEST_DESKTOP_KEYRING") != "1" {
		t.Skip("requires an unlocked disposable/authorized desktop keyring")
	}
	dir := t.TempDir()
	s, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	g, err := s.AddGroup(Group{Name: "keyring-fixture"})
	if err != nil {
		t.Fatal(err)
	}
	if err = s.SetEncryption(EncryptKeyring, ""); err != nil {
		t.Fatal(err)
	}
	ref := s.keyRef
	t.Cleanup(func() { exec.Command("secret-tool", "clear", "application", "nextbox", "key-id", ref).Run() })
	r, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	if r.Locked() {
		t.Fatal(r.LockReason())
	}
	if got, ok := r.Group(g.ID); !ok || got.Name != g.Name {
		t.Fatal("profile lost")
	}
	if err = r.SetEncryption(EncryptPassword, "fixture-password"); err != nil {
		t.Fatal(err)
	}
	r, err = Open(dir)
	if err != nil || !r.Locked() {
		t.Fatal("password reopen", err)
	}
	if err = r.Unlock("incorrect"); err == nil {
		t.Fatal("wrong password accepted")
	}
	if err = r.Unlock("fixture-password"); err != nil {
		t.Fatal(err)
	}
}
