// Package secret generates cryptographically-random values: opaque tokens for
// links (password resets) and human-typable temporary passwords.
package secret

import (
	"crypto/rand"
	"encoding/base64"
	"math/big"
)

// Token returns a URL-safe, unguessable token with nBytes of entropy.
func Token(nBytes int) (string, error) {
	if nBytes <= 0 {
		nBytes = 32
	}
	b := make([]byte, nBytes)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(b), nil
}

// tempPasswordAlphabet excludes ambiguous characters (0/O, 1/l/I) so a dictated
// or copied temporary password is easy to type correctly.
const tempPasswordAlphabet = "ABCDEFGHJKLMNPQRSTUVWXYZabcdefghijkmnpqrstuvwxyz23456789"

// TempPassword returns a 12-character temporary password from an unambiguous
// alphabet. It is always meant to be changed on first login.
func TempPassword() (string, error) {
	const n = 12
	out := make([]byte, n)
	max := big.NewInt(int64(len(tempPasswordAlphabet)))
	for i := range out {
		idx, err := rand.Int(rand.Reader, max)
		if err != nil {
			return "", err
		}
		out[i] = tempPasswordAlphabet[idx.Int64()]
	}
	return string(out), nil
}
