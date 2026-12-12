package auth

import (
	"encoding/base64"
	"strings"
	"testing"
)

func b64(b []byte) string { return base64.RawStdEncoding.EncodeToString(b) }

func TestPasswordHashing(t *testing.T) {
	h, err := HashPassword("correct horse battery")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(h, "$argon2id$v=19$m=19456,t=2,p=1$") {
		t.Errorf("unexpected params: %s", h)
	}
	if !CheckPassword(h, "correct horse battery") || CheckPassword(h, "wrong") {
		t.Error("check failed")
	}
	// hashes made with the previous parameters (64 MiB, t=3, p=2) still verify
	old := "$argon2id$v=19$m=65536,t=3,p=2$c2FsdHNhbHRzYWx0c2FsdA$" // salt "saltsaltsaltsalt"
	key := argonKey([]byte("legacy-password"), []byte("saltsaltsaltsalt"), 3, 65536, 2, 32)
	old += b64(key)
	if !CheckPassword(old, "legacy-password") {
		t.Error("legacy hash no longer verifies")
	}
	// tampered parameters are refused instead of allocating huge amounts of memory
	for _, bad := range []string{
		"$argon2id$v=19$m=4194304,t=3,p=2$c2FsdA$" + b64(key),
		"$argon2id$v=19$m=65536,t=1000,p=2$c2FsdA$" + b64(key),
		"$argon2id$v=19$m=65536,t=3,p=200$c2FsdA$" + b64(key),
	} {
		if CheckPassword(bad, "legacy-password") {
			t.Errorf("accepted %s", bad[:40])
		}
	}
}
