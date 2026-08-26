package auth

import (
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"fmt"
	"strings"
)

func HashPassword(password string) (string, error) {
	var salt [16]byte
	if _, err := rand.Read(salt[:]); err != nil {
		return "", fmt.Errorf("generate password salt: %w", err)
	}
	digest := derive([]byte(password), salt[:])
	return fmt.Sprintf("v1$%s$%s", base64.RawURLEncoding.EncodeToString(salt[:]), base64.RawURLEncoding.EncodeToString(digest)), nil
}

func VerifyPassword(encoded, password string) bool {
	parts := strings.Split(encoded, "$")
	if len(parts) != 3 || parts[0] != "v1" {
		return false
	}
	salt, err := base64.RawURLEncoding.DecodeString(parts[1])
	if err != nil || len(salt) != 16 {
		return false
	}
	want, err := base64.RawURLEncoding.DecodeString(parts[2])
	if err != nil || len(want) != sha256.Size {
		return false
	}
	got := derive([]byte(password), salt)
	return subtle.ConstantTimeCompare(want, got) == 1
}

func derive(password, salt []byte) []byte {
	state := sha256.Sum256(append(append([]byte{}, salt...), password...))
	for round := 0; round < 120000; round++ {
		next := sha256.New()
		next.Write(state[:])
		next.Write(password)
		next.Write(salt)
		state = sha256.Sum256(next.Sum(nil))
	}
	return state[:]
}
