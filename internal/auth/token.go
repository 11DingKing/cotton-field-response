package auth

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"fmt"
)

func NewToken() (plain string, hash string, err error) {
	var data [32]byte
	if _, err := rand.Read(data[:]); err != nil {
		return "", "", fmt.Errorf("generate session token: %w", err)
	}
	plain = base64.RawURLEncoding.EncodeToString(data[:])
	return plain, TokenHash(plain), nil
}

func TokenHash(token string) string {
	digest := sha256.Sum256([]byte(token))
	return hex.EncodeToString(digest[:])
}

func RequestHash(method, path, body string) string {
	digest := sha256.Sum256([]byte(method + "\n" + path + "\n" + body))
	return hex.EncodeToString(digest[:])
}
