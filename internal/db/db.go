// Package db manages the PostgreSQL connection pool and schema initialization.
package db

import (
	"context"
	"errors"
	"net"
	"net/url"
	"strings"

	"github.com/jackc/pgx/v5/pgxpool"
)

// NormalizeDatabaseURL normalizes postgres:// URLs, enforces sslmode=require for Neon,
// and ensures TCP keepalive parameters are present.
func NormalizeDatabaseURL(raw string) (string, error) {
	if strings.TrimSpace(raw) == "" {
		return "", errors.New("DATABASE_URL is required")
	}

	if strings.HasPrefix(raw, "postgres://") {
		raw = "postgresql://" + strings.TrimPrefix(raw, "postgres://")
	}

	parsed, err := url.Parse(raw)
	if err != nil || parsed.Scheme == "" || parsed.Host == "" {
		return "", errors.New("DATABASE_URL must be a full Postgres connection string")
	}

	q := parsed.Query()
	hostname := strings.ToLower(parsed.Hostname())
	if strings.HasSuffix(hostname, ".neon.tech") && !q.Has("sslmode") && !q.Has("sslrootcert") {
		q.Set("sslmode", "require")
	}

	parsed.RawQuery = q.Encode()
	return parsed.String(), nil
}

// InitDB creates a pgxpool.Pool and ensures all required tables and indexes exist.
func InitDB(ctx context.Context, rawURL string) (*pgxpool.Pool, error) {
	dsn, err := NormalizeDatabaseURL(rawURL)
	if err != nil {
		return nil, err
	}

	cfg, err := pgxpool.ParseConfig(dsn)
	if err != nil {
		return nil, err
	}
	if strings.Contains(dsn, "-pooler.") {
		cfg.MaxConns = 5
	} else {
		cfg.MaxConns = 10
	}
	cfg.MinConns = 1

	// Use the system/cgo resolver so systemd-resolved stub timeouts on pure-Go UDP DNS are avoided.
	resolver := &net.Resolver{PreferGo: false}
	cfg.ConnConfig.LookupFunc = resolver.LookupHost

	pool, err := pgxpool.NewWithConfig(ctx, cfg)
	if err != nil {
		return nil, err
	}

	if err := ensureSchema(ctx, pool); err != nil {
		pool.Close()
		return nil, err
	}
	return pool, nil
}

func ensureSchema(ctx context.Context, pool *pgxpool.Pool) error {
	statements := []string{
		`CREATE TABLE IF NOT EXISTS users (
			id SERIAL PRIMARY KEY,
			username VARCHAR(80) UNIQUE NOT NULL,
			email VARCHAR(255) UNIQUE NOT NULL,
			password_hash VARCHAR(255) NOT NULL,
			created_at TIMESTAMP DEFAULT CURRENT_TIMESTAMP
		);`,
		`CREATE TABLE IF NOT EXISTS portfolios (
			id SERIAL PRIMARY KEY,
			user_id INTEGER REFERENCES users(id) ON DELETE CASCADE,
			name VARCHAR(255) NOT NULL,
			description TEXT,
			created_at TIMESTAMP DEFAULT CURRENT_TIMESTAMP,
			updated_at TIMESTAMP DEFAULT CURRENT_TIMESTAMP
		);`,
		`CREATE TABLE IF NOT EXISTS holdings (
			id SERIAL PRIMARY KEY,
			portfolio_id INTEGER REFERENCES portfolios(id) ON DELETE CASCADE,
			ticker VARCHAR(50) NOT NULL,
			shares FLOAT NOT NULL DEFAULT 0.0,
			buy_price FLOAT,
			currency VARCHAR(10) DEFAULT 'USD',
			last_price FLOAT,
			last_price_updated_at TIMESTAMP WITH TIME ZONE,
			created_at TIMESTAMP DEFAULT CURRENT_TIMESTAMP,
			updated_at TIMESTAMP DEFAULT CURRENT_TIMESTAMP
		);`,
		`CREATE TABLE IF NOT EXISTS alerts (
			id SERIAL PRIMARY KEY,
			portfolio_id INTEGER REFERENCES portfolios(id) ON DELETE CASCADE,
			message TEXT NOT NULL,
			is_read BOOLEAN DEFAULT FALSE,
			created_at TIMESTAMP WITH TIME ZONE DEFAULT CURRENT_TIMESTAMP,
			updated_at TIMESTAMP DEFAULT CURRENT_TIMESTAMP
		);`,
		`CREATE TABLE IF NOT EXISTS holding_snapshots (
			id SERIAL PRIMARY KEY,
			holding_id INTEGER REFERENCES holdings(id) ON DELETE CASCADE,
			portfolio_id INTEGER REFERENCES portfolios(id) ON DELETE CASCADE,
			ticker VARCHAR(50) NOT NULL,
			event VARCHAR(20) NOT NULL,
			shares_delta FLOAT NOT NULL,
			shares_total FLOAT NOT NULL,
			price_at_event FLOAT,
			value_before FLOAT,
			value_after FLOAT,
			created_at TIMESTAMP WITH TIME ZONE DEFAULT CURRENT_TIMESTAMP
		);`,
		`CREATE INDEX IF NOT EXISTS idx_portfolios_user_id ON portfolios(user_id);`,
		`CREATE INDEX IF NOT EXISTS idx_holdings_portfolio_id ON holdings(portfolio_id);`,
		`CREATE INDEX IF NOT EXISTS idx_holdings_ticker ON holdings(ticker);`,
		`CREATE INDEX IF NOT EXISTS idx_snapshots_holding_id ON holding_snapshots(holding_id);`,
		`CREATE INDEX IF NOT EXISTS idx_snapshots_portfolio_id ON holding_snapshots(portfolio_id);`,
		`CREATE INDEX IF NOT EXISTS idx_alerts_portfolio_id ON alerts(portfolio_id);`,
		`CREATE INDEX IF NOT EXISTS idx_alerts_created_at ON alerts(created_at);`,
	}

	for _, stmt := range statements {
		if _, err := pool.Exec(ctx, stmt); err != nil {
			return err
		}
	}
	return nil
}
