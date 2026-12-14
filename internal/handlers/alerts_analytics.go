package handlers

import (
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/aeemars/stock-sentinel/internal/middleware"
	"github.com/aeemars/stock-sentinel/internal/session"
	"github.com/aeemars/stock-sentinel/internal/workflow"
)

func (s *Server) AlertsPage(w http.ResponseWriter, r *http.Request) {
	user, ok := s.requireUser(w, r)
	if !ok {
		return
	}

	q := `
		SELECT a.id, a.portfolio_id, a.message, a.created_at, p.name
		FROM alerts a
		JOIN portfolios p ON a.portfolio_id = p.id
		WHERE p.user_id = $1
	`
	args := []any{user.ID}
	argIdx := 2

	var selectedPortfolio *int64
	if pidStr := r.URL.Query().Get("portfolio_id"); pidStr != "" {
		if pid, err := strconv.ParseInt(pidStr, 10, 64); err == nil && pid > 0 {
			selectedPortfolio = &pid
			q += fmt.Sprintf(" AND a.portfolio_id = $%d", argIdx)
			args = append(args, pid)
			argIdx++
		}
	}

	dateFrom := r.URL.Query().Get("date_from")
	if dateFrom != "" {
		if t, err := time.Parse("2006-01-02", dateFrom); err == nil {
			q += fmt.Sprintf(" AND a.created_at >= $%d", argIdx)
			args = append(args, t)
			argIdx++
		}
	}

	dateTo := r.URL.Query().Get("date_to")
	if dateTo != "" {
		if t, err := time.Parse("2006-01-02", dateTo); err == nil {
			q += fmt.Sprintf(" AND a.created_at < $%d", argIdx)
			args = append(args, t.Add(24*time.Hour))
			argIdx++
		}
	}

	q += " ORDER BY a.created_at DESC LIMIT 50"

	rows, err := s.Pool.Query(r.Context(), q, args...)
	if err != nil {
		http.Error(w, "Database error", http.StatusInternalServerError)
		return
	}
	defer rows.Close()

	var alerts []AlertSummary
	for rows.Next() {
		var a AlertSummary
		if err := rows.Scan(&a.ID, &a.PortfolioID, &a.Message, &a.CreatedAt, &a.PortfolioName); err == nil {
			alerts = append(alerts, a)
		}
	}

	pRows, err := s.Pool.Query(r.Context(), `SELECT id, name FROM portfolios WHERE user_id = $1 ORDER BY id`, user.ID)
	var allPortfolios []PortfolioSummary
	if err == nil {
		defer pRows.Close()
		for pRows.Next() {
			var p PortfolioSummary
			if err := pRows.Scan(&p.ID, &p.Name); err == nil {
				allPortfolios = append(allPortfolios, p)
			}
		}
	}

	s.render(w, r, "alerts.html", map[string]any{
		"User":              user,
		"Alerts":            alerts,
		"AllPortfolios":     allPortfolios,
		"SelectedPortfolio": selectedPortfolio,
		"DateFrom":          dateFrom,
		"DateTo":            dateTo,
	})
}

func (s *Server) DismissAlert(w http.ResponseWriter, r *http.Request) {
	if !s.verifyCSRF(w, r) {
		return
	}
	user, ok := s.requireUser(w, r)
	if !ok {
		return
	}
	aid, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		redirect303(w, r, "/alerts")
		return
	}

	tag, err := s.Pool.Exec(r.Context(), `
		DELETE FROM alerts a
		USING portfolios p
		WHERE a.portfolio_id = p.id AND a.id = $1 AND p.user_id = $2
	`, aid, user.ID)

	sess := middleware.FromContext(r.Context())
	if err != nil || tag.RowsAffected() == 0 {
		sess.AddFlash("error", "Alert not found")
	} else {
		s.Cache.InvalidateUser(user.ID)
		sess.AddFlash("success", "Alert dismissed")
	}

	dest := "/alerts"
	if ref := r.Referer(); session.IsSafeRedirect(r, ref) {
		dest = ref
	}
	redirect303(w, r, dest)
}

