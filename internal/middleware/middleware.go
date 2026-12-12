// Package middleware provides HTTP security headers, timing headers, gzip compression, and session management.
package middleware

import (
	"compress/gzip"
	"context"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/aeemars/stock-sentinel/internal/config"
	"github.com/aeemars/stock-sentinel/internal/session"
)

type ctxKey string

const sessionCtxKey ctxKey = "stock_sentinel_session"

// FromContext retrieves the active session data from the request context.
func FromContext(ctx context.Context) *session.Data {
	if d, ok := ctx.Value(sessionCtxKey).(*session.Data); ok && d != nil {
		return d
	}
	return &session.Data{}
}

// SecurityHeaders adds defensive HTTP headers matching Stock Sentinel SEC-07.
func SecurityHeaders(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h := w.Header()
		h.Set("X-Frame-Options", "DENY")
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("Referrer-Policy", "strict-origin-when-cross-origin")
		h.Set("Permissions-Policy", "camera=(), microphone=(), geolocation=()")
		next.ServeHTTP(w, r)
	})
}

// Performance adds X-Response-Time, Server-Timing, and immutable cache headers for /static/.
func Performance(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		if strings.HasPrefix(r.URL.Path, "/static/") {
			w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
		}
		next.ServeHTTP(w, r)
		durMs := float64(time.Since(start).Microseconds()) / 1000.0
		w.Header().Set("X-Response-Time", fmt.Sprintf("%.2fms", durMs))
		w.Header().Set("Server-Timing", fmt.Sprintf("app;dur=%.2f", durMs))
	})
}

type gzipResponseWriter struct {
	http.ResponseWriter
	Writer io.Writer
}

func (g *gzipResponseWriter) Write(b []byte) (int, error) {
	return g.Writer.Write(b)
}

// GZip compresses responses when the client advertises gzip support.
func GZip(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !strings.Contains(r.Header.Get("Accept-Encoding"), "gzip") {
			next.ServeHTTP(w, r)
			return
		}
		w.Header().Set("Content-Encoding", "gzip")
		w.Header().Add("Vary", "Accept-Encoding")
		gz := gzip.NewWriter(w)
		defer gz.Close()

		next.ServeHTTP(&gzipResponseWriter{ResponseWriter: w, Writer: gz}, r)
	})
}

// Session loads the signed session cookie, ensures a CSRF token, and writes back mutated sessions.
func Session(cfg *config.Config) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			var cookieVal string
			if c, err := r.Cookie(session.CookieName); err == nil {
				cookieVal = c.Value
			}

			sess, err := session.Load(cfg.SecretKey, cookieVal)
			if err != nil {
				sess = &session.Data{}
				sess.MarkDirty()
			}
			sess.EnsureCSRF()

			ctx := context.WithValue(r.Context(), sessionCtxKey, sess)
			rec := &sessionResponseWriter{
				ResponseWriter: w,
				onHeader: func() {
					if sess.IsDirty() || cookieVal == "" {
						token, dumpErr := session.Dump(cfg.SecretKey, sess)
						if dumpErr != nil {
							return
						}
						isHTTPS := r.TLS != nil || strings.EqualFold(r.Header.Get("X-Forwarded-Proto"), "https")
						secure := false
						if cfg.SessionCookieSecure != nil {
							secure = *cfg.SessionCookieSecure
						} else if isHTTPS {
							secure = true
						}
						http.SetCookie(w, &http.Cookie{
							Name:     session.CookieName,
							Value:    token,
							Path:     "/",
							MaxAge:   int(session.MaxAge.Seconds()),
							HttpOnly: true,
							SameSite: http.SameSiteLaxMode,
							Secure:   secure,
						})
					}
				},
			}
			next.ServeHTTP(rec, r.WithContext(ctx))
		})
	}
}

type sessionResponseWriter struct {
	http.ResponseWriter
	headerWritten bool
	onHeader      func()
}

func (s *sessionResponseWriter) WriteHeader(code int) {
	if !s.headerWritten {
		s.headerWritten = true
		s.onHeader()
	}
	s.ResponseWriter.WriteHeader(code)
}

func (s *sessionResponseWriter) Write(b []byte) (int, error) {
	if !s.headerWritten {
		s.headerWritten = true
		s.onHeader()
	}
	return s.ResponseWriter.Write(b)
}
