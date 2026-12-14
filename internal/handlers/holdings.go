package handlers

import (
	"fmt"
	"math"
	"net/http"
	"regexp"
	"strconv"
	"strings"

	"github.com/aeemars/stock-sentinel/internal/market"
	"github.com/aeemars/stock-sentinel/internal/middleware"
	"github.com/jackc/pgx/v5"
)

var tickerRegex = regexp.MustCompile(`^[A-Z0-9.\-:]{1,20}$`)

// WeightedAvgBuyPrice computes the weighted average buy price across two lots, rounded to 4 decimals.
func WeightedAvgBuyPrice(prevShares, prevPrice, addedShares, addedPrice float64) float64 {
	total := prevShares + addedShares
	if total <= 0 {
		return 0
	}
	return round4(((prevShares * prevPrice) + (addedShares * addedPrice)) / total)
}

func (s *Server) CreateHolding(w http.ResponseWriter, r *http.Request) {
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

	sess := middleware.FromContext(r.Context())
	dest := fmt.Sprintf("/portfolio/%d", pid)

	ticker := market.NormalizeCryptoTicker(strings.ToUpper(strings.TrimSpace(r.FormValue("ticker"))))
	sharesStr := strings.TrimSpace(r.FormValue("shares"))
	buyPriceStr := strings.TrimSpace(r.FormValue("buy_price"))

	if ticker == "" || sharesStr == "" {
		sess.AddFlash("error", "Ticker and shares are required")
		redirect303(w, r, dest)
		return
	}
	if !tickerRegex.MatchString(ticker) {
		sess.AddFlash("error", "Invalid ticker symbol format. Use 1-20 alphanumeric characters (e.g. AAPL, BTC-USD).")
		redirect303(w, r, dest)
		return
	}

	sharesVal, err := strconv.ParseFloat(sharesStr, 64)
	if err != nil || math.IsNaN(sharesVal) || math.IsInf(sharesVal, 0) || sharesVal <= 0 || sharesVal > 10_000_000 {
		sess.AddFlash("error", "Shares must be a positive number up to 10,000,000.")
		redirect303(w, r, dest)
		return
	}

	var entryPrice *float64
	if buyPriceStr != "" {
		bp, err := strconv.ParseFloat(buyPriceStr, 64)
		if err != nil || math.IsNaN(bp) || math.IsInf(bp, 0) || bp <= 0 || bp > 10_000_000 {
			sess.AddFlash("error", "Buy price must be a positive number up to $10,000,000.")
			redirect303(w, r, dest)
			return
		}
		entryPrice = &bp
	}

	var marketPricePtr *float64
	if mp, ok := s.Market.FetchSingleTickerPrice(r.Context(), ticker, market.DefaultCacheTTL, false); ok {
		marketPricePtr = &mp
	}
	if entryPrice == nil {
		entryPrice = marketPricePtr
	}

	var ownerCheck int64
	if err := s.Pool.QueryRow(r.Context(), `SELECT id FROM portfolios WHERE id = $1 AND user_id = $2`, pid, user.ID).Scan(&ownerCheck); err != nil {
		sess.AddFlash("error", "Portfolio not found")
		redirect303(w, r, "/dashboard")
		return
	}

	tx, err := s.Pool.Begin(r.Context())
	if err != nil {
		sess.AddFlash("error", "Database error")
		redirect303(w, r, dest)
		return
	}
	defer func() { _ = tx.Rollback(r.Context()) }()

	var existingID int64
	var sharesPrev float64
	var prevBuy, prevLast *float64
	err = tx.QueryRow(
		r.Context(),
		`SELECT id, shares, buy_price, last_price FROM holdings WHERE portfolio_id = $1 AND ticker = $2`,
		pid, ticker,
	).Scan(&existingID, &sharesPrev, &prevBuy, &prevLast)

	if err == nil {
		sharesTotal := sharesPrev + sharesVal
		effectivePrev := prevBuy
		if effectivePrev == nil {
			effectivePrev = prevLast
		}
		if effectivePrev == nil {
			effectivePrev = entryPrice
		}

		var newBuy *float64
		if entryPrice != nil {
			if effectivePrev != nil && sharesPrev > 0 {
				v := WeightedAvgBuyPrice(sharesPrev, *effectivePrev, sharesVal, *entryPrice)
				newBuy = &v
			} else {
				newBuy = entryPrice
			}
		} else {
			newBuy = effectivePrev
		}

		if _, err := tx.Exec(r.Context(), `
			UPDATE holdings
			SET shares = $1,
			    buy_price = $2,
			    last_price = COALESCE($3, last_price),
			    last_price_updated_at = CASE WHEN $3 IS NOT NULL THEN CURRENT_TIMESTAMP ELSE last_price_updated_at END,
			    updated_at = CURRENT_TIMESTAMP
			WHERE id = $4
		`, sharesTotal, newBuy, marketPricePtr, existingID); err != nil {
			sess.AddFlash("error", "Failed to update holding")
			redirect303(w, r, dest)
			return
		}

		var valBefore, valAfter *float64
		if effectivePrev != nil {
			vb := sharesPrev * *effectivePrev
			valBefore = &vb
		}
		if newBuy != nil {
			va := sharesTotal * *newBuy
			valAfter = &va
		}

		_, _ = tx.Exec(r.Context(), `
			INSERT INTO holding_snapshots (holding_id, portfolio_id, ticker, event, shares_delta, shares_total, price_at_event, value_before, value_after)
			VALUES ($1, $2, $3, 'add', $4, $5, $6, $7, $8)
		`, existingID, pid, ticker, sharesVal, sharesTotal, entryPrice, valBefore, valAfter)
	} else if err == pgx.ErrNoRows {
		var newHoldingID int64
		if err := tx.QueryRow(r.Context(), `
			INSERT INTO holdings (portfolio_id, ticker, shares, buy_price, currency, last_price, last_price_updated_at)
			VALUES ($1, $2, $3, $4, 'USD', $5, CASE WHEN $5 IS NOT NULL THEN CURRENT_TIMESTAMP ELSE NULL END)
			RETURNING id
		`, pid, ticker, sharesVal, entryPrice, marketPricePtr).Scan(&newHoldingID); err != nil {
			sess.AddFlash("error", "Failed to create holding")
			redirect303(w, r, dest)
			return
		}

		var valAfter *float64
		if entryPrice != nil {
			va := sharesVal * *entryPrice
			valAfter = &va
		}
		_, _ = tx.Exec(r.Context(), `
			INSERT INTO holding_snapshots (holding_id, portfolio_id, ticker, event, shares_delta, shares_total, price_at_event, value_before, value_after)
			VALUES ($1, $2, $3, 'create', $4, $5, $6, 0, $7)
		`, newHoldingID, pid, ticker, sharesVal, sharesVal, entryPrice, valAfter)
	} else {
		sess.AddFlash("error", "Database error")
		redirect303(w, r, dest)
		return
	}

	if err := tx.Commit(r.Context()); err != nil {
		sess.AddFlash("error", "Failed to save holding")
		redirect303(w, r, dest)
		return
	}

	s.Cache.InvalidateUserPortfolios(user.ID)
	s.Cache.Delete(fmt.Sprintf("data:live_prices:%d:%d", user.ID, pid))
	sess.AddFlash("success", fmt.Sprintf("%s holding updated", ticker))
	redirect303(w, r, dest)
}

