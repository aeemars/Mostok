// Package market fetches and caches live stock and cryptocurrency prices from Yahoo Finance.
package market

import (
	"context"
	"encoding/json"
	"fmt"
	"math"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
)

const (
	DefaultCacheTTL    = 30 * time.Second
	NegativeCacheTTL   = 60 * time.Second
	yahooChartEndpoint = "https://query1.finance.yahoo.com/v8/finance/chart/%s?interval=1d&range=5d"
)

var knownCryptoBases = map[string]struct{}{
	"BTC": {}, "ETH": {}, "SOL": {}, "DOGE": {}, "XRP": {}, "ADA": {}, "AVAX": {}, "DOT": {}, "MATIC": {},
	"LINK": {}, "UNI": {}, "SHIB": {}, "LTC": {}, "BCH": {}, "ATOM": {}, "FIL": {}, "APT": {}, "ARB": {},
	"OP": {}, "NEAR": {}, "ALGO": {}, "AAVE": {}, "CRO": {}, "MANA": {}, "SAND": {}, "AXS": {}, "FTM": {},
	"HBAR": {}, "ICP": {}, "VET": {}, "EOS": {}, "XLM": {}, "TRX": {}, "BNB": {}, "PEPE": {}, "SUI": {},
}

// IsCryptoTicker reports whether ticker represents a cryptocurrency symbol.
func IsCryptoTicker(ticker string) bool {
	clean := strings.ToUpper(strings.TrimSpace(ticker))
	if clean == "" {
		return false
	}
	if idx := strings.LastIndex(clean, "-"); idx > 0 {
		base := clean[:idx]
		quote := clean[idx+1:]
		switch quote {
		case "USD", "EUR", "GBP", "USDT", "USDC", "BTC":
			return true
		}
		if _, ok := knownCryptoBases[base]; ok {
			return true
		}
	}
	_, ok := knownCryptoBases[clean]
	return ok
}

// NormalizeCryptoTicker appends -USD to bare crypto symbols (e.g. BTC -> BTC-USD).
func NormalizeCryptoTicker(ticker string) string {
	clean := strings.ToUpper(strings.TrimSpace(ticker))
	if clean == "" {
		return ""
	}
	if _, ok := knownCryptoBases[clean]; ok && !strings.Contains(clean, "-") {
		return clean + "-USD"
	}
	return clean
}

// GetAssetType returns "crypto" or "stock" for ticker.
func GetAssetType(ticker string) string {
	if IsCryptoTicker(ticker) {
		return "crypto"
	}
	return "stock"
}

// GetTickerCurrency returns the default currency ("USD").
func GetTickerCurrency(_ string) string {
	return "USD"
}

type priceEntry struct {
	price     float64
	updatedAt time.Time
}

// Client fetches and caches market prices from Yahoo Finance.
type Client struct {
	httpClient *http.Client
	baseURL    string

	mu            sync.Mutex
	priceCache    map[string]priceEntry
	negativeCache map[string]time.Time
}

// NewClient creates a Market client with a sensible HTTP timeout.
func NewClient() *Client {
	return &Client{
		httpClient:    &http.Client{Timeout: 8 * time.Second},
		baseURL:       yahooChartEndpoint,
		priceCache:    make(map[string]priceEntry),
		negativeCache: make(map[string]time.Time),
	}
}

// GetCachedPrice returns a cached price if within ttl.
func (c *Client) GetCachedPrice(ticker string, ttl time.Duration) (float64, bool) {
	if ttl <= 0 {
		ttl = DefaultCacheTTL
	}
	clean := strings.ToUpper(strings.TrimSpace(ticker))
	c.mu.Lock()
	defer c.mu.Unlock()

	if e, ok := c.priceCache[clean]; ok && time.Since(e.updatedAt) <= ttl {
		return e.price, true
	}
	return 0, false
}

// SetCachedPrice stores a rounded price in the in-memory cache.
func (c *Client) SetCachedPrice(ticker string, price float64) {
	clean := strings.ToUpper(strings.TrimSpace(ticker))
	c.mu.Lock()
	c.priceCache[clean] = priceEntry{
		price:     math.Round(price*10000) / 10000,
		updatedAt: time.Now(),
	}
	delete(c.negativeCache, clean)
	c.mu.Unlock()
}

type yahooChartResp struct {
	Chart struct {
		Result []struct {
			Meta struct {
				RegularMarketPrice float64 `json:"regularMarketPrice"`
			} `json:"meta"`
			Indicators struct {
				Quote []struct {
					Close []*float64 `json:"close"`
				} `json:"quote"`
			} `json:"indicators"`
		} `json:"result"`
	} `json:"chart"`
}

