package store

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"
)

func TestUnknownEnvelopeRemainsLockedAndUnchanged(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, "profiles.json")
	b := []byte(`{"app":"NextBox","encrypted":true,"kdf":"future-format","data":"secret"}`)
	os.WriteFile(p, b, 0600)
	s, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	if !s.Locked() || s.Encryption() == EncryptPassword {
		t.Fatal("unknown envelope treated as password")
	}
	if err = s.SetEncryption(EncryptNone, ""); err == nil {
		t.Fatal("locked data downgraded")
	}
	s.Flush()
	after, _ := os.ReadFile(p)
	if !bytes.Equal(b, after) {
		t.Fatal("ciphertext overwritten")
	}
}