func (s *Server) ScanAlertsAI(w http.ResponseWriter, r *http.Request) {
	if !s.verifyCSRF(w, r) {
		return
	}
	user, ok := s.requireUser(w, r)
	if !ok {
		return
	}

	sess := middleware.FromContext(r.Context())
	if err := workflow.RunRootWorkflow(r.Context(), s.Pool, s.Cfg, nil, &user.ID); err != nil {
		sess.AddFlash("error", fmt.Sprintf("Failed to run AI scan: %v", err))
	} else {
		s.Cache.InvalidateUser(user.ID)
		sess.AddFlash("success", "AI analysis scan completed across all your portfolios!")
	}
	redirect303(w, r, "/alerts")
}

func (s *Server) AnalyticsPage(w http.ResponseWriter, r *http.Request) {
	user, ok := s.requireUser(w, r)
	if !ok {
		return
	}

	cacheKey := fmt.Sprintf("data:user:%d:analytics", user.ID)
	if cached, hit := s.Cache.Get(cacheKey); hit {
		if payload, ok := cached.(map[string]any); ok {
			payload["User"] = user
			s.render(w, r, "analytics.html", payload)
			return
		}
	}

	pRows, err := s.Pool.Query(r.Context(), `SELECT id, name FROM portfolios WHERE user_id = $1 ORDER BY id`, user.ID)
	if err != nil {
		http.Error(w, "Database error", http.StatusInternalServerError)
		return
	}
	var portfolios []PortfolioSummary
	for pRows.Next() {
		var p PortfolioSummary
		if err := pRows.Scan(&p.ID, &p.Name); err == nil {
			portfolios = append(portfolios, p)
		}
	}
	pRows.Close()

	if len(portfolios) > 0 {
		go s.Market.BackgroundSyncUserPrices(r.Context(), s.Pool, user.ID, 120*time.Second)
	}

	hRows, err := s.Pool.Query(r.Context(), `
		SELECT h.id, h.ticker, h.shares, COALESCE(h.currency, 'USD'), h.last_price, h.portfolio_id, p.name
		FROM holdings h
		JOIN portfolios p ON h.portfolio_id = p.id
		WHERE p.user_id = $1
		ORDER BY h.ticker
	`, user.ID)
	var totalValue float64
	uniqueTickers := map[string]struct{}{}
	totalHoldings := 0
	type portfolioStat struct {
		Name     string  `json:"name"`
		Holdings int     `json:"holdings"`
		Value    float64 `json:"value"`
	}
	statByPID := map[int64]*portfolioStat{}
	for _, p := range portfolios {
		statByPID[p.ID] = &portfolioStat{Name: p.Name}
	}

	if err == nil {
		defer hRows.Close()
		for hRows.Next() {
			var id, pid int64
			var ticker, curr, pName string
			var shares float64
			var lastPrice *float64
			if err := hRows.Scan(&id, &ticker, &shares, &curr, &lastPrice, &pid, &pName); err != nil {
				continue
			}
			totalHoldings++
			uniqueTickers[strings.ToUpper(ticker)] = struct{}{}
			mv := 0.0
			if lastPrice != nil {
				mv = round2(shares * *lastPrice)
			}
			totalValue += mv
			if st := statByPID[pid]; st != nil {
				st.Holdings++
				st.Value = round2(st.Value + mv)
			}
		}
	}

	var stats []portfolioStat
	for _, p := range portfolios {
		stats = append(stats, *statByPID[p.ID])
	}

	payload := map[string]any{
		"User":           user,
		"TotalValue":     round2(totalValue),
		"TotalHoldings":  totalHoldings,
		"UniqueTickers":  len(uniqueTickers),
		"PortfolioStats": stats,
	}
	s.Cache.Set(cacheKey, payload, 30*time.Second)
	s.render(w, r, "analytics.html", payload)
}

func (s *Server) RunWorkflowAPI(w http.ResponseWriter, r *http.Request) {
	if s.Cfg.CronSecret == "" {
		writeJSON(w, http.StatusServiceUnavailable, map[string]string{"detail": "CRON_SECRET is not configured"})
		return
	}
	if !verifyBearer(r.Header.Get("Authorization"), s.Cfg.CronSecret) {
		writeJSON(w, http.StatusUnauthorized, map[string]string{"detail": "Unauthorized"})
		return
	}
	if err := workflow.RunRootWorkflow(r.Context(), s.Pool, s.Cfg, nil, nil); err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"detail": "Internal workflow execution error"})
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"status": "success"})
}
