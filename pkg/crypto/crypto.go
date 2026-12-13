// Package crypto provides authenticated symmetric encryption (AES-256-GCM) used
// to protect secrets at rest, such as TOTP seeds. The key is derived once from
// configuration; ciphertext is self-describing (nonce is prepended).
package crypto

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"io"
)

// ErrDecrypt is returned when ciphertext is malformed or authentication fails.
var ErrDecrypt = errors.New("crypto: decryption failed")

// Cipher encrypts and decrypts short secrets with AES-256-GCM.
type Cipher struct{ aead cipher.AEAD }

// NewCipher derives a 256-bit key from the given key material (any length;
// hashed to 32 bytes) and returns a Cipher. Use a strong, secret, stable value.
func NewCipher(keyMaterial string) (*Cipher, error) {
	sum := sha256.Sum256([]byte(keyMaterial))
	block, err := aes.NewCipher(sum[:])
	if err != nil {
		return nil, err
	}
	aead, err := cipher.NewGCM(block)
	if err != nil {
		return nil, err
	}
	return &Cipher{aead: aead}, nil
}

// Encrypt returns base64(nonce || ciphertext) for the given plaintext.
func (c *Cipher) Encrypt(plaintext string) (string, error) {
	nonce := make([]byte, c.aead.NonceSize())
	if _, err := io.ReadFull(rand.Reader, nonce); err != nil {
		return "", err
	}
	out := c.aead.Seal(nonce, nonce, []byte(plaintext), nil)
	return base64.StdEncoding.EncodeToString(out), nil
}

// Decrypt reverses Encrypt.
func (c *Cipher) Decrypt(encoded string) (string, error) {
	raw, err := base64.StdEncoding.DecodeString(encoded)
	if err != nil {
		return "", ErrDecrypt
	}
	ns := c.aead.NonceSize()
	if len(raw) < ns {
		return "", ErrDecrypt
	}
	nonce, ct := raw[:ns], raw[ns:]
	pt, err := c.aead.Open(nil, nonce, ct, nil)
	if err != nil {
		return "", ErrDecrypt
	}
	return string(pt), nil
}
