package config

import "testing"

func TestEffectiveDatabaseURLPriority(t *testing.T) {
	c := &Config{
		NeonDatabaseURL: "postgresql://neon.tech/db",
		DatabaseURL:     "postgresql://local/db",
	}
	if got := c.EffectiveDatabaseURL(); got != "postgresql://neon.tech/db" {
		t.Fatalf("got %q, want NeonDatabaseURL", got)
	}

	c.NeonDatabaseURL = ""
	if got := c.EffectiveDatabaseURL(); got != "postgresql://local/db" {
		t.Fatalf("got %q, want DatabaseURL", got)
	}

	c.DatabaseURL = ""
	if got := c.EffectiveDatabaseURL(); got != "postgresql://localhost/stocks" {
		t.Fatalf("got %q, want default", got)
	}
}

func TestIsProduction(t *testing.T) {
	for _, env := range []string{"production", "PROD", " Production "} {
		c := &Config{Environment: env}
		if !c.IsProduction() {
			t.Fatalf("expected IsProduction true for %q", env)
		}
	}
	if (&Config{Environment: "development"}).IsProduction() {
		t.Fatal("expected IsProduction false for development")
	}
}
