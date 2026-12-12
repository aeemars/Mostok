package db

import (
	"strings"
	"testing"
)

func TestNormalizeDatabaseURL(t *testing.T) {
	if _, err := NormalizeDatabaseURL(""); err == nil {
		t.Fatal("expected error for empty URL")
	}

	got, err := NormalizeDatabaseURL("postgres://user:pass@ep-cool.us-east-2.aws.neon.tech/neondb")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if !strings.HasPrefix(got, "postgresql://") {
		t.Fatalf("expected postgresql:// scheme, got %q", got)
	}
	if !strings.Contains(got, "sslmode=require") {
		t.Fatalf("expected sslmode=require for neon.tech, got %q", got)
	}
}
