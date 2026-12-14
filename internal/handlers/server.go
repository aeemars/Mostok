// Package handlers implements all HTTP route handlers for Stock Sentinel.
package handlers

import (
	"crypto/subtle"
	"encoding/json"
	"net/http"
	"strings"
	"time"

	"github.com/aeemars/stock-sentinel/internal/auth"
	"github.com/aeemars/stock-sentinel/internal/cache"
	"github.com/aeemars/stock-sentinel/internal/config"
	"github.com/aeemars/stock-sentinel/internal/market"
	"github.com/aeemars/stock-sentinel/internal/middleware"
	"github.com/aeemars/stock-sentinel/internal/session"
	"github.com/jackc/pgx/v5/pgxpool"
)

// TemplateRenderer renders named HTML templates with request-scoped view data.
type TemplateRenderer interface {
	Render(w http.ResponseWriter, r *http.Request, name string, data map[string]any)
}

// Server bundles shared dependencies for all HTTP handlers.
type Server struct {
	Cfg          *config.Config
	Pool         *pgxpool.Pool
	Cache        *cache.MemoryCache
	Market       *market.Client
	LoginLimiter *auth.RateLimiter
	RegLimiter   *auth.RateLimiter
	Renderer     TemplateRenderer
}

// NewServer constructs a Server with initialized caches and rate limiters.
func NewServer(cfg *config.Config, pool *pgxpool.Pool, mkt *market.Client, renderer TemplateRenderer) *Server {
	return &Server{
		Cfg:          cfg,
		Pool:         pool,
		Cache:        cache.New(10000),
		Market:       mkt,
		LoginLimiter: auth.NewRateLimiter(cfg.MaxLoginAttempts, time.Duration(cfg.LoginLockoutSeconds)*time.Second),
		RegLimiter:   auth.NewRateLimiter(5, 5*time.Minute),
		Renderer:     renderer,
	}
}

func isAPIRequest(r *http.Request) bool {
	return strings.Contains(r.Header.Get("Accept"), "application/json") ||
		strings.HasPrefix(r.URL.Path, "/api/")
}

func clientIP(r *http.Request) string {
	if fwd := r.Header.Get("X-Forwarded-For"); fwd != "" {
		first, _, _ := strings.Cut(fwd, ",")
		return strings.TrimSpace(first)
	}
	host, _, ok := strings.Cut(r.RemoteAddr, ":")
	if ok && host != "" {
		return host
	}
	return r.RemoteAddr
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func redirect303(w http.ResponseWriter, r *http.Request, target string) {
	http.Redirect(w, r, target, http.StatusSeeOther)
}

func (s *Server) render(w http.ResponseWriter, r *http.Request, tmpl string, data map[string]any) {
	if data == nil {
		data = map[string]any{}
	}
	sess := middleware.FromContext(r.Context())
	data["CSRFToken"] = sess.EnsureCSRF()
	data["Flashes"] = sess.PopFlashes()
	if s.Renderer != nil {
		s.Renderer.Render(w, r, tmpl, data)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write([]byte("<!doctype html><html><body>" + tmpl + "</body></html>"))
}

func (s *Server) currentUserOptional(r *http.Request) *auth.User {
	if s.Pool == nil {
		return nil
	}
	sess := middleware.FromContext(r.Context())
	if sess.UserID <= 0 {
		return nil
	}
	user, err := auth.GetUserByID(r.Context(), s.Pool, sess.UserID)
	if err != nil {
		return nil
	}
	return user
}

func (s *Server) requireUser(w http.ResponseWriter, r *http.Request) (*auth.User, bool) {
	u := s.currentUserOptional(r)
	if u != nil {
		return u, true
	}
	if isAPIRequest(r) {
		writeJSON(w, http.StatusUnauthorized, map[string]string{"detail": "Unauthorized"})
		return nil, false
	}
	middleware.FromContext(r.Context()).AddFlash("error", "Please sign in to access this page.")
	redirect303(w, r, "/login")
	return nil, false
}

func (s *Server) verifyCSRF(w http.ResponseWriter, r *http.Request) bool {
	if r.Method != http.MethodPost {
		return true
	}
	_ = r.ParseForm()
	submitted := r.FormValue("csrf_token")
	sess := middleware.FromContext(r.Context())
	if session.VerifyCSRF(sess, submitted) {
		return true
	}
	if isAPIRequest(r) {
		writeJSON(w, http.StatusForbidden, map[string]string{"detail": "CSRF verification failed"})
		return false
	}
	sess.AddFlash("error", "Your session expired. Please try again.")
	dest := "/dashboard"
	if ref := r.Referer(); session.IsSafeRedirect(r, ref) {
		dest = ref
	}
	redirect303(w, r, dest)
	return false
}

func verifyBearer(got, expected string) bool {
	if expected == "" {
		return false
	}
	return subtle.ConstantTimeCompare([]byte(got), []byte("Bearer "+expected)) == 1
}
