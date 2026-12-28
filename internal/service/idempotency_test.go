package service

import (
	"errors"
	"strings"
	"testing"
)

func TestValidateIdempotencyKey(t *testing.T) {
	tests := []struct {
		name, key string
		ok        bool
	}{
		{"uuid", "3f0c1c1e-52a4-4d3a-9a55-6c1f0e6b7a10", true},
		{"longest", strings.Repeat("k", 255), true},
		{"empty", "", false},
		{"too long", strings.Repeat("k", 256), false},
		{"space", "a b", false},
		{"control character", "a\x00b", false},
		{"not ASCII", "clé", false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var invalid *ValidationError
			if err := validateIdempotencyKey(tt.key); tt.ok && err != nil || !tt.ok && !errors.As(err, &invalid) {
				t.Errorf("error = %v, want ok = %v", err, tt.ok)
			}
		})
	}
}

func TestHashTransferDependsOnEveryField(t *testing.T) {
	seen := map[string]bool{}
	for _, r := range []struct {
		email    string
		amount   int64
		currency string
	}{{"a@x.com", 1, "INR"}, {"b@x.com", 1, "INR"}, {"a@x.com", 2, "INR"}, {"a@x.com", 1, "USD"}} {
		hash, err := hashTransfer(r.email, r.amount, r.currency)
		if err != nil {
			t.Fatal(err)
		}
		if again, _ := hashTransfer(r.email, r.amount, r.currency); again != hash {
			t.Errorf("hash of %+v is not stable", r)
		}
		seen[hash] = true
	}
	if len(seen) != 4 {
		t.Errorf("got %d different hashes, want 4", len(seen))
	}
}
