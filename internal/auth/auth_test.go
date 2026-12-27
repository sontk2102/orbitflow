package auth

import (
	"strings"
	"testing"
	"time"
)

func TestJWTSignVerifyRoundTrip(t *testing.T) {
	token, err := Issue("secret-1", Claims{
		Subject: "user-1", Email: "a@b.c", TenantID: "tenant-1", Role: "admin",
	}, time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	claims, err := Verify("secret-1", token)
	if err != nil {
		t.Fatal(err)
	}
	if claims.Subject != "user-1" || claims.TenantID != "tenant-1" || claims.Email != "a@b.c" {
		t.Errorf("claims mismatch: %+v", claims)
	}
}

func TestJWTRejectsWrongSecretTamperAndExpiry(t *testing.T) {
	token, err := Issue("secret-1", Claims{Subject: "u", TenantID: "t"}, time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := Verify("secret-2", token); err == nil {
		t.Error("wrong secret accepted")
	}
	parts := strings.Split(token, ".")
	tampered := parts[0] + "." + parts[1] + "x." + parts[2]
	if _, err := Verify("secret-1", tampered); err == nil {
		t.Error("tampered payload accepted")
	}
	if _, err := Verify("secret-1", "not-a-jwt"); err == nil {
		t.Error("garbage token accepted")
	}
	expired, err := Issue("secret-1", Claims{Subject: "u", TenantID: "t"}, -time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := Verify("secret-1", expired); err != ErrExpiredToken {
		t.Errorf("expired token: got err %v want ErrExpiredToken", err)
	}
}

func TestAPIKeyGeneration(t *testing.T) {
	key, prefix, hash, err := GenerateAPIKey()
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(key, "ofk_") || !strings.HasPrefix(key, prefix) {
		t.Errorf("key/prefix mismatch: %q %q", key, prefix)
	}
	if hash == key || hash != HashAPIKey(key) {
		t.Error("hash must be sha256 of key, never the key itself")
	}
	key2, _, _, _ := GenerateAPIKey()
	if key == key2 {
		t.Error("api keys must be unique")
	}
}