func (s *Server) EditHolding(w http.ResponseWriter, r *http.Request) {
	user, ok := s.requireUser(w, r)
	if !ok {
		return
	}
	hid, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		redirect303(w, r, "/dashboard")
		return
	}

	var pid int64
	var ticker string
	var shares float64
	var buyPrice *float64
	err = s.Pool.QueryRow(r.Context(), `
		SELECT h.portfolio_id, h.ticker, h.shares, h.buy_price
		FROM holdings h
		JOIN portfolios p ON h.portfolio_id = p.id
		WHERE h.id = $1 AND p.user_id = $2
	`, hid, user.ID).Scan(&pid, &ticker, &shares, &buyPrice)
	if err != nil {
		redirect303(w, r, "/dashboard")
		return
	}

	if r.Method == http.MethodPost {
		if !s.verifyCSRF(w, r) {
			return
		}
		sess := middleware.FromContext(r.Context())
		newShares, err := strconv.ParseFloat(strings.TrimSpace(r.FormValue("shares")), 64)
		if err != nil || newShares <= 0 || newShares > 10_000_000 {
			sess.AddFlash("error", "Invalid shares value")
			redirect303(w, r, fmt.Sprintf("/holding/%d/edit", hid))
			return
		}
		var newBuy *float64
		if bpStr := strings.TrimSpace(r.FormValue("buy_price")); bpStr != "" {
			bp, err := strconv.ParseFloat(bpStr, 64)
			if err != nil || bp <= 0 || bp > 10_000_000 {
				sess.AddFlash("error", "Invalid buy price")
				redirect303(w, r, fmt.Sprintf("/holding/%d/edit", hid))
				return
			}
			newBuy = &bp
		}

		_, _ = s.Pool.Exec(r.Context(), `UPDATE holdings SET shares = $1, buy_price = $2, updated_at = NOW() WHERE id = $3`, newShares, newBuy, hid)
		s.Cache.InvalidateUserPortfolios(user.ID)
		s.Cache.Delete(fmt.Sprintf("data:live_prices:%d:%d", user.ID, pid))
		sess.AddFlash("success", "Holding updated")
		redirect303(w, r, fmt.Sprintf("/portfolio/%d", pid))
		return
	}

	s.render(w, r, "portfolio.html", map[string]any{
		"User":        user,
		"EditHolding": HoldingView{ID: hid, PortfolioID: pid, Ticker: ticker, Shares: shares, BuyPrice: buyPrice},
	})
}

func (s *Server) DeleteHolding(w http.ResponseWriter, r *http.Request) {
	if !s.verifyCSRF(w, r) {
		return
	}
	user, ok := s.requireUser(w, r)
	if !ok {
		return
	}
	hid, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		redirect303(w, r, "/dashboard")
		return
	}

	var pid int64
	if err := s.Pool.QueryRow(r.Context(), `
		SELECT h.portfolio_id FROM holdings h
		JOIN portfolios p ON h.portfolio_id = p.id
		WHERE h.id = $1 AND p.user_id = $2
	`, hid, user.ID).Scan(&pid); err != nil {
		middleware.FromContext(r.Context()).AddFlash("error", "Holding not found")
		redirect303(w, r, "/dashboard")
		return
	}

	_, _ = s.Pool.Exec(r.Context(), `DELETE FROM holdings WHERE id = $1`, hid)
	s.Cache.InvalidateUserPortfolios(user.ID)
	s.Cache.Delete(fmt.Sprintf("data:live_prices:%d:%d", user.ID, pid))
	middleware.FromContext(r.Context()).AddFlash("success", "Holding removed")
	redirect303(w, r, fmt.Sprintf("/portfolio/%d", pid))
}
