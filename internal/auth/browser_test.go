package auth

import (
	"bytes"
	"crypto/aes"
	"crypto/cipher"
	"crypto/pbkdf2"
	"crypto/sha1"
	"crypto/sha256"
	"testing"
)

// encryptV10 mimics Chromium's macOS cookie encryption.
func encryptV10(t *testing.T, key, plain []byte) []byte {
	t.Helper()
	pad := aes.BlockSize - len(plain)%aes.BlockSize
	plain = append(append([]byte(nil), plain...), bytes.Repeat([]byte{byte(pad)}, pad)...)
	block, err := aes.NewCipher(key)
	if err != nil {
		t.Fatal(err)
	}
	enc := make([]byte, len(plain))
	cipher.NewCBCEncrypter(block, bytes.Repeat([]byte{' '}, aes.BlockSize)).CryptBlocks(enc, plain)
	return append([]byte("v10"), enc...)
}

func TestDecrypt(t *testing.T) {
	key, _ := pbkdf2.Key(sha1.New, "secret", []byte("saltysalt"), 1003, 16)
	const value = "eyJ0eXAiOiJKV1Qi.session.value"
	host := sha256.Sum256([]byte(".leetcode.com"))

	tests := []struct {
		name      string
		plain     []byte
		dbVersion int
	}{
		{"legacy db", []byte(value), 23},
		{"db v24 strips host hash prefix", append(host[:], value...), 24},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got, err := decrypt(key, rawCookie{enc: encryptV10(t, key, tc.plain)}, tc.dbVersion)
			if err != nil || got != value {
				t.Fatalf("decrypt = %q, %v; want %q", got, err, value)
			}
		})
	}

	t.Run("wrong key is rejected", func(t *testing.T) {
		wrong, _ := pbkdf2.Key(sha1.New, "nope", []byte("saltysalt"), 1003, 16)
		if got, err := decrypt(wrong, rawCookie{enc: encryptV10(t, key, []byte(value))}, 23); err == nil {
			t.Fatalf("expected error, got %q", got)
		}
	})
	t.Run("unencrypted value passes through", func(t *testing.T) {
		if got, err := decrypt(key, rawCookie{plain: "abc"}, 24); err != nil || got != "abc" {
			t.Fatalf("got %q, %v", got, err)
		}
	})
}
