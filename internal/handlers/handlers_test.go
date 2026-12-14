package handlers

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/aeemars/stock-sentinel/internal/config"
	"github.com/aeemars/stock-sentinel/internal/market"
	"github.com/aeemars/stock-sentinel/internal/middleware"
)

func newTestHandler(cfg *config.Config) http.Handler {
	srv := NewServer(cfg, nil, market.NewClient(), nil)
	mux := http.NewServeMux()
	srv.RegisterRoutes(mux)
	return middleware.SecurityHeaders(middleware.Session(cfg)(mux))
}

func TestPublicAndProtectedRoutes(t *testing.T) {
	h := newTestHandler(&config.Config{SecretKey: "test-secret", MaxLoginAttempts: 5, LoginLockoutSeconds: 60})

	// Root redirects to /dashboard
	req := httptest.NewRequest(http.MethodGet, "/", nil)
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusSeeOther || !strings.Contains(rec.Header().Get("Location"), "/dashboard") {
		t.Fatalf("GET /: got %d %q, want 303 -> /dashboard", rec.Code, rec.Header().Get("Location"))
	}

	// Public pages
	for _, p := range []string{"/login", "/register"} {
		r := httptest.NewRequest(http.MethodGet, p, nil)
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		if w.Code != http.StatusOK {
			t.Fatalf("GET %s: got %d, want 200", p, w.Code)
		}
	}

	// Protected HTML routes redirect to /login
	for _, p := range []string{"/dashboard", "/alerts", "/analytics", "/settings", "/support", "/portfolio/1"} {
		r := httptest.NewRequest(http.MethodGet, p, nil)
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		if w.Code != http.StatusSeeOther || !strings.Contains(w.Header().Get("Location"), "/login") {
			t.Fatalf("GET %s: got %d %q, want 303 -> /login", p, w.Code, w.Header().Get("Location"))
		}
	}

	// Protected JSON endpoint returns 401
	r := httptest.NewRequest(http.MethodGet, "/portfolio/1/live-prices", nil)
	r.Header.Set("Accept", "application/json")
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	if w.Code != http.StatusUnauthorized {
		t.Fatalf("GET /portfolio/1/live-prices: got %d, want 401", w.Code)
	}
}

func TestCSRFAndCronAuth(t *testing.T) {
	h := newTestHandler(&config.Config{SecretKey: "test-secret", MaxLoginAttempts: 5, LoginLockoutSeconds: 60})

	// POST /login without CSRF token fails CSRF and redirects 303 with session cookie
	req := httptest.NewRequest(http.MethodPost, "/login", strings.NewReader("identifier=u&password=p"))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusSeeOther {
		t.Fatalf("POST /login without CSRF: got %d, want 303", rec.Code)
	}

	// POST /api/run-workflow without CRON_SECRET returns 503
	reqCron := httptest.NewRequest(http.MethodPost, "/api/run-workflow", nil)
	recCron := httptest.NewRecorder()
	h.ServeHTTP(recCron, reqCron)
	if recCron.Code != http.StatusServiceUnavailable {
		t.Fatalf("POST /api/run-workflow (no secret): got %d, want 503", recCron.Code)
	}

	// With CRON_SECRET set, invalid token returns 401
	hAuth := newTestHandler(&config.Config{SecretKey: "test-secret", CronSecret: "s3cr3t", MaxLoginAttempts: 5, LoginLockoutSeconds: 60})
	reqBad := httptest.NewRequest(http.MethodPost, "/api/run-workflow", nil)
	reqBad.Header.Set("Authorization", "Bearer wrong")
	recBad := httptest.NewRecorder()
	hAuth.ServeHTTP(recBad, reqBad)
	if recBad.Code != http.StatusUnauthorized {
		t.Fatalf("POST /api/run-workflow (bad token): got %d, want 401", recBad.Code)
	}
}

func TestHoldingCalculations(t *testing.T) {
	if got := WeightedAvgBuyPrice(10, 100, 10, 120); got != 110 {
		t.Fatalf("WeightedAvgBuyPrice(10@100 + 10@120) = %v, want 110", got)
	}
	if got := WeightedAvgBuyPrice(15, 150, 5, 200); got != 162.5 {
		t.Fatalf("WeightedAvgBuyPrice(15@150 + 5@200) = %v, want 162.5", got)
	}

	bp, lp := 100.0, 125.5
	cb, mv, pnl, pct := CalculateHoldingMetrics(10, &bp, &lp)
	if cb != 1000.0 || mv != 1255.0 || pnl != 255.0 || pct != 25.5 {
		t.Fatalf("CalculateHoldingMetrics = (%v, %v, %v, %v), want (1000, 1255, 255, 25.5)", cb, mv, pnl, pct)
	}
}
