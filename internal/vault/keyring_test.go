package vault

import (
	"bytes"
	"testing"
)

func TestKeyringEnvelopeRequiresCorrectKeyAndReference(t *testing.T) {
	key := bytes.Repeat([]byte{7}, 32)
	b, err := SealKeyring([]byte("private node"), key, "test-reference")
	if err != nil {
		t.Fatal(err)
	}
	e, ok := Parse(b)
	if !ok || e.KDF == KDFPBKDF2 || e.KDF == KDFWindows {
		t.Fatal("ambiguous envelope")
	}
	plain, err := OpenKeyring(e, key)
	if err != nil || string(plain) != "private node" {
		t.Fatal("round trip", err)
	}
	if _, err = OpenKeyring(e, bytes.Repeat([]byte{8}, 32)); err == nil {
		t.Fatal("wrong key accepted")
	}
	e.KeyRef = "tampered"
	if _, err = OpenKeyring(e, key); err == nil {
		t.Fatal("reference substitution accepted")
	}
}
