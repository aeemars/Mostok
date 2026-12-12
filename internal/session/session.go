// Package session provides HMAC-SHA256 signed session cookies, flash messages, CSRF protection, and safe redirect checks.
package session

import (
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"strings"
	"time"
)

const (
	CookieName = "session"
	MaxAge     = 14 * 24 * time.Hour
	salt       = "stock-sentinel-session"
)

// FlashMessage represents a single session-scoped flash notification.
type FlashMessage struct {
	Category string `json:"c"`
	Message  string `json:"m"`
}

// Data holds the serialized session payload stored in the signed cookie.
type Data struct {
	UserID    int64          `json:"user_id,omitempty"`
	CSRFToken string         `json:"_csrf_token,omitempty"`
	Flashes   []FlashMessage `json:"_flashes,omitempty"`
	IssuedAt  int64          `json:"iat"`
	dirty     bool
}

// MarkDirty flags the session as modified so middleware re-issues the cookie.
func (d *Data) MarkDirty() {
	d.dirty = true
}

// IsDirty reports whether the session was modified during the request.
func (d *Data) IsDirty() bool {
	return d.dirty
}

// AddFlash appends a flash message to the session.
func (d *Data) AddFlash(category, message string) {
	if category == "" {
		category = "message"
	}
	d.Flashes = append(d.Flashes, FlashMessage{Category: category, Message: message})
	d.dirty = true
}

// PopFlashes returns and clears all pending flash messages.
func (d *Data) PopFlashes() []FlashMessage {
	if len(d.Flashes) == 0 {
		return nil
	}
	out := d.Flashes
	d.Flashes = nil
	d.dirty = true
	return out
}

// EnsureCSRF guarantees a non-empty CSRF token exists on the session.
func (d *Data) EnsureCSRF() string {
	if d.CSRFToken == "" {
		d.CSRFToken = RandomToken(32)
		d.dirty = true
	}
	return d.CSRFToken
}

// RandomToken returns a URL-safe random token of n random bytes.
func RandomToken(n int) string {
	b := make([]byte, n)
	_, _ = rand.Read(b)
	return base64.RawURLEncoding.EncodeToString(b)
}

func signingKey(secret string) []byte {
	h := hmac.New(sha256.New, []byte(secret))
	h.Write([]byte(salt))
	return h.Sum(nil)
}

// Dump serializes and signs session data into a compact token.
func Dump(secret string, d *Data) (string, error) {
	d.IssuedAt = time.Now().Unix()
	payload, err := json.Marshal(d)
	if err != nil {
		return "", err
	}
	enc := base64.RawURLEncoding.EncodeToString(payload)
	mac := hmac.New(sha256.New, signingKey(secret))
	mac.Write([]byte(enc))
	sig := base64.RawURLEncoding.EncodeToString(mac.Sum(nil))
	return enc + "." + sig, nil
}

// Load verifies the HMAC signature and expiration of a session token.
func Load(secret, token string) (*Data, error) {
	if token == "" {
		return &Data{}, nil
	}
	enc, sig, ok := strings.Cut(token, ".")
	if !ok || enc == "" || sig == "" {
		return nil, errors.New("malformed session token")
	}

	mac := hmac.New(sha256.New, signingKey(secret))
	mac.Write([]byte(enc))
	expectedSig := mac.Sum(nil)

	gotSig, err := base64.RawURLEncoding.DecodeString(sig)
	if err != nil || subtle.ConstantTimeCompare(gotSig, expectedSig) != 1 {
		return nil, errors.New("invalid session signature")
	}

	raw, err := base64.RawURLEncoding.DecodeString(enc)
	if err != nil {
		return nil, err
	}

	var d Data
	if err := json.Unmarshal(raw, &d); err != nil {
		return nil, err
	}
	if d.IssuedAt > 0 && time.Since(time.Unix(d.IssuedAt, 0)) > MaxAge {
		return nil, errors.New("session expired")
	}
	return &d, nil
}

// VerifyCSRF performs a constant-time comparison between the submitted form/header token and session token.
func VerifyCSRF(d *Data, submitted string) bool {
	if d == nil || d.CSRFToken == "" || submitted == "" {
		return false
	}
	return subtle.ConstantTimeCompare([]byte(d.CSRFToken), []byte(submitted)) == 1
}

// IsSafeRedirect validates that target is either a safe relative path or matches the current request host.
func IsSafeRedirect(r *http.Request, target string) bool {
	target = strings.TrimSpace(target)
	if target == "" {
		return false
	}
	u, err := url.Parse(target)
	if err != nil {
		return false
	}
	if u.Scheme != "" {
		if u.Scheme != "http" && u.Scheme != "https" {
			return false
		}
		return strings.EqualFold(u.Host, r.Host)
	}
	if strings.HasPrefix(target, "/") &&
		!strings.HasPrefix(target, "//") &&
		!strings.HasPrefix(target, `/\`) &&
		!strings.HasPrefix(target, `\`) {
		return u.Host == ""
	}
	return false
}
