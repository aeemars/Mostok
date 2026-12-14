package handlers

import (
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/aeemars/stock-sentinel/internal/email"
	"github.com/aeemars/stock-sentinel/internal/middleware"
)

type PortfolioSummary struct {
	ID            int64
	Name          string
	Description   string
	HoldingsCount int
	CreatedAt     time.Time
}

type AlertSummary struct {
	ID            int64
	PortfolioID   int64
	PortfolioName string
	Message       string
	CreatedAt     time.Time
}

func (s *Server) Index(w http.ResponseWriter, r *http.Request) {
	redirect303(w, r, "/dashboard")
}

func (s *Server) Dashboard(w http.ResponseWriter, r *http.Request) {
	user, ok := s.requireUser(w, r)
	if !ok {
		return
	}

	cacheKey := fmt.Sprintf("data:user:%d:dashboard", user.ID)
	if cached, hit := s.Cache.Get(cacheKey); hit {
		if payload, ok := cached.(map[string]any); ok {
			payload["User"] = user
			s.render(w, r, "dashboard.html", payload)
			return
		}
	}

	rows, err := s.Pool.Query(r.Context(), `
		SELECT p.id, p.name, COALESCE(p.description, ''), p.created_at,
		       COALESCE(h_counts.cnt, 0) AS holdings_count
		FROM portfolios p
		LEFT JOIN (
			SELECT portfolio_id, COUNT(*) AS cnt
			FROM holdings
			GROUP BY portfolio_id
		) h_counts ON p.id = h_counts.portfolio_id
		WHERE p.user_id = $1
		ORDER BY p.id
	`, user.ID)
	if err != nil {
		http.Error(w, "Database error", http.StatusInternalServerError)
		return
	}
	defer rows.Close()

	var portfolios []PortfolioSummary
	totalHoldings := 0
	for rows.Next() {
		var p PortfolioSummary
		if err := rows.Scan(&p.ID, &p.Name, &p.Description, &p.CreatedAt, &p.HoldingsCount); err == nil {
			totalHoldings += p.HoldingsCount
			portfolios = append(portfolios, p)
		}
	}

	alertRows, err := s.Pool.Query(r.Context(), `
		SELECT a.id, a.portfolio_id, a.message, a.created_at, p.name
		FROM alerts a
		JOIN portfolios p ON a.portfolio_id = p.id
		WHERE p.user_id = $1
		ORDER BY a.created_at DESC
		LIMIT 4
	`, user.ID)
	var recentAlerts []AlertSummary
	if err == nil {
		defer alertRows.Close()
		for alertRows.Next() {
			var a AlertSummary
			if err := alertRows.Scan(&a.ID, &a.PortfolioID, &a.Message, &a.CreatedAt, &a.PortfolioName); err == nil {
				recentAlerts = append(recentAlerts, a)
			}
		}
	}

	payload := map[string]any{
		"User":             user,
		"Portfolios":       portfolios,
		"TotalHoldings":    totalHoldings,
		"RecentAIAlerts":   recentAlerts,
	}
	s.Cache.Set(cacheKey, payload, 30*time.Second)
	s.render(w, r, "dashboard.html", payload)
}

func (s *Server) SettingsPage(w http.ResponseWriter, r *http.Request) {
	user, ok := s.requireUser(w, r)
	if !ok {
		return
	}
	s.render(w, r, "settings.html", map[string]any{"User": user})
}

func (s *Server) SupportPage(w http.ResponseWriter, r *http.Request) {
	user, ok := s.requireUser(w, r)
	if !ok {
		return
	}
	s.render(w, r, "support.html", map[string]any{"User": user})
}

func (s *Server) SupportContact(w http.ResponseWriter, r *http.Request) {
	if !s.verifyCSRF(w, r) {
		return
	}
	user, ok := s.requireUser(w, r)
	if !ok {
		return
	}

	subject := strings.Join(strings.Fields(r.FormValue("subject")), " ")
	category := strings.ToLower(strings.Join(strings.Fields(r.FormValue("category")), " "))
	if category == "" {
		category = "question"
	}
	message := strings.TrimSpace(r.FormValue("message"))

	sess := middleware.FromContext(r.Context())
	if subject == "" {
		if r.Header.Get("Accept") == "application/json" {
			writeJSON(w, http.StatusUnprocessableEntity, map[string]string{"status": "error", "detail": "Subject is required."})
			return
		}
		sess.AddFlash("error", "Subject is required.")
		redirect303(w, r, "/support")
		return
	}
	if message == "" {
		if r.Header.Get("Accept") == "application/json" {
			writeJSON(w, http.StatusUnprocessableEntity, map[string]string{"status": "error", "detail": "Message is required."})
			return
		}
		sess.AddFlash("error", "Message is required.")
		redirect303(w, r, "/support")
		return
	}

	go email.SendSupportEmail(s.Cfg, user.Username, user.Email, category, subject, message)

	const successMsg = "The support team will get back to you shortly."
	sess.AddFlash("success", "Success! "+successMsg)
	if r.Header.Get("Accept") == "application/json" {
		writeJSON(w, http.StatusOK, map[string]string{"status": "success", "message": successMsg})
		return
	}
	redirect303(w, r, "/support")
}
