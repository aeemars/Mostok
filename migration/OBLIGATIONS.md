# Stock-Sentinel → Go Migration: Phase 1 Obligations & Baseline Inventory

Generated from `https://github.com/aeemars/Stock-Sentinel.git`.

## 1. HTTP Routes (25 Handlers)

| Method | Path | Name | Auth | CSRF | Response | Notes |
| --- | --- | --- | --- | --- | --- | --- |
| `GET` | `/register` | `register` | Public | No | HTML | Registration page |
| `POST` | `/register` | `register_post` | Public | Yes | 303 Redirect | Creates user + bcrypt hash |
| `GET` | `/login` | `login` | Public | No | HTML | Sign-in page |
| `POST` | `/login` | `login_post` | Public | Yes | 303 Redirect | Rate-limited (`MAX_LOGIN_ATTEMPTS` / `LOGIN_LOCKOUT_SECONDS`) |
| `GET` | `/logout` | `logout` | Public | No | 303 Redirect | Clears session cookie |
| `GET` | `/` | `index` | Public | No | 303 Redirect | Redirects to `/dashboard` |
| `GET` | `/dashboard` | `dashboard` | Required | No | HTML | Portfolios list, stats, recent AI alerts |
| `POST` | `/portfolio/create` | `create_portfolio` | Required | Yes | 303 Redirect | Creates portfolio |
| `GET` | `/portfolio/{portfolio_id}` | `view_portfolio` | Required | No | HTML | Portfolio holdings & P&L |
| `POST` | `/portfolio/{portfolio_id}/delete` | `delete_portfolio` | Required | Yes | 303 Redirect | Deletes portfolio (cascade) |
| `GET` | `/portfolio/{portfolio_id}/edit` | `edit_portfolio` | Required | No | HTML | Edit portfolio form |
| `POST` | `/portfolio/{portfolio_id}/refresh-prices` | `refresh_prices` | Required | Yes | 303 Redirect | Forces Yahoo Finance refresh |
| `GET` | `/portfolio/{portfolio_id}/live-prices` | `get_portfolio_live_prices` | Required | No | JSON | Live prices & P&L payload |
| `POST` | `/portfolio/{portfolio_id}/analyze-ai` | `analyze_portfolio_ai` | Required | Yes | 303 Redirect | Runs AI analysis for portfolio |
| `POST` | `/portfolio/{portfolio_id}/holding/create` | `create_holding` | Required | Yes | 303 Redirect | Adds/averages holding + snapshot |
| `POST` | `/holding/{holding_id}/delete` | `delete_holding` | Required | Yes | 303 Redirect | Deletes holding + snapshot |
| `GET` | `/holding/{holding_id}/edit` | `edit_holding` | Required | No | HTML | Edit holding form |
| `GET` | `/alerts` | `alerts` | Required | No | HTML | Portfolio alerts feed |
| `POST` | `/alert/{alert_id}/dismiss` | `dismiss_alert` | Required | Yes | 303 Redirect | Marks alert read |
| `POST` | `/alerts/scan-ai` | `scan_alerts_ai` | Required | Yes | 303 Redirect | Runs AI scan across user's portfolios |
| `GET` | `/analytics` | `analytics` | Required | No | HTML | Portfolio stats, ticker distribution, 7-day alert history |
| `GET` | `/settings` | `settings` | Required | No | HTML | User/app settings |
| `GET` | `/support` | `support` | Required | No | HTML | Support contact page |
| `POST` | `/support/contact` | `support_contact` | Required | Yes | 303 / JSON | Sends support email via SMTP |
| `POST` | `/api/run-workflow` | `run_workflow_api` | Bearer `CRON_SECRET` | No | JSON | `503` if unset, `401` if invalid, `200 {"status":"success"}` |

## 2. PostgreSQL Schema (5 Tables)

- `users`: `id`, `username` (unique), `email` (unique), `password_hash`, `created_at`
- `portfolios`: `id`, `user_id` (FK -> `users.id` ON DELETE CASCADE), `name`, `description`, `created_at`, `updated_at`
- `holdings`: `id`, `portfolio_id` (FK -> `portfolios.id` ON DELETE CASCADE), `ticker`, `shares`, `buy_price`, `currency`, `last_price`, `last_price_updated_at`, `created_at`, `updated_at`
- `alerts`: `id`, `portfolio_id` (FK -> `portfolios.id` ON DELETE CASCADE), `message`, `is_read`, `created_at`, `updated_at`
- `holding_snapshots`: `id`, `holding_id` (FK -> `holdings.id` ON DELETE CASCADE), `portfolio_id` (FK -> `portfolios.id` ON DELETE CASCADE), `ticker`, `event`, `shares_delta`, `shares_total`, `price_at_event`, `value_before`, `value_after`, `created_at`
- Indexes: `idx_portfolios_user_id`, `idx_holdings_portfolio_id`, plus any additional indexes in `backend/db.py`.

## 3. Environment Variables

| Variable | Required | Default | Purpose |
| --- | --- | --- | --- |
| `NEON_DATABASE_URL` / `DATABASE_URL` | Yes | `postgresql://localhost/stocks` | PostgreSQL connection string |
| `SECRET_KEY` | Yes | `dev-secret-key-change-in-production` | Signed session cookie secret |
| `CRON_SECRET` | No | `""` | Bearer token for `POST /api/run-workflow` |
| `MARKET_CLOSE_HOUR` | No | `16` | Weekday cron hour |
| `MARKET_CLOSE_MINUTE` | No | `30` | Weekday cron minute |
| `OPENROUTER_API_KEY` | No | `""` | Enables OpenRouter LLM calls (falls back to rule-based simulation) |
| `OPENROUTER_MODEL` | No | `meta-llama/llama-3.3-70b-instruct:free` | OpenRouter model ID |
| `OPENROUTER_BASE_URL` | No | `https://openrouter.ai/api/v1` | OpenRouter API base URL |
| `SESSION_COOKIE_SECURE` | No | `false` | Secure flag on session cookie |
| `MAX_LOGIN_ATTEMPTS` | No | `5` | Login lockout threshold |
| `LOGIN_LOCKOUT_SECONDS` | No | `60` | Login lockout duration |
| `MEMCACHED_SERVERS` | No | `""` | Optional Memcached address (`127.0.0.1:11211`) |
| `SMTP_HOST` / `SMTP_PORT` / `SMTP_USER` / `SMTP_PASSWORD` / `SMTP_USE_TLS` / `DEV_NOTIFICATION_EMAIL` | No | `smtp.gmail.com:587` | Support contact emails |

## 4. Explicit Exclusions (Ignored in Migration)

- `frontend/worker.js` & `frontend/wrangler.toml` (Cloudflare Workers edge proxy & cron trigger)
- `ForwardedRequestMiddleware` in `backend/main.py` (`x-forwarded-host` / `x-forwarded-proto` rewriting for Cloudflare)
- `ENVIRONMENT` / `CLOUDFLARE` / `VERCEL` / `RENDER` serverless flags and `render.yaml`
- `yfinance` / `pandas` runtime dependencies (replaced by direct Yahoo Finance HTTP client in Go)
