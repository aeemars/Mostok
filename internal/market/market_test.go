package market

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

func TestCryptoHelpers(t *testing.T) {
	if !IsCryptoTicker("BTC") || !IsCryptoTicker("ETH-USD") {
		t.Fatal("expected crypto tickers to be detected")
	}
	if IsCryptoTicker("AAPL") {
		t.Fatal("expected AAPL not to be crypto")
	}
	if got := NormalizeCryptoTicker("btc"); got != "BTC-USD" {
		t.Fatalf("got %q, want BTC-USD", got)
	}
	if got := GetAssetType("SOL"); got != "crypto" {
		t.Fatalf("got %q, want crypto", got)
	}
}

func TestFetchSingleTickerPrice(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"chart":{"result":[{"meta":{"regularMarketPrice":187.42}}]}}`))
	}))
	defer srv.Close()

	c := NewClient()
	c.baseURL = srv.URL + "/%s"

	price, ok := c.FetchSingleTickerPrice(context.Background(), "AAPL", time.Minute, false)
	if !ok || price != 187.42 {
		t.Fatalf("got (%v, %v), want (187.42, true)", price, ok)
	}
}
