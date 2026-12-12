package auth

import (
	"testing"
	"time"
)

func TestPasswordHashing(t *testing.T) {
	pw := "secretpassword123"
	hash, err := HashPassword(pw)
	if err != nil {
		t.Fatalf("HashPassword failed: %v", err)
	}
	if hash == pw {
		t.Fatal("hash must not equal plaintext")
	}
	if !CheckPassword(pw, hash) {
		t.Fatal("expected CheckPassword to return true for matching password")
	}
	if CheckPassword("wrongpassword", hash) {
		t.Fatal("expected CheckPassword to return false for wrong password")
	}
}

func TestRateLimiter(t *testing.T) {
	rl := NewRateLimiter(3, 50*time.Millisecond)
	key := "127.0.0.1"

	if locked, _ := rl.IsLocked(key); locked {
		t.Fatal("should not be locked initially")
	}

	rl.RecordFailure(key)
	rl.RecordFailure(key)
	if locked, _ := rl.IsLocked(key); locked {
		t.Fatal("should not be locked before maxAttempts")
	}

	rl.RecordFailure(key)
	if locked, _ := rl.IsLocked(key); !locked {
		t.Fatal("expected lock after maxAttempts")
	}

	rl.Reset(key)
	if locked, _ := rl.IsLocked(key); locked {
		t.Fatal("expected lock to clear after Reset")
	}
}
