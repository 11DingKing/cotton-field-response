package auth

import (
	"strings"
	"testing"
)

func TestPasswordHashRoundTrip(t *testing.T) {
	hash, err := HashPassword("Cotton2026Demo")
	if err != nil {
		t.Fatalf("HashPassword() error = %v", err)
	}
	if !strings.HasPrefix(hash, "v1$") {
		t.Fatalf("hash format = %q", hash)
	}
	if !VerifyPassword(hash, "Cotton2026Demo") {
		t.Fatal("correct password was rejected")
	}
	if VerifyPassword(hash, "Cotton2026Wrong") {
		t.Fatal("wrong password was accepted")
	}
}

func TestPasswordHashesUseUniqueSalt(t *testing.T) {
	first, err := HashPassword("Cotton2026Demo")
	if err != nil {
		t.Fatal(err)
	}
	second, err := HashPassword("Cotton2026Demo")
	if err != nil {
		t.Fatal(err)
	}
	if first == second {
		t.Fatal("password hashes reused a salt")
	}
	if !VerifyPassword(first, "Cotton2026Demo") || !VerifyPassword(second, "Cotton2026Demo") {
		t.Fatal("salted hashes did not verify")
	}
}

func TestPasswordVerificationRejectsMalformedEncodings(t *testing.T) {
	t.Parallel()
	cases := []string{
		"",
		"v1",
		"v1$only-two",
		"v2$aaaaaaaaaaaaaaaaaaaaaa$bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb",
		"v1$%%%$%%%%",
		"v1$YQ$Yg",
		"v1$YWFhYWFhYWFhYWFhYWFhYQ$Yg",
	}
	for _, encoded := range cases {
		if VerifyPassword(encoded, "Cotton2026Demo") {
			t.Errorf("malformed encoding %q was accepted", encoded)
		}
	}
}

func TestSessionTokensAreRandomAndHashStable(t *testing.T) {
	t.Parallel()
	first, firstHash, err := NewToken()
	if err != nil {
		t.Fatalf("NewToken() error = %v", err)
	}
	second, secondHash, err := NewToken()
	if err != nil {
		t.Fatalf("NewToken() error = %v", err)
	}
	if first == second || firstHash == secondHash {
		t.Fatal("session token was reused")
	}
	if len(first) < 40 || len(firstHash) != 64 {
		t.Fatalf("token lengths = %d/%d", len(first), len(firstHash))
	}
	if TokenHash(first) != firstHash {
		t.Fatal("TokenHash does not reproduce stored hash")
	}
	if TokenHash(second) != secondHash {
		t.Fatal("TokenHash does not reproduce second stored hash")
	}
}

func TestRequestHashIncludesMethodPathAndBody(t *testing.T) {
	t.Parallel()
	base := RequestHash("POST", "/v1/incidents", `{"field":"a"}`)
	if base == RequestHash("PUT", "/v1/incidents", `{"field":"a"}`) {
		t.Fatal("method was not included in request hash")
	}
	if base == RequestHash("POST", "/v1/fields", `{"field":"a"}`) {
		t.Fatal("path was not included in request hash")
	}
	if base == RequestHash("POST", "/v1/incidents", `{"field":"b"}`) {
		t.Fatal("body was not included in request hash")
	}
	if base != RequestHash("POST", "/v1/incidents", `{"field":"a"}`) {
		t.Fatal("request hash is not deterministic")
	}
}
