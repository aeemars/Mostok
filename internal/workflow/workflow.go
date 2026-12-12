// Package workflow orchestrates automated AI portfolio analysis and alert persistence.
package workflow

import (
	"context"
	"fmt"
	"log/slog"
	"math"

	"github.com/aeemars/stock-sentinel/internal/ai"
	"github.com/aeemars/stock-sentinel/internal/config"
	"github.com/aeemars/stock-sentinel/internal/market"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// RunRootWorkflow fetches holdings (globally, per portfolio, or per user),
// evaluates them via AI/simulation, and persists alerts in PostgreSQL.
func RunRootWorkflow(ctx context.Context, pool *pgxpool.Pool, cfg *config.Config, portfolioID, userID *int64) error {
	var (
		rows pgx.Rows
		err  error
	)

	switch {
	case portfolioID != nil:
		rows, err = pool.Query(ctx, `
			SELECT portfolio_id, ticker, shares, buy_price, last_price, COALESCE(currency, 'USD')
			FROM holdings WHERE portfolio_id = $1
		`, *portfolioID)
	case userID != nil:
		rows, err = pool.Query(ctx, `
			SELECT h.portfolio_id, h.ticker, h.shares, h.buy_price, h.last_price, COALESCE(h.currency, 'USD')
			FROM holdings h
			JOIN portfolios p ON h.portfolio_id = p.id
			WHERE p.user_id = $1
		`, *userID)
	default:
		rows, err = pool.Query(ctx, `
			SELECT portfolio_id, ticker, shares, buy_price, last_price, COALESCE(currency, 'USD')
			FROM holdings
		`)
	}
	if err != nil {
		return err
	}
	defer rows.Close()

	var holdings []ai.HoldingInput
	for rows.Next() {
		var h ai.HoldingInput
		if err := rows.Scan(&h.PortfolioID, &h.Ticker, &h.Shares, &h.BuyPrice, &h.LastPrice, &h.Currency); err != nil {
			return err
		}
		if h.Currency == "" {
			h.Currency = market.GetTickerCurrency(h.Ticker)
		}
		if h.BuyPrice != nil && h.LastPrice != nil && *h.BuyPrice > 0 {
			pnl := math.Round((((*h.LastPrice - *h.BuyPrice) / *h.BuyPrice) * 100)*100) / 100
			h.PnLPct = &pnl
		}
		holdings = append(holdings, h)
	}
	if err := rows.Err(); err != nil {
		return err
	}

	if len(holdings) == 0 {
		slog.Info("no holdings found to analyze")
		return nil
	}

	analyses := ai.AnalyzeHoldings(ctx, cfg, holdings)
	byTicker := make(map[string]ai.AnalysisResult, len(analyses))
	for _, a := range analyses {
		byTicker[a.Ticker] = a
	}

	tx, err := pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback(ctx) }()

	for _, h := range holdings {
		a, ok := byTicker[h.Ticker]
		if !ok {
			a = ai.AnalysisResult{
				Ticker:    h.Ticker,
				Signal:    "NEUTRAL",
				RiskLevel: "MEDIUM",
				Summary:   fmt.Sprintf("No analysis generated for %s.", h.Ticker),
			}
		}
		msg := ai.FormatAnalysisAsAlert(h.Ticker, a)
		if _, err := tx.Exec(ctx, `INSERT INTO alerts (portfolio_id, message) VALUES ($1, $2)`, h.PortfolioID, msg); err != nil {
			return err
		}
	}

	return tx.Commit(ctx)
}
