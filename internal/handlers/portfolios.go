package handlers

import (
	"context"
	"fmt"
	"math"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/aeemars/stock-sentinel/internal/market"
	"github.com/aeemars/stock-sentinel/internal/middleware"
	"github.com/aeemars/stock-sentinel/internal/workflow"
)

// HoldingView represents a holding row with computed P&L metrics.
type HoldingView struct {
	ID             int64    `json:"id"`
	PortfolioID    int64    `json:"-"`
	Ticker         string   `json:"ticker"`
	Currency       string   `json:"currency"`
	CurrencySymbol string   `json:"currency_symbol"`
	IsCrypto       bool     `json:"is_crypto"`
	AssetType      string   `json:"asset_type"`
	Shares         float64  `json:"shares"`
	BuyPrice       *float64 `json:"buy_price"`
	LastPrice      *float64 `json:"last_price"`
	CostBasis      float64  `json:"cost_basis"`
	MarketValue    float64  `json:"market_value"`
	PnL            float64  `json:"pnl"`
	PnLPct         float64  `json:"pnl_pct"`
	UpdatedAt      *string  `json:"updated_at"`
}

func round2(v float64) float64 { return math.Round(v*100) / 100 }
func round4(v float64) float64 { return math.Round(v*10000) / 10000 }

// CalculateHoldingMetrics computes cost_basis, market_value, pnl, and pnl_pct matching Stock-Sentinel.
func CalculateHoldingMetrics(shares float64, buyPrice, lastPrice *float64) (costBasis, marketValue, pnl, pnlPct float64) {
	if buyPrice != nil {
		costBasis = round2(shares * *buyPrice)
	}
	if lastPrice != nil {
		marketValue = round2(shares * *lastPrice)
	}
	if buyPrice != nil && lastPrice != nil && costBasis > 0 {
		pnl = round2(marketValue - costBasis)
		pnlPct = round2((pnl / costBasis) * 100)
	}
	return costBasis, marketValue, pnl, pnlPct
}

func (s *Server) CreatePortfolio(w http.ResponseWriter, r *http.Request) {
	if !s.verifyCSRF(w, r) {
		return
	}
	user, ok := s.requireUser(w, r)
	if !ok {
		return
	}

	sess := middleware.FromContext(r.Context())
	name := strings.TrimSpace(r.FormValue("name"))
	desc := strings.TrimSpace(r.FormValue("description"))
	if name == "" {
		sess.AddFlash("error", "Portfolio name is required")
		redirect303(w, r, "/dashboard")
		return
	}

	var id int64
	if err := s.Pool.QueryRow(
		r.Context(),
		`INSERT INTO portfolios (user_id, name, description) VALUES ($1, $2, $3) RETURNING id`,
		user.ID, name, desc,
	).Scan(&id); err != nil {
		sess.AddFlash("error", fmt.Sprintf("Error creating portfolio: %v", err))
		redirect303(w, r, "/dashboard")
		return
	}

	s.Cache.InvalidateUserPortfolios(user.ID)
	sess.AddFlash("success", "Portfolio created")
	redirect303(w, r, fmt.Sprintf("/portfolio/%d", id))
}

func (s *Server) ViewPortfolio(w http.ResponseWriter, r *http.Request) {
	user, ok := s.requireUser(w, r)
	if !ok {
		return
	}
	pid, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		redirect303(w, r, "/dashboard")
		return
	}

	var pName, pDesc string
	var pCreated time.Time
	err = s.Pool.QueryRow(
		r.Context(),
		`SELECT name, COALESCE(description, ''), created_at FROM portfolios WHERE id = $1 AND user_id = $2`,
		pid, user.ID,
	).Scan(&pName, &pDesc, &pCreated)
	if err != nil {
		middleware.FromContext(r.Context()).AddFlash("error", "Portfolio not found")
		redirect303(w, r, "/dashboard")
		return
	}

	rows, err := s.Pool.Query(r.Context(), `
		SELECT id, ticker, shares, buy_price, last_price, COALESCE(currency, 'USD'), last_price_updated_at
		FROM holdings WHERE portfolio_id = $1 ORDER BY ticker ASC
	`, pid)
	if err != nil {
		http.Error(w, "Database error", http.StatusInternalServerError)
		return
	}
	defer rows.Close()

	var holdings []HoldingView
	var totalCost, totalMarket float64
	for rows.Next() {
		var h HoldingView
		var ts *time.Time
		if err := rows.Scan(&h.ID, &h.Ticker, &h.Shares, &h.BuyPrice, &h.LastPrice, &h.Currency, &ts); err != nil {
			continue
		}
		h.PortfolioID = pid
		h.CurrencySymbol = "$"
		h.IsCrypto = market.IsCryptoTicker(h.Ticker)
		h.AssetType = market.GetAssetType(h.Ticker)
		h.CostBasis, h.MarketValue, h.PnL, h.PnLPct = CalculateHoldingMetrics(h.Shares, h.BuyPrice, h.LastPrice)
		if h.BuyPrice != nil {
			bp := round2(*h.BuyPrice)
			h.BuyPrice = &bp
		}
		if h.LastPrice != nil {
			lp := round2(*h.LastPrice)
			h.LastPrice = &lp
		}
		if ts != nil {
			sTS := ts.Format("15:04:05")
			h.UpdatedAt = &sTS
		}
		totalCost += h.CostBasis
		totalMarket += h.MarketValue
		holdings = append(holdings, h)
	}

	totalPnL := round2(totalMarket - totalCost)
	totalPnLPct := 0.0
	if totalCost > 0 {
		totalPnLPct = round2((totalPnL / totalCost) * 100)
	}

	s.render(w, r, "portfolio.html", map[string]any{
		"User":        user,
		"Portfolio":   PortfolioSummary{ID: pid, Name: pName, Description: pDesc, CreatedAt: pCreated, HoldingsCount: len(holdings)},
		"Holdings":    holdings,
		"TotalCost":   round2(totalCost),
		"TotalValue":  round2(totalMarket),
		"TotalPnL":    totalPnL,
		"TotalPnLPct": totalPnLPct,
	})
}

