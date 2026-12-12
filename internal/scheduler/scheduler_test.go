package scheduler

import (
	"testing"
	"time"
)

func TestShouldRunAt(t *testing.T) {
	friday := time.Date(2026, 12, 11, 16, 30, 0, 0, time.UTC)
	if !ShouldRunAt(friday, 16, 30) {
		t.Fatal("expected Friday 16:30 to run")
	}

	saturday := time.Date(2026, 12, 12, 16, 30, 0, 0, time.UTC)
	if ShouldRunAt(saturday, 16, 30) {
		t.Fatal("expected Saturday not to run")
	}
}
