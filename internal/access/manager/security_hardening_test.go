package manager

import (
	"crypto/rand"
	"encoding/hex"
	"testing"
)

func TestManagerRejectsUnsafeSigningConfiguration(t *testing.T) {
	for _, secret := range append([][]byte{nil, []byte("  ")}, knownExampleJWTSecrets...) {
		if err := ValidateJWTSecret(string(secret)); err == nil {
			t.Fatal("unsafe signing configuration accepted")
		}
		if err := ValidateJWTSecret(" " + string(secret) + " "); err == nil {
			t.Fatal("unsafe signing configuration accepted after whitespace")
		}
		srv := New(Options{ListenAddr: "127.0.0.1:0", Auth: AuthConfig{On: true, JWTSecret: string(secret)}})
		if err := srv.Start(); err == nil {
			t.Fatal("manager started with unsafe signing configuration")
		}
	}
	var random [32]byte
	if _, err := rand.Read(random[:]); err != nil {
		t.Fatal(err)
	}
	if err := ValidateJWTSecret(hex.EncodeToString(random[:])); err != nil {
		t.Fatal("generated signing material rejected")
	}
}

func TestManagerPasswordComparison(t *testing.T) {
	auth := authState{users: map[string]userPrincipal{"test-user": {password: "test-only-password"}}}
	if !auth.verifyCredentials("test-user", "test-only-password") {
		t.Fatal("matching credentials rejected")
	}
	if auth.verifyCredentials("test-user", "wrong-test-password") || auth.verifyCredentials("missing-user", "test-only-password") {
		t.Fatal("incorrect credentials accepted")
	}
}