func (s *Server) EditPortfolio(w http.ResponseWriter, r *http.Request) {
	user, ok := s.requireUser(w, r)
	if !ok {
		return
	}
	pid, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		redirect303(w, r, "/dashboard")
		return
	}

	if r.Method == http.MethodPost {
		if !s.verifyCSRF(w, r) {
			return
		}
		name := strings.TrimSpace(r.FormValue("name"))
		desc := strings.TrimSpace(r.FormValue("description"))
		sess := middleware.FromContext(r.Context())
		if name == "" {
			sess.AddFlash("error", "Portfolio name is required")
			redirect303(w, r, fmt.Sprintf("/portfolio/%d/edit", pid))
			return
		}
		_, err := s.Pool.Exec(
			r.Context(),
			`UPDATE portfolios SET name = $1, description = $2, updated_at = NOW() WHERE id = $3 AND user_id = $4`,
			name, desc, pid, user.ID,
		)
		if err != nil {
			sess.AddFlash("error", "Failed to update portfolio")
		} else {
			s.Cache.InvalidateUserPortfolios(user.ID)
			sess.AddFlash("success", "Portfolio updated")
		}
		redirect303(w, r, fmt.Sprintf("/portfolio/%d", pid))
		return
	}

	var pName, pDesc string
	if err := s.Pool.QueryRow(
		r.Context(),
		`SELECT name, COALESCE(description, '') FROM portfolios WHERE id = $1 AND user_id = $2`,
		pid, user.ID,
	).Scan(&pName, &pDesc); err != nil {
		redirect303(w, r, "/dashboard")
		return
	}
	s.render(w, r, "portfolio.html", map[string]any{
		"User":      user,
		"Portfolio": PortfolioSummary{ID: pid, Name: pName, Description: pDesc},
		"EditMode":  true,
	})
}

func (s *Server) DeletePortfolio(w http.ResponseWriter, r *http.Request) {
	if !s.verifyCSRF(w, r) {
		return
	}
	user, ok := s.requireUser(w, r)
	if !ok {
		return
	}
	pid, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		redirect303(w, r, "/dashboard")
		return
	}

	tag, err := s.Pool.Exec(r.Context(), `DELETE FROM portfolios WHERE id = $1 AND user_id = $2`, pid, user.ID)
	sess := middleware.FromContext(r.Context())
	if err != nil || tag.RowsAffected() == 0 {
		sess.AddFlash("error", "Portfolio not found")
	} else {
		s.Cache.InvalidateUserPortfolios(user.ID)
		sess.AddFlash("success", "Portfolio deleted")
	}
	redirect303(w, r, "/dashboard")
}

func (s *Server) RefreshPortfolioPrices(w http.ResponseWriter, r *http.Request) {
	if !s.verifyCSRF(w, r) {
		return
	}
	user, ok := s.requireUser(w, r)
	if !ok {
		return
	}
	pid, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		redirect303(w, r, "/dashboard")
		return
	}

	var exists int64
	if err := s.Pool.QueryRow(r.Context(), `SELECT id FROM portfolios WHERE id = $1 AND user_id = $2`, pid, user.ID).Scan(&exists); err != nil {
		middleware.FromContext(r.Context()).AddFlash("error", "Portfolio not found")
		redirect303(w, r, "/dashboard")
		return
	}

	sess := middleware.FromContext(r.Context())
	if err := s.Market.SyncPortfolioPrices(r.Context(), s.Pool, pid, market.DefaultCacheTTL, true); err != nil {
		sess.AddFlash("error", fmt.Sprintf("Error refreshing prices: %v", err))
	} else {
		s.Cache.InvalidateUser(user.ID)
		s.Cache.Delete(fmt.Sprintf("data:live_prices:%d:%d", user.ID, pid))
		sess.AddFlash("success", "Prices refreshed successfully")
	}
	redirect303(w, r, fmt.Sprintf("/portfolio/%d", pid))
}

