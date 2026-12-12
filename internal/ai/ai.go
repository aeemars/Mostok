// Package ai provides OpenRouter LLM portfolio analysis with a deterministic rule-based fallback.
package ai

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"net/http"
	"regexp"
	"strings"
	"time"

	"github.com/aeemars/stock-sentinel/internal/config"
)

// HoldingInput is the normalized holding payload passed to AI analysis.
type HoldingInput struct {
	Ticker      string
	Shares      float64
	BuyPrice    *float64
	LastPrice   *float64
	PnLPct      *float64
	Currency    string
	PortfolioID int64
}

// AnalysisResult is the structured verdict returned per holding.
type AnalysisResult struct {
	Ticker    string `json:"ticker"`
	Signal    string `json:"signal"`
	RiskLevel string `json:"risk_level"`
	Summary   string `json:"summary"`
	Reasoning string `json:"reasoning"`
}

var tickerSanitizer = regexp.MustCompile(`[^A-Z0-9.\-]`)

// BuildAnalysisPrompt constructs the OpenRouter prompt from holdings data.
func BuildAnalysisPrompt(holdings []HoldingInput) string {
	var sb strings.Builder
	for _, h := range holdings {
		clean := tickerSanitizer.ReplaceAllString(strings.ToUpper(h.Ticker), "")
		if len(clean) > 10 {
			clean = clean[:10]
		}
		curr := h.Currency
		if curr == "" {
			curr = "USD"
		}
		sym := "$"
		if curr == "NGN" {
			sym = "₦"
		}

		pnlStr := "0.0% (at entry)"
		if h.PnLPct != nil {
			pnlStr = fmt.Sprintf("%+.1f%%", *h.PnLPct)
		}

		buyVal := "N/A"
		if h.BuyPrice != nil {
			buyVal = fmt.Sprintf("%s%.2f", sym, *h.BuyPrice)
		}

		currVal := fmt.Sprintf("Tracking near entry (%s)", buyVal)
		if h.LastPrice != nil {
			currVal = fmt.Sprintf("%s%.2f", sym, *h.LastPrice)
		}

		fmt.Fprintf(&sb, "- %s (%s): %g shares, Buy %s, Current %s, P&L %s\n",
			clean, curr, h.Shares, buyVal, currVal, pnlStr)
	}

	return fmt.Sprintf(`You are a concise financial analyst AI for the Stock Sentinel portfolio tracker.

Analyze the following portfolio holdings and produce a JSON array with one object per holding.

Holdings:
%s
For EACH holding, return a JSON object with these exact keys:
- "ticker": string (the ticker symbol)
- "signal": one of "BULLISH", "NEUTRAL", "BEARISH", "TAKE_PROFIT", "ACCUMULATE", "RISK_ALERT"
- "risk_level": one of "LOW", "MEDIUM", "HIGH", "VOLATILE"
- "summary": string (1-2 sentence executive assessment based on the price action relative to the buy price. Always provide a constructive assessment based on entry valuation and sector fundamentals)
- "reasoning": string (2-3 bullet points as a single string, each starting with •)

Guidelines:
- All holdings are denominated in USD ($).
- For cryptocurrency assets (e.g. BTC-USD, ETH-USD, SOL-USD), account for 24/7 trading cycles, higher historical volatility, and standard crypto market risk dynamics.
- If current quote is syncing or tracking near entry, evaluate constructively based on the recorded entry price and business/protocol fundamentals rather than declining to assess.

Respond ONLY with a valid JSON array. No markdown, no explanation outside the JSON.`, sb.String())
}

