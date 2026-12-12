package session

import (
	"net/http/httptest"
	"testing"
)

func TestSessionDumpLoadAndCSRF(t *testing.T) {
	secret := "test-secret-key"
	d := &Data{UserID: 42}
	csrf := d.EnsureCSRF()
	d.AddFlash("error", "Invalid credentials")

	token, err := Dump(secret, d)
	if err != nil {
		t.Fatalf("Dump failed: %v", err)
	}

	loaded, err := Load(secret, token)
	if err != nil {
		t.Fatalf("Load failed: %v", err)
	}
	if loaded.UserID != 42 {
		t.Fatalf("got UserID %d, want 42", loaded.UserID)
	}
	if !VerifyCSRF(loaded, csrf) {
		t.Fatal("expected VerifyCSRF to pass")
	}
	if VerifyCSRF(loaded, "wrong-token") {
		t.Fatal("expected VerifyCSRF to fail for wrong token")
	}

	flashes := loaded.PopFlashes()
	if len(flashes) != 1 || flashes[0].Message != "Invalid credentials" {
		t.Fatalf("unexpected flashes: %+v", flashes)
	}
	if len(loaded.PopFlashes()) != 0 {
		t.Fatal("expected flashes to be cleared after PopFlashes")
	}

	if _, err := Load("different-secret", token); err == nil {
		t.Fatal("expected signature error for wrong secret")
	}
}

func TestIsSafeRedirect(t *testing.T) {
	req := httptest.NewRequest("GET", "http://example.com/login", nil)
	if !IsSafeRedirect(req, "/dashboard") {
		t.Fatal("expected /dashboard to be safe")
	}
	if !IsSafeRedirect(req, "http://example.com/alerts") {
		t.Fatal("expected same-host URL to be safe")
	}
	for _, bad := range []string{"//evil.com", "https://evil.com/phish", `/\evil.com`, "javascript:alert(1)", ""} {
		if IsSafeRedirect(req, bad) {
			t.Fatalf("expected %q to be rejected", bad)
		}
	}
}
