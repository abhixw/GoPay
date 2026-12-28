package auth

import (
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/golang-jwt/jwt/v5"
)

const testSecret = "test-secret-that-is-32-bytes-long"

func TestTokenRoundTrip(t *testing.T) {
	m := NewTokenManager(testSecret, time.Minute)
	token, ttl, err := m.Generate("user-1")
	if err != nil || ttl != time.Minute {
		t.Fatalf("Generate() ttl = %v, error = %v", ttl, err)
	}
	if got, err := m.Validate(token); err != nil || got != "user-1" {
		t.Errorf("Validate() = %q, %v; want user-1", got, err)
	}
}

func TestTokenExpires(t *testing.T) {
	m := NewTokenManager(testSecret, time.Minute)
	token, _, err := m.Generate("user-1")
	if err != nil {
		t.Fatal(err)
	}

	issued := time.Now()
	m.now = func() time.Time { return issued.Add(50 * time.Second) }
	if _, err := m.Validate(token); err != nil {
		t.Errorf("before expiry: error = %v, want nil", err)
	}
	m.now = func() time.Time { return issued.Add(61 * time.Second) }
	if _, err := m.Validate(token); !errors.Is(err, ErrExpiredToken) {
		t.Errorf("after expiry: error = %v, want ErrExpiredToken", err)
	}
}

func TestValidateRejects(t *testing.T) {
	m := NewTokenManager(testSecret, time.Minute)
	expiry := jwt.NewNumericDate(time.Now().Add(time.Minute))
	good := jwt.RegisteredClaims{Issuer: issuer, Subject: "user-1", ExpiresAt: expiry}

	sign := func(method jwt.SigningMethod, key any, claims jwt.RegisteredClaims) string {
		t.Helper()
		token, err := jwt.NewWithClaims(method, claims).SignedString(key)
		if err != nil {
			t.Fatal(err)
		}
		return token
	}
	secret := []byte(testSecret)
	valid := sign(jwt.SigningMethodHS256, secret, good)
	other := sign(jwt.SigningMethodHS256, secret, jwt.RegisteredClaims{Issuer: issuer, Subject: "user-2", ExpiresAt: expiry})
	v, o := strings.Split(valid, "."), strings.Split(other, ".")

	tests := map[string]string{
		"empty":           "",
		"not a token":     "abc",
		"wrong secret":    sign(jwt.SigningMethodHS256, []byte("another-secret"), good),
		"swapped payload": v[0] + "." + o[1] + "." + v[2],
		"alg none":        sign(jwt.SigningMethodNone, jwt.UnsafeAllowNoneSignatureType, good),
		"other algorithm": sign(jwt.SigningMethodHS512, secret, good),
		"no expiry":       sign(jwt.SigningMethodHS256, secret, jwt.RegisteredClaims{Issuer: issuer, Subject: "user-1"}),
		"wrong issuer":    sign(jwt.SigningMethodHS256, secret, jwt.RegisteredClaims{Issuer: "evil", Subject: "user-1", ExpiresAt: expiry}),
		"no subject":      sign(jwt.SigningMethodHS256, secret, jwt.RegisteredClaims{Issuer: issuer, ExpiresAt: expiry}),
	}
	for name, token := range tests {
		t.Run(name, func(t *testing.T) {
			if got, err := m.Validate(token); !errors.Is(err, ErrInvalidToken) || got != "" {
				t.Errorf("Validate() = %q, %v; want ErrInvalidToken", got, err)
			}
		})
	}
}
