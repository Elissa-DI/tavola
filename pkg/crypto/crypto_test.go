package crypto

import "testing"

func TestEncryptDecryptRoundTrip(t *testing.T) {
	c, err := NewCipher("a-stable-secret-key-material")
	if err != nil {
		t.Fatalf("NewCipher: %v", err)
	}
	const plain = "JBSWY3DPEHPK3PXP" // a sample base32 TOTP seed
	enc, err := c.Encrypt(plain)
	if err != nil {
		t.Fatalf("Encrypt: %v", err)
	}
	if enc == plain {
		t.Fatal("ciphertext equals plaintext")
	}
	got, err := c.Decrypt(enc)
	if err != nil {
		t.Fatalf("Decrypt: %v", err)
	}
	if got != plain {
		t.Fatalf("round trip mismatch: got %q want %q", got, plain)
	}
}

func TestEncryptIsNondeterministic(t *testing.T) {
	c, _ := NewCipher("key")
	a, _ := c.Encrypt("same")
	b, _ := c.Encrypt("same")
	if a == b {
		t.Fatal("expected distinct ciphertexts (random nonce) for identical plaintext")
	}
}

func TestDecryptRejectsTamperAndWrongKey(t *testing.T) {
	c, _ := NewCipher("key-one")
	enc, _ := c.Encrypt("secret")

	// Tampered ciphertext.
	bad := "A" + enc[1:]
	if _, err := c.Decrypt(bad); err == nil {
		t.Fatal("expected error decrypting tampered ciphertext")
	}

	// Different key must not decrypt.
	other, _ := NewCipher("key-two")
	if _, err := other.Decrypt(enc); err == nil {
		t.Fatal("expected error decrypting with wrong key")
	}

	// Not base64 / too short.
	if _, err := c.Decrypt("not-base64!!"); err == nil {
		t.Fatal("expected error on malformed input")
	}
}