// SimulateAnalysis produces rule-based evaluations when OPENROUTER_API_KEY is unset or unavailable.
func SimulateAnalysis(holdings []HoldingInput) []AnalysisResult {
	results := make([]AnalysisResult, 0, len(holdings))
	for _, h := range holdings {
		ticker := h.Ticker
		if ticker == "" {
			ticker = "???"
		}

		var signal, risk, summary, reasoning string
		switch {
		case h.BuyPrice == nil && h.LastPrice == nil:
			signal = "NEUTRAL"
			risk = "MEDIUM"
			summary = fmt.Sprintf("%s: Insufficient data to evaluate performance. Set a buy price to enable P&L tracking.", ticker)
			reasoning = "• No buy price or market price available\n• Unable to compute profit/loss metrics\n• Consider updating holding details"
		case h.BuyPrice == nil:
			signal = "NEUTRAL"
			risk = "LOW"
			summary = fmt.Sprintf("%s is tracked at market price. Set a buy price to enable P&L tracking.", ticker)
			reasoning = "• Market price active\n• No entry price recorded\n• Reassess once cost basis is set"
		default:
			buy := *h.BuyPrice
			effCurr := buy
			if h.LastPrice != nil {
				effCurr = *h.LastPrice
			}
			effPnL := 0.0
			if h.PnLPct != nil {
				effPnL = *h.PnLPct
			}

			switch {
			case h.PnLPct == nil && h.LastPrice == nil:
				signal = "NEUTRAL"
				risk = "LOW"
				summary = fmt.Sprintf("%s is tracked at entry price of $%.2f. Position monitored for directional trends.", ticker, buy)
				reasoning = fmt.Sprintf("• Position recorded at entry $%.2f\n• Exchange feed syncing; holding is active\n• Reassess on next market update", buy)
			case effPnL > 20:
				signal = "TAKE_PROFIT"
				risk = "MEDIUM"
				summary = fmt.Sprintf("%s is up %+.1f%% from your entry at $%.2f. Consider securing partial gains.", ticker, effPnL, buy)
				reasoning = fmt.Sprintf("• Strong gain of %+.1f%% above entry price\n• Current price $%.2f vs buy $%.2f\n• Locking in profits reduces downside exposure", effPnL, effCurr, buy)
			case effPnL > 5:
				signal = "BULLISH"
				risk = "LOW"
				summary = fmt.Sprintf("%s is performing well at %+.1f%% above your entry. Trend remains constructive.", ticker, effPnL)
				reasoning = fmt.Sprintf("• Positive return of %+.1f%% from entry\n• Current price $%.2f holding above buy $%.2f\n• Momentum supports continued holding", effPnL, effCurr, buy)
			case effPnL > -5:
				signal = "NEUTRAL"
				risk = "LOW"
				summary = fmt.Sprintf("%s is trading near your entry at %+.1f%%. Position remains stable.", ticker, effPnL)
				reasoning = fmt.Sprintf("• Trading close to entry price (%+.1f%%)\n• Current $%.2f vs buy $%.2f\n• Hold and monitor for directional break", effPnL, effCurr, buy)
			case effPnL > -15:
				signal = "BEARISH"
				risk = "MEDIUM"
				summary = fmt.Sprintf("%s is down %+.1f%% from entry. Monitor closely for further deterioration.", ticker, effPnL)
				reasoning = fmt.Sprintf("• Moderate loss of %+.1f%% from entry\n• Current $%.2f below buy $%.2f\n• Watch for support levels or catalysts", effPnL, effCurr, buy)
			default:
				signal = "RISK_ALERT"
				risk = "HIGH"
				summary = fmt.Sprintf("%s has declined %+.1f%% from entry. Review thesis and consider risk management.", ticker, effPnL)
				reasoning = fmt.Sprintf("• Significant drawdown of %+.1f%%\n• Current $%.2f well below entry $%.2f\n• Reassess position size and stop-loss levels", effPnL, effCurr, buy)
			}
		}

		results = append(results, AnalysisResult{
			Ticker:    ticker,
			Signal:    signal,
			RiskLevel: risk,
			Summary:   summary,
			Reasoning: reasoning,
		})
	}
	return results
}

// AnalyzeHoldings calls OpenRouter if configured, falling back to SimulateAnalysis on missing key or error.
func AnalyzeHoldings(ctx context.Context, cfg *config.Config, holdings []HoldingInput) []AnalysisResult {
	if len(holdings) == 0 {
		return nil
	}
	if cfg == nil || strings.TrimSpace(cfg.OpenRouterAPIKey) == "" {
		slog.Info("no OPENROUTER_API_KEY configured; using rule-based simulation")
		return SimulateAnalysis(holdings)
	}

	prompt := BuildAnalysisPrompt(holdings)
	bodyBytes, err := json.Marshal(map[string]any{
		"model": cfg.OpenRouterModel,
		"messages": []map[string]string{
			{"role": "user", "content": prompt},
		},
		"temperature": 0.3,
		"max_tokens":  2048,
	})
	if err != nil {
		return SimulateAnalysis(holdings)
	}

	endpoint := strings.TrimRight(cfg.OpenRouterBaseURL, "/") + "/chat/completions"
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(bodyBytes))
	if err != nil {
		return SimulateAnalysis(holdings)
	}
	req.Header.Set("Authorization", "Bearer "+cfg.OpenRouterAPIKey)
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("HTTP-Referer", "https://github.com/aeemars/Stock-Sentinel")
	req.Header.Set("X-Title", "Stock Sentinel")

	client := &http.Client{Timeout: 30 * time.Second}
	resp, err := client.Do(req)
	if err != nil {
		slog.Error("openrouter request failed; falling back to simulation", "err", err)
		return SimulateAnalysis(holdings)
	}
	defer resp.Body.Close()

	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		slog.Error("openrouter non-2xx status; falling back to simulation", "status", resp.StatusCode)
		return SimulateAnalysis(holdings)
	}

	var parsed struct {
		Choices []struct {
			Message struct {
				Content string `json:"content"`
			} `json:"message"`
		} `json:"choices"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&parsed); err != nil || len(parsed.Choices) == 0 {
		return SimulateAnalysis(holdings)
	}

	content := stripMarkdownFences(parsed.Choices[0].Message.Content)
	var results []AnalysisResult
	if err := json.Unmarshal([]byte(content), &results); err != nil {
		slog.Warn("openrouter response was not a valid JSON array; falling back", "err", err)
		return SimulateAnalysis(holdings)
	}
	return results
}

func stripMarkdownFences(s string) string {
	s = strings.TrimSpace(s)
	if !strings.HasPrefix(s, "```") {
		return s
	}
	lines := strings.Split(s, "\n")
	var kept []string
	for _, line := range lines {
		if !strings.HasPrefix(strings.TrimSpace(line), "```") {
			kept = append(kept, line)
		}
	}
	return strings.TrimSpace(strings.Join(kept, "\n"))
}

// FormatAnalysisAsAlert formats a single AnalysisResult into an alert message string.
func FormatAnalysisAsAlert(ticker string, a AnalysisResult) string {
	signal := a.Signal
	if signal == "" {
		signal = "NEUTRAL"
	}
	risk := a.RiskLevel
	if risk == "" {
		risk = "MEDIUM"
	}
	summary := a.Summary
	if summary == "" {
		summary = "No analysis available."
	}
	return fmt.Sprintf("📊 %s — %s (Risk: %s)\n\n%s\n\n%s", ticker, signal, risk, summary, a.Reasoning)
}
