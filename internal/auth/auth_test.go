package auth

import (
	"strings"
	"testing"
)

func TestPasswordHashing(t *testing.T) {
	hash, err := HashPassword("correct horse battery")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(hash, "$argon2id$v=19$m=19456,t=2,p=1$") {
		t.Fatalf("unexpected hash format %q", hash)
	}
	other, _ := HashPassword("correct horse battery")
	if other == hash {
		t.Fatal("hashes must be salted")
	}

	tests := []struct {
		name    string
		pw      string
		hash    string
		want    bool
		wantErr bool
	}{
		{"match", "correct horse battery", hash, true, false},
		{"mismatch", "wrong", hash, false, false},
		{"empty", "", hash, false, false},
		{"garbage hash", "x", "not-a-hash", false, true},
		{"wrong algo", "x", "$argon2i$v=19$m=1,t=1,p=1$AAAA$AAAA", false, true},
		{"bad params", "x", "$argon2id$v=19$m=x$AAAA$AAAA", false, true},
		{"bad version", "x", "$argon2id$v=1$m=1,t=1,p=1$AAAA$AAAA", false, true},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got, err := VerifyPassword(tc.pw, tc.hash)
			if (err != nil) != tc.wantErr {
				t.Fatalf("err = %v", err)
			}
			if got != tc.want {
				t.Fatalf("got %v want %v", got, tc.want)
			}
		})
	}
}

func TestValidatePassword(t *testing.T) {
	tests := []struct {
		pw string
		ok bool
	}{
		{"short", false},
		{"12345678", true},
		{strings.Repeat("a", MaxPasswordLen+1), false},
	}
	for _, tc := range tests {
		if err := ValidatePassword(tc.pw); (err == nil) != tc.ok {
			t.Errorf("ValidatePassword(%d chars) = %v", len(tc.pw), err)
		}
	}
}

func TestTokens(t *testing.T) {
	tok, hash := NewSessionToken()
	if len(tok) < 40 || HashToken(tok) != hash {
		t.Fatalf("session token %q hash %q", tok, hash)
	}
	api, prefix, apiHash := NewAPIToken()
	if !strings.HasPrefix(api, APITokenPrefix) || !strings.HasPrefix(api, prefix) || HashToken(api) != apiHash {
		t.Fatalf("api token %q prefix %q", api, prefix)
	}
	a, _ := NewSessionToken()
	b, _ := NewSessionToken()
	if a == b {
		t.Fatal("tokens must be random")
	}
}
