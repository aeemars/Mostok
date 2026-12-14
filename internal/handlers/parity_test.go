package handlers

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/aeemars/stock-sentinel/internal/ai"
	"github.com/aeemars/stock-sentinel/internal/config"
)

func TestObligationsRoutesRegistered(t *testing.T) {
	raw, err := os.ReadFile(filepath.Join("..", "..", "migration", "obligations.json"))
	if err != nil {
		t.Fatalf("read obligations.json: %v", err)
	}
	var obl struct {
		Routes []struct {
			Method string `json:"method"`
			Path   string `json:"path"`
		} `json:"routes"`
	}
	if err := json.Unmarshal(raw, &obl); err != nil {
		t.Fatalf("parse obligations.json: %v", err)
	}

	h := newTestHandler(&config.Config{SecretKey: "test-secret", MaxLoginAttempts: 5, LoginLockoutSeconds: 60})
	for _, rt := range obl.Routes {
		path := strings.NewReplacer("{portfolio_id}", "1", "{holding_id}", "1", "{alert_id}", "1").Replace(rt.Path)
		req := httptest.NewRequest(rt.Method, path, nil)
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		if rec.Code == http.StatusNotFound || rec.Code == http.StatusMethodNotAllowed {
			t.Fatalf("route %s %s not registered (got %d)", rt.Method, rt.Path, rec.Code)
		}
	}
}

func TestBaselineCasesParity(t *testing.T) {
	raw, err := os.ReadFile(filepath.Join("..", "..", "migration", "cases", "api_baseline.json"))
	if err != nil {
		t.Fatalf("read api_baseline.json: %v", err)
	}
	var cases struct {
		MathCases []struct {
			Name               string  `json:"name"`
			Shares1            float64 `json:"shares_1"`
			Price1             float64 `json:"price_1"`
			Shares2            float64 `json:"shares_2"`
			Price2             float64 `json:"price_2"`
			ExpectedAvgPrice   float64 `json:"expected_avg_price"`
			Shares             float64 `json:"shares"`
			BuyPrice           float64 `json:"buy_price"`
			CurrentPrice       float64 `json:"current_price"`
			ExpectedCostBasis  float64 `json:"expected_cost_basis"`
			ExpectedMarketVal  float64 `json:"expected_market_value"`
			ExpectedPnL        float64 `json:"expected_pnl"`
			ExpectedPnLPct     float64 `json:"expected_pnl_pct"`
		} `json:"math_cases"`
		AISimulationCases []struct {
			PnLPct         float64 `json:"pnl_pct"`
			ExpectedSignal string  `json:"expected_signal"`
			ExpectedRisk   string  `json:"expected_risk"`
		} `json:"ai_simulation_cases"`
	}
	if err := json.Unmarshal(raw, &cases); err != nil {
		t.Fatalf("parse api_baseline.json: %v", err)
	}

	for _, mc := range cases.MathCases {
		if mc.ExpectedAvgPrice > 0 {
			got := WeightedAvgBuyPrice(mc.Shares1, mc.Price1, mc.Shares2, mc.Price2)
			if got != mc.ExpectedAvgPrice {
				t.Fatalf("%s: got %v, want %v", mc.Name, got, mc.ExpectedAvgPrice)
			}
		} else {
			cb, mv, pnl, pct := CalculateHoldingMetrics(mc.Shares, &mc.BuyPrice, &mc.CurrentPrice)
			if cb != mc.ExpectedCostBasis || mv != mc.ExpectedMarketVal || pnl != mc.ExpectedPnL || pct != mc.ExpectedPnLPct {
				t.Fatalf("%s: got (%v,%v,%v,%v), want (%v,%v,%v,%v)",
					mc.Name, cb, mv, pnl, pct, mc.ExpectedCostBasis, mc.ExpectedMarketVal, mc.ExpectedPnL, mc.ExpectedPnLPct)
			}
		}
	}

	for _, ac := range cases.AISimulationCases {
		bp, lp, pnl := 100.0, 100.0+ac.PnLPct, ac.PnLPct
		res := ai.SimulateAnalysis([]ai.HoldingInput{{
			Ticker:    "AAPL",
			Shares:    1,
			BuyPrice:  &bp,
			LastPrice: &lp,
			PnLPct:    &pnl,
		}})
		if len(res) != 1 || res[0].Signal != ac.ExpectedSignal {
			t.Fatalf("ai_simulation pnl=%.1f: got %+v, want signal %s", ac.PnLPct, res, ac.ExpectedSignal)
		}
	}
}
