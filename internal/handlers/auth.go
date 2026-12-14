package handlers

import (
	"fmt"
	"net/http"
	"strings"

	"github.com/aeemars/stock-sentinel/internal/auth"
	"github.com/aeemars/stock-sentinel/internal/middleware"
	"github.com/aeemars/stock-sentinel/internal/session"
)

func (s *Server) RegisterPage(w http.ResponseWriter, r *http.Request) {
	if s.currentUserOptional(r) != nil {
		redirect303(w, r, "/dashboard")
		return
	}
	s.render(w, r, "register.html", nil)
}

func (s *Server) RegisterPost(w http.ResponseWriter, r *http.Request) {
	if !s.verifyCSRF(w, r) {
		return
	}
	if s.currentUserOptional(r) != nil {
		redirect303(w, r, "/dashboard")
		return
	}

	sess := middleware.FromContext(r.Context())
	ip := clientIP(r)
	regKey := "reg:" + ip
	if locked, _ := s.RegLimiter.IsLocked(regKey); locked {
		sess.AddFlash("error", "Too many registration attempts from this address. Please wait a few minutes.")
		s.render(w, r, "register.html", nil)
		return
	}

	username := strings.TrimSpace(r.FormValue("username"))
	email := strings.ToLower(strings.TrimSpace(r.FormValue("email")))
	password := r.FormValue("password")
	confirm := r.FormValue("confirm_password")

	var errs []string
	if len(username) < 3 || len(username) > 50 {
		errs = append(errs, "Username must be between 3 and 50 characters.")
	}
	if email == "" || !strings.Contains(email, "@") || len(email) > 255 {
		errs = append(errs, "A valid email address is required.")
	}
	if len(password) < 8 {
		errs = append(errs, "Password must be at least 8 characters.")
	} else if len(password) > 72 {
		errs = append(errs, "Password cannot exceed 72 characters.")
	}
	if password != confirm {
		errs = append(errs, "Passwords do not match.")
	}

	if len(errs) > 0 {
		s.RegLimiter.RecordFailure(regKey)
		for _, e := range errs {
			sess.AddFlash("error", e)
		}
		s.render(w, r, "register.html", map[string]any{"Username": username, "Email": email})
		return
	}

	var existingID int64
	err := s.Pool.QueryRow(r.Context(), `SELECT id FROM users WHERE username = $1 OR email = $2`, username, email).Scan(&existingID)
	if err == nil && existingID > 0 {
		s.RegLimiter.RecordFailure(regKey)
		sess.AddFlash("error", "Username or email already taken.")
		s.render(w, r, "register.html", map[string]any{"Username": username, "Email": email})
		return
	}

	pwHash, err := auth.HashPassword(password)
	if err != nil {
		sess.AddFlash("error", "Failed to process password.")
		s.render(w, r, "register.html", map[string]any{"Username": username, "Email": email})
		return
	}

	var newID int64
	if err := s.Pool.QueryRow(
		r.Context(),
		`INSERT INTO users (username, email, password_hash) VALUES ($1, $2, $3) RETURNING id`,
		username, email, pwHash,
	).Scan(&newID); err != nil {
		sess.AddFlash("error", fmt.Sprintf("Registration error: %v", err))
		s.render(w, r, "register.html", map[string]any{"Username": username, "Email": email})
		return
	}

	s.RegLimiter.Reset(regKey)
	sess.UserID = newID
	sess.CSRFToken = session.RandomToken(32)
	sess.Flashes = nil
	sess.AddFlash("success", fmt.Sprintf("Welcome aboard, %s!", username))
	redirect303(w, r, "/dashboard")
}

func (s *Server) LoginPage(w http.ResponseWriter, r *http.Request) {
	if s.currentUserOptional(r) != nil {
		redirect303(w, r, "/dashboard")
		return
	}
	s.render(w, r, "login.html", nil)
}

func (s *Server) LoginPost(w http.ResponseWriter, r *http.Request) {
	if !s.verifyCSRF(w, r) {
		return
	}
	if s.currentUserOptional(r) != nil {
		redirect303(w, r, "/dashboard")
		return
	}

	sess := middleware.FromContext(r.Context())
	identifier := strings.TrimSpace(r.FormValue("identifier"))
	password := r.FormValue("password")
	if identifier == "" || password == "" {
		sess.AddFlash("error", "Both username/email and password are required.")
		s.render(w, r, "login.html", map[string]any{"Identifier": identifier})
		return
	}

	rateKey := fmt.Sprintf("login:%s:%s", clientIP(r), strings.ToLower(identifier))
	if locked, _ := s.LoginLimiter.IsLocked(rateKey); locked {
		sess.AddFlash("error", fmt.Sprintf("Too many failed login attempts. Please wait %d seconds before trying again.", s.Cfg.LoginLockoutSeconds))
		s.render(w, r, "login.html", map[string]any{"Identifier": identifier})
		return
	}

	user, pwHash, err := auth.GetUserWithHash(r.Context(), s.Pool, identifier)
	if err != nil || user == nil || !auth.CheckPassword(password, pwHash) {
		s.LoginLimiter.RecordFailure(rateKey)
		sess.AddFlash("error", "Invalid username/email or password.")
		s.render(w, r, "login.html", map[string]any{"Identifier": identifier})
		return
	}

	s.LoginLimiter.Reset(rateKey)
	sess.UserID = user.ID
	sess.CSRFToken = session.RandomToken(32)
	sess.Flashes = nil
	sess.AddFlash("success", fmt.Sprintf("Welcome back, %s!", user.Username))

	nextURL := r.URL.Query().Get("next")
	if session.IsSafeRedirect(r, nextURL) {
		redirect303(w, r, nextURL)
		return
	}
	redirect303(w, r, "/dashboard")
}

func (s *Server) Logout(w http.ResponseWriter, r *http.Request) {
	user, ok := s.requireUser(w, r)
	if !ok {
		return
	}
	s.Cache.InvalidateUser(user.ID)
	sess := middleware.FromContext(r.Context())
	sess.UserID = 0
	sess.Flashes = nil
	sess.AddFlash("success", "You have been signed out.")
	http.SetCookie(w, &http.Cookie{
		Name:     session.CookieName,
		Value:    "",
		Path:     "/",
		MaxAge:   -1,
		HttpOnly: true,
		SameSite: http.SameSiteLaxMode,
	})
	redirect303(w, r, "/login")
}
