// Package secret encrypts integration keys before they reach the database.
package secret

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

var ErrDecrypt = errors.New("a saved key can't be decrypted: secret.key doesn't match this database")

type Box struct{ aead cipher.AEAD }

func New(key []byte) (*Box, error) {
	if len(key) != 32 {
		return nil, errors.New("encryption key must be 32 bytes")
	}
	b, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	a, err := cipher.NewGCM(b)
	if err != nil {
		return nil, err
	}
	return &Box{a}, nil
}

// LoadOrCreate reads the key file. It creates one only when mayCreate is true, so a lost
// key is reported instead of being silently replaced by one that can't open saved secrets.
func LoadOrCreate(path string, mayCreate func() (bool, error)) (*Box, error) {
	raw, err := os.ReadFile(path)
	if err == nil {
		key, err := hex.DecodeString(strings.TrimSpace(string(raw)))
		if err != nil {
			return nil, fmt.Errorf("%s is not a valid key file", filepath.Base(path))
		}
		return New(key)
	}
	if !errors.Is(err, os.ErrNotExist) {
		return nil, err
	}
	ok, err := mayCreate()
	if err != nil {
		return nil, err
	}
	if !ok {
		return nil, fmt.Errorf("%s is missing, but the database holds encrypted keys; restore the file from a backup", filepath.Base(path))
	}
	key := make([]byte, 32)
	rand.Read(key)
	f, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	if err != nil {
		return nil, err
	}
	if _, err = f.WriteString(hex.EncodeToString(key) + "\n"); err == nil {
		err = f.Sync()
	}
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		os.Remove(path)
		return nil, err
	}
	return New(key)
}

// Seal encrypts plain and ties it to owner, so a value copied to another record won't open.
func (b *Box) Seal(plain []byte, owner string) []byte {
	nonce := make([]byte, b.aead.NonceSize())
	rand.Read(nonce)
	return b.aead.Seal(nonce, nonce, plain, []byte(owner))
}

func (b *Box) Open(sealed []byte, owner string) ([]byte, error) {
	n := b.aead.NonceSize()
	if len(sealed) < n {
		return nil, ErrDecrypt
	}
	p, err := b.aead.Open(nil, sealed[:n], sealed[n:], []byte(owner))
	if err != nil {
		return nil, ErrDecrypt
	}
	return p, nil
}
