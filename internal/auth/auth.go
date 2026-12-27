// Package auth implements HS256 JWTs with the standard library only, plus
// API-key generation/hashing. Passwords use bcrypt (golang.org/x/crypto).
package auth

import (
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"
)

// Claims is the JWT payload. TenantID is the security boundary: every
// tenant-scoped query takes it from here (server-side), never from the
// request body.
type Claims struct {
	Subject  string `json:"sub"` // user id
	Email    string `json:"email"`
	Name     string `json:"name"`
	TenantID string `json:"tenant_id"`
	Role     string `json:"role"`
	IssuedAt int64  `json:"iat"`
	Expires  int64  `json:"exp"`
}

var b64 = base64.RawURLEncoding

func sign(secret []byte, data string) string {
	mac := hmac.New(sha256.New, secret)
	mac.Write([]byte(data))
	return b64.EncodeToString(mac.Sum(nil))
}

// Issue creates a signed HS256 token valid for ttl.
func Issue(secret string, c Claims, ttl time.Duration) (string, error) {
	now := time.Now()
	c.IssuedAt = now.Unix()
	c.Expires = now.Add(ttl).Unix()
	header, _ := json.Marshal(map[string]string{"alg": "HS256", "typ": "JWT"})
	payload, err := json.Marshal(c)
	if err != nil {
		return "", err
	}
	unsigned := b64.EncodeToString(header) + "." + b64.EncodeToString(payload)
	return unsigned + "." + sign([]byte(secret), unsigned), nil
}

var (
	ErrInvalidToken = errors.New("invalid token")
	ErrExpiredToken = errors.New("token expired")
)

// Verify checks signature (constant-time), algorithm and expiry.
func Verify(secret, token string) (Claims, error) {
	var c Claims
	parts := strings.Split(token, ".")
	if len(parts) != 3 {
		return c, ErrInvalidToken
	}
	headerRaw, err := b64.DecodeString(parts[0])
	if err != nil {
		return c, ErrInvalidToken
	}
	var header struct {
		Alg string `json:"alg"`
	}
	if err := json.Unmarshal(headerRaw, &header); err != nil || header.Alg != "HS256" {
		return c, ErrInvalidToken
	}
	expected := sign([]byte(secret), parts[0]+"."+parts[1])
	if !hmac.Equal([]byte(expected), []byte(parts[2])) {
		return c, ErrInvalidToken
	}
	payload, err := b64.DecodeString(parts[1])
	if err != nil {
		return c, ErrInvalidToken
	}
	if err := json.Unmarshal(payload, &c); err != nil {
		return c, ErrInvalidToken
	}
	if c.Subject == "" || c.TenantID == "" {
		return c, ErrInvalidToken
	}
	if time.Now().Unix() >= c.Expires {
		return c, ErrExpiredToken
	}
	return c, nil
}

// GenerateAPIKey returns a new plaintext key (shown to the user exactly
// once), its display prefix, and the SHA-256 hash that is all we store.
func GenerateAPIKey() (key, prefix, hash string, err error) {
	buf := make([]byte, 32)
	if _, err := rand.Read(buf); err != nil {
		return "", "", "", err
	}
	key = "ofk_" + b64.EncodeToString(buf)
	prefix = key[:12]
	return key, prefix, HashAPIKey(key), nil
}

func HashAPIKey(key string) string {
	sum := sha256.Sum256([]byte(key))
	return hex.EncodeToString(sum[:])
}

// RandomID returns a short random hex suffix (worker instance ids etc).
func RandomID() string {
	buf := make([]byte, 4)
	if _, err := rand.Read(buf); err != nil {
		return fmt.Sprintf("%d", time.Now().UnixNano()%100000000)
	}
	return hex.EncodeToString(buf)
}
