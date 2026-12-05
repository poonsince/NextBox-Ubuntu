package vault

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"errors"
)

const KDFKeyring = "LINUX-SECRET-SERVICE-AES256GCM"

func SealKeyring(plain, key []byte, ref string) ([]byte, error) {
	if len(key) != 32 || ref == "" {
		return nil, errors.New("invalid keyring key or reference")
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return nil, err
	}
	iv := make([]byte, gcm.NonceSize())
	if _, err = rand.Read(iv); err != nil {
		return nil, err
	}
	b64 := base64.StdEncoding.EncodeToString
	return json.MarshalIndent(Envelope{App: "NextBox", Encrypted: true, KDF: KDFKeyring, KeyRef: ref,
		IV: b64(iv), Data: b64(gcm.Seal(nil, iv, plain, []byte(KDFKeyring+":"+ref)))}, "", "  ")
}
func OpenKeyring(e Envelope, key []byte) ([]byte, error) {
	if e.KDF != KDFKeyring || e.KeyRef == "" || len(key) != 32 {
		return nil, errors.New("invalid keyring envelope")
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return nil, err
	}
	iv, err := base64.StdEncoding.DecodeString(e.IV)
	if err != nil || len(iv) != gcm.NonceSize() {
		return nil, ErrPassword
	}
	b, err := base64.StdEncoding.DecodeString(e.Data)
	if err != nil {
		return nil, err
	}
	return gcm.Open(nil, iv, b, []byte(KDFKeyring+":"+e.KeyRef))
}
