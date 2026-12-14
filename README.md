# Stock Sentinel

Stock monitoring and portfolio intelligence web application built in Go. Track portfolios and holdings with live Yahoo Finance prices, run OpenRouter AI evaluations (with a built-in rule-based fallback), and receive automated market-close alerts.

## Features

- **Portfolio & Holdings Tracking**: Create portfolios, manage stock and crypto positions with weighted-average cost basis, and view live P&L metrics.
- **Live Market Data**: Concurrent Yahoo Finance price fetching with short-term in-memory TTL and negative caching.
- **AI Intelligence & Alerts**: Structured holding evaluations (`BULLISH`, `NEUTRAL`, `BEARISH`, `TAKE_PROFIT`, `RISK_ALERT`) via OpenRouter, falling back to deterministic rule-based analysis when `OPENROUTER_API_KEY` is unset.
- **Automated Daily Scans**: In-process weekday market-close scheduler (`MARKET_CLOSE_HOUR:MARKET_CLOSE_MINUTE`) plus an authenticated `POST /api/run-workflow` endpoint.
- **Analytics & Support**: Portfolio allocation breakdown, filterable alert feed, and SMTP support contact delivery.

## Tech Stack

- **Backend**: Go (`net/http`), PostgreSQL (`pgx/v5`), `bcrypt`, HMAC-SHA256 signed cookies & CSRF protection
- **Frontend**: Embedded Go `html/template`, Tailwind CSS, and lightweight GPU-composited CSS transitions

## Quick Start

```sh
cp .env.example .env
# Edit .env with your PostgreSQL connection string and SECRET_KEY
make tidy
make run
```

Open `http://localhost:5000/register` to create an account.

### Build & Test

```sh
make vet
make test
make build
./bin/stock-sentinel
```

## Environment Variables

| Variable | Required | Default | Description |
| --- | --- | --- | --- |
| `NEON_DATABASE_URL` / `DATABASE_URL` | Yes | `postgresql://localhost/stocks` | PostgreSQL connection string |
| `SECRET_KEY` | Yes | — | Secret for signing session cookies |
| `PORT` | No | `5000` | HTTP server port |
| `OPENROUTER_API_KEY` | No | — | OpenRouter API key (uses built-in simulation if unset) |
| `OPENROUTER_MODEL` | No | `meta-llama/llama-3.3-70b-instruct:free` | OpenRouter model identifier |
| `CRON_SECRET` | No | — | Bearer token for `POST /api/run-workflow` |
| `MARKET_CLOSE_HOUR` | No | `16` | Weekday scheduler hour |
| `MARKET_CLOSE_MINUTE` | No | `30` | Weekday scheduler minute |
| `SMTP_HOST` / `SMTP_PORT` / `SMTP_USER` / `SMTP_PASSWORD` | No | `smtp.gmail.com:587` | SMTP credentials for support emails |
