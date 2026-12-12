// Package auth provides user models, bcrypt password hashing, and login rate limiting.
package auth

import (
	"context"
	"errors"
	"strings"
	"sync"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"golang.org/x/crypto/bcrypt"
)

// User represents an authenticated Stock Sentinel account.
type User struct {
	ID        int64
	Username  string
	Email     string
	CreatedAt time.Time
}

// HashPassword hashes a plaintext password with bcrypt.
func HashPassword(password string) (string, error) {
	b, err := bcrypt.GenerateFromPassword([]byte(password), bcrypt.DefaultCost)
	if err != nil {
		return "", err
	}
	return string(b), nil
}

// CheckPassword verifies a plaintext password against a bcrypt hash.
func CheckPassword(password, hash string) bool {
	if password == "" || hash == "" {
		return false
	}
	return bcrypt.CompareHashAndPassword([]byte(hash), []byte(password)) == nil
}

// GetUserByID fetches a user by primary key.
func GetUserByID(ctx context.Context, pool *pgxpool.Pool, id int64) (*User, error) {
	var u User
	err := pool.QueryRow(
		ctx,
		`SELECT id, username, email, created_at FROM users WHERE id = $1`,
		id,
	).Scan(&u.ID, &u.Username, &u.Email, &u.CreatedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &u, nil
}

// GetUserWithHash fetches a user and its password hash by username or lowercased email.
func GetUserWithHash(ctx context.Context, pool *pgxpool.Pool, identifier string) (*User, string, error) {
	var u User
	var hash string
	err := pool.QueryRow(
		ctx,
		`SELECT id, username, email, password_hash, created_at FROM users WHERE username = $1 OR email = $2`,
		identifier,
		strings.ToLower(identifier),
	).Scan(&u.ID, &u.Username, &u.Email, &hash, &u.CreatedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, "", nil
	}
	if err != nil {
		return nil, "", err
	}
	return &u, hash, nil
}

// RateLimiter tracks failed login attempts per key (e.g. IP or identifier) with lockout.
type RateLimiter struct {
	mu          sync.Mutex
	maxAttempts int
	lockout     time.Duration
	attempts    map[string]attemptState
}

type attemptState struct {
	count       int
	lockedUntil time.Time
}

// NewRateLimiter creates a login rate limiter.
func NewRateLimiter(maxAttempts int, lockout time.Duration) *RateLimiter {
	return &RateLimiter{
		maxAttempts: maxAttempts,
		lockout:     lockout,
		attempts:    make(map[string]attemptState),
	}
}

// IsLocked reports whether key is currently locked out and the remaining duration.
func (r *RateLimiter) IsLocked(key string) (bool, time.Duration) {
	r.mu.Lock()
	defer r.mu.Unlock()

	st, ok := r.attempts[key]
	if !ok {
		return false, 0
	}
	if !st.lockedUntil.IsZero() && time.Now().Before(st.lockedUntil) {
		return true, time.Until(st.lockedUntil)
	}
	if !st.lockedUntil.IsZero() && time.Now().After(st.lockedUntil) {
		delete(r.attempts, key)
	}
	return false, 0
}

// RecordFailure increments failed attempts for key and locks out when maxAttempts is reached.
func (r *RateLimiter) RecordFailure(key string) {
	r.mu.Lock()
	defer r.mu.Unlock()

	st := r.attempts[key]
	st.count++
	if st.count >= r.maxAttempts {
		st.lockedUntil = time.Now().Add(r.lockout)
	}
	r.attempts[key] = st
}

// Reset clears failed attempts for key after a successful login.
func (r *RateLimiter) Reset(key string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	delete(r.attempts, key)
}