// FetchSingleTickerPrice retrieves the latest market price for a ticker.
func (c *Client) FetchSingleTickerPrice(ctx context.Context, ticker string, ttl time.Duration, force bool) (float64, bool) {
	clean := strings.ToUpper(strings.TrimSpace(ticker))
	if clean == "" {
		return 0, false
	}
	lookup := NormalizeCryptoTicker(clean)

	if !force {
		if p, ok := c.GetCachedPrice(clean, ttl); ok {
			return p, true
		}
		if p, ok := c.GetCachedPrice(lookup, ttl); ok {
			return p, true
		}

		c.mu.Lock()
		neg1, ok1 := c.negativeCache[lookup]
		neg2, ok2 := c.negativeCache[clean]
		now := time.Now()
		c.mu.Unlock()
		if (ok1 && now.Before(neg1)) || (ok2 && now.Before(neg2)) {
			return 0, false
		}
	}

	endpoint := fmt.Sprintf(c.baseURL, url.PathEscape(lookup))
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return 0, false
	}
	req.Header.Set("User-Agent", "StockSentinel-Go/1.0")

	resp, err := c.httpClient.Do(req)
	if err != nil || resp.StatusCode != http.StatusOK {
		if resp != nil {
			_ = resp.Body.Close()
		}
		c.markNegative(clean, lookup)
		return 0, false
	}
	defer resp.Body.Close()

	var payload yahooChartResp
	if err := json.NewDecoder(resp.Body).Decode(&payload); err != nil || len(payload.Chart.Result) == 0 {
		c.markNegative(clean, lookup)
		return 0, false
	}

	res := payload.Chart.Result[0]
	price := res.Meta.RegularMarketPrice
	if price <= 0 && len(res.Indicators.Quote) > 0 {
		closes := res.Indicators.Quote[0].Close
		for i := len(closes) - 1; i >= 0; i-- {
			if closes[i] != nil && *closes[i] > 0 {
				price = *closes[i]
				break
			}
		}
	}

	if price <= 0 {
		c.markNegative(clean, lookup)
		return 0, false
	}

	rounded := math.Round(price*10000) / 10000
	c.SetCachedPrice(clean, rounded)
	c.SetCachedPrice(lookup, rounded)
	return rounded, true
}

func (c *Client) markNegative(clean, lookup string) {
	exp := time.Now().Add(NegativeCacheTTL)
	c.mu.Lock()
	c.negativeCache[clean] = exp
	c.negativeCache[lookup] = exp
	c.mu.Unlock()
}

// FetchBatchPrices fetches prices concurrently for a slice of tickers.
func (c *Client) FetchBatchPrices(ctx context.Context, tickers []string, ttl time.Duration, force bool) map[string]float64 {
	out := make(map[string]float64, len(tickers))
	var mu sync.Mutex
	var wg sync.WaitGroup
	sem := make(chan struct{}, 8)

	seen := make(map[string]struct{}, len(tickers))
	for _, raw := range tickers {
		clean := strings.ToUpper(strings.TrimSpace(raw))
		if clean == "" {
			continue
		}
		if _, dup := seen[clean]; dup {
			continue
		}
		seen[clean] = struct{}{}

		wg.Add(1)
		go func(sym string) {
			defer wg.Done()
			sem <- struct{}{}
			defer func() { <-sem }()

			if price, ok := c.FetchSingleTickerPrice(ctx, sym, ttl, force); ok {
				mu.Lock()
				out[sym] = price
				mu.Unlock()
			}
		}(clean)
	}
	wg.Wait()
	return out
}

// SyncPortfolioPrices refreshes stale or forced prices for a portfolio and updates PostgreSQL.
func (c *Client) SyncPortfolioPrices(ctx context.Context, pool *pgxpool.Pool, portfolioID int64, maxAge time.Duration, force bool) error {
	rows, err := pool.Query(ctx, `
		SELECT id, ticker, last_price_updated_at
		FROM holdings
		WHERE portfolio_id = $1
	`, portfolioID)
	if err != nil {
		return err
	}
	defer rows.Close()

	type rowItem struct {
		id     int64
		ticker string
	}
	var toUpdate []rowItem
	var tickers []string
	now := time.Now()

	for rows.Next() {
		var id int64
		var ticker string
		var updatedAt *time.Time
		if err := rows.Scan(&id, &ticker, &updatedAt); err != nil {
			continue
		}
		if force || updatedAt == nil || now.Sub(*updatedAt) > maxAge {
			toUpdate = append(toUpdate, rowItem{id: id, ticker: ticker})
			tickers = append(tickers, ticker)
		}
	}
	if len(toUpdate) == 0 {
		return nil
	}

	prices := c.FetchBatchPrices(ctx, tickers, DefaultCacheTTL, force)
	for _, item := range toUpdate {
		if price, ok := prices[strings.ToUpper(strings.TrimSpace(item.ticker))]; ok {
			_, _ = pool.Exec(ctx, `
				UPDATE holdings
				SET last_price = $1, last_price_updated_at = NOW(), updated_at = NOW()
				WHERE id = $2
			`, price, item.id)
		}
	}
	return nil
}

// BackgroundSyncUserPrices refreshes stale prices across all portfolios owned by userID.
func (c *Client) BackgroundSyncUserPrices(ctx context.Context, pool *pgxpool.Pool, userID int64, maxAge time.Duration) {
	rows, err := pool.Query(ctx, `SELECT id FROM portfolios WHERE user_id = $1`, userID)
	if err != nil {
		return
	}
	var ids []int64
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err == nil {
			ids = append(ids, id)
		}
	}
	rows.Close()

	for _, pid := range ids {
		_ = c.SyncPortfolioPrices(ctx, pool, pid, maxAge, false)
	}
}
