package ai

import "testing"

func ptr(v float64) *float64 { return &v }

func TestSimulateAnalysisThresholds(t *testing.T) {
	cases := []struct {
		pnl        float64
		wantSignal string
		wantRisk   string
	}{
		{25.0, "TAKE_PROFIT", "MEDIUM"},
		{10.0, "BULLISH", "LOW"},
		{0.0, "NEUTRAL", "LOW"},
		{-10.0, "BEARISH", "MEDIUM"},
		{-20.0, "RISK_ALERT", "HIGH"},
	}

	for _, tc := range cases {
		res := SimulateAnalysis([]HoldingInput{{
			Ticker:    "AAPL",
			Shares:    10,
			BuyPrice:  ptr(100),
			LastPrice: ptr(100 + tc.pnl),
			PnLPct:    ptr(tc.pnl),
		}})
		if len(res) != 1 {
			t.Fatalf("expected 1 result, got %d", len(res))
		}
		if res[0].Signal != tc.wantSignal || res[0].RiskLevel != tc.wantRisk {
			t.Fatalf("pnl %.1f: got (%s, %s), want (%s, %s)",
				tc.pnl, res[0].Signal, res[0].RiskLevel, tc.wantSignal, tc.wantRisk)
		}
	}
}
