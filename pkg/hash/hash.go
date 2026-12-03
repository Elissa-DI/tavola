// Package hash wraps bcrypt for password hashing and comparison.
package hash

import "golang.org/x/crypto/bcrypt"

// Cost is the bcrypt cost factor. 12 is a reasonable production default.
const Cost = 12

// Password hashes a plaintext password.
func Password(plain string) (string, error) {
	b, err := bcrypt.GenerateFromPassword([]byte(plain), Cost)
	if err != nil {
		return "", err
	}
	return string(b), nil
}

// Compare reports whether plain matches the bcrypt hash. It runs in constant
// time with respect to the hash, mitigating timing attacks.
func Compare(hashed, plain string) bool {
	return bcrypt.CompareHashAndPassword([]byte(hashed), []byte(plain)) == nil
}