func (s *Server) GetPortfolioLivePrices(w http.ResponseWriter, r *http.Request) {
	user, ok := s.requireUser(w, r)
	if !ok {
		return
	}
	pid, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		writeJSON(w, http.StatusNotFound, map[string]string{"detail": "Portfolio not found"})
		return
	}

	var exists int64
	if err := s.Pool.QueryRow(r.Context(), `SELECT id FROM portfolios WHERE id = $1 AND user_id = $2`, pid, user.ID).Scan(&exists); err != nil {
		writeJSON(w, http.StatusNotFound, map[string]string{"detail": "Portfolio not found"})
		return
	}

	force := r.URL.Query().Get("force") == "true" || r.URL.Query().Get("force") == "1"
	cacheKey := fmt.Sprintf("data:live_prices:%d:%d", user.ID, pid)
	if !force {
		if cached, hit := s.Cache.Get(cacheKey); hit {
			writeJSON(w, http.StatusOK, cached)
			return
		}
	}

	if force {
		_ = s.Market.SyncPortfolioPrices(r.Context(), s.Pool, pid, market.DefaultCacheTTL, true)
		s.Cache.InvalidateUser(user.ID)
	}

	rows, err := s.Pool.Query(r.Context(), `
		SELECT id, ticker, shares, buy_price, last_price, COALESCE(currency, 'USD'), last_price_updated_at
		FROM holdings WHERE portfolio_id = $1 ORDER BY ticker ASC
	`, pid)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"detail": "Database error"})
		return
	}
	defer rows.Close()

	var results []HoldingView
	var totalCost, totalMarket float64
	var latestUpdate *time.Time
	needsSync := false

	for rows.Next() {
		var h HoldingView
		var ts *time.Time
		if err := rows.Scan(&h.ID, &h.Ticker, &h.Shares, &h.BuyPrice, &h.LastPrice, &h.Currency, &ts); err != nil {
			continue
		}
		h.CurrencySymbol = "$"
		h.IsCrypto = market.IsCryptoTicker(h.Ticker)
		h.AssetType = market.GetAssetType(h.Ticker)
		h.CostBasis, h.MarketValue, h.PnL, h.PnLPct = CalculateHoldingMetrics(h.Shares, h.BuyPrice, h.LastPrice)
		if h.BuyPrice != nil {
			bp := round2(*h.BuyPrice)
			h.BuyPrice = &bp
		}
		if h.LastPrice != nil {
			lp := round2(*h.LastPrice)
			h.LastPrice = &lp
		}
		if ts != nil {
			if latestUpdate == nil || ts.After(*latestUpdate) {
				latestUpdate = ts
			}
			if time.Since(*ts) > 30*time.Second {
				needsSync = true
			}
			sTS := ts.Format("15:04:05")
			h.UpdatedAt = &sTS
		} else {
			needsSync = true
		}

		totalCost += h.CostBasis
		totalMarket += h.MarketValue
		results = append(results, h)
	}

	if needsSync && len(results) > 0 && !force {
		go func(portfolioID int64) {
			ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
			defer cancel()
			_ = s.Market.SyncPortfolioPrices(ctx, s.Pool, portfolioID, 30*time.Second, false)
		}(pid)
	}

	totalPnL := round2(totalMarket - totalCost)
	totalPnLPct := 0.0
	if totalCost > 0 {
		totalPnLPct = round2((totalPnL / totalCost) * 100)
	}
	var updatedStr *string
	if latestUpdate != nil {
		sTS := latestUpdate.Format("15:04:05")
		updatedStr = &sTS
	}

	payload := map[string]any{
		"holdings":           results,
		"total_cost":         round2(totalCost),
		"total_market_value": round2(totalMarket),
		"total_pnl":          totalPnL,
		"total_pnl_pct":      totalPnLPct,
		"updated_at":         updatedStr,
	}
	s.Cache.Set(cacheKey, payload, 15*time.Second)
	writeJSON(w, http.StatusOK, payload)
}

func (s *Server) AnalyzePortfolioAI(w http.ResponseWriter, r *http.Request) {
	if !s.verifyCSRF(w, r) {
		return
	}
	user, ok := s.requireUser(w, r)
	if !ok {
		return
	}
	pid, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		redirect303(w, r, "/dashboard")
		return
	}

	var exists int64
	if err := s.Pool.QueryRow(r.Context(), `SELECT id FROM portfolios WHERE id = $1 AND user_id = $2`, pid, user.ID).Scan(&exists); err != nil {
		middleware.FromContext(r.Context()).AddFlash("error", "Portfolio not found")
		redirect303(w, r, "/dashboard")
		return
	}

	sess := middleware.FromContext(r.Context())
	if err := workflow.RunRootWorkflow(r.Context(), s.Pool, s.Cfg, &pid, nil); err != nil {
		sess.AddFlash("error", fmt.Sprintf("Failed to run AI analysis: %v", err))
	} else {
		s.Cache.InvalidateUser(user.ID)
		sess.AddFlash("success", "AI analysis completed! New alerts generated.")
	}
	redirect303(w, r, fmt.Sprintf("/portfolio/%d", pid))
}
