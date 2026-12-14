package views

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestRendererParsesAllTemplates(t *testing.T) {
	r, err := NewRenderer()
	if err != nil {
		t.Fatalf("NewRenderer failed: %v", err)
	}

	req := httptest.NewRequest(http.MethodGet, "/login", nil)
	rec := httptest.NewRecorder()
	r.Render(rec, req, "login.html", map[string]any{"CSRFToken": "abc"})
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "Sign in") {
		t.Fatalf("unexpected login render: %d", rec.Code)
	}
}
