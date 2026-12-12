// Package config loads application settings from environment variables and optional .env files.
package config

import (
	"bufio"
	"log/slog"
	"os"
	"strconv"
	"strings"
)

// Config holds runtime configuration for Stock Sentinel.
type Config struct {
	Port string

	DatabaseURL     string
	NeonDatabaseURL string

	SecretKey  string
	CronSecret string

	MarketCloseHour   int
	MarketCloseMinute int

	OpenRouterAPIKey  string
	OpenRouterModel   string
	OpenRouterBaseURL string

	Environment         string
	SessionCookieSecure *bool
	MaxLoginAttempts    int
	LoginLockoutSeconds int

	MemcachedServers string

	SMTPHost             string
	SMTPPort             int
	SMTPUser             string
	SMTPPassword         string
	SMTPUseTLS           bool
	DevNotificationEmail string
}

const defaultSecretKey = "dev-secret-key-change-in-production"

// Load reads configuration from .env (if present) and process environment variables.
func Load() *Config {
	loadDotEnv(".env")

	cfg := &Config{
		Port:                getEnv("PORT", "5000"),
		DatabaseURL:         os.Getenv("DATABASE_URL"),
		NeonDatabaseURL:     os.Getenv("NEON_DATABASE_URL"),
		SecretKey:           getEnv("SECRET_KEY", defaultSecretKey),
		CronSecret:          os.Getenv("CRON_SECRET"),
		MarketCloseHour:     getEnvInt("MARKET_CLOSE_HOUR", 16),
		MarketCloseMinute:   getEnvInt("MARKET_CLOSE_MINUTE", 30),
		OpenRouterAPIKey:    os.Getenv("OPENROUTER_API_KEY"),
		OpenRouterModel:     getEnv("OPENROUTER_MODEL", "meta-llama/llama-3.3-70b-instruct:free"),
		OpenRouterBaseURL:   getEnv("OPENROUTER_BASE_URL", "https://openrouter.ai/api/v1"),
		Environment:         os.Getenv("ENVIRONMENT"),
		SessionCookieSecure: getEnvOptBool("SESSION_COOKIE_SECURE"),
		MaxLoginAttempts:    getEnvInt("MAX_LOGIN_ATTEMPTS", 5),
		LoginLockoutSeconds: getEnvInt("LOGIN_LOCKOUT_SECONDS", 60),
		MemcachedServers:    os.Getenv("MEMCACHED_SERVERS"),
		SMTPHost:            getEnv("SMTP_HOST", "smtp.gmail.com"),
		SMTPPort:            getEnvInt("SMTP_PORT", 587),
		SMTPUser:            os.Getenv("SMTP_USER"),
		SMTPPassword:        os.Getenv("SMTP_PASSWORD"),
		SMTPUseTLS:          getEnvBool("SMTP_USE_TLS", true),
		DevNotificationEmail: os.Getenv("DEV_NOTIFICATION_EMAIL"),
	}

	if cfg.IsProduction() && cfg.SecretKey == defaultSecretKey {
		slog.Error("CRITICAL SECURITY CONFIGURATION: Production environment detected with default SECRET_KEY; set a unique, cryptographically secure SECRET_KEY")
	}

	return cfg
}

// EffectiveDatabaseURL returns NEON_DATABASE_URL, DATABASE_URL, or the local default.
func (c *Config) EffectiveDatabaseURL() string {
	if c.NeonDatabaseURL != "" {
		return c.NeonDatabaseURL
	}
	if c.DatabaseURL != "" {
		return c.DatabaseURL
	}
	return "postgresql://localhost/stocks"
}

// IsProduction reports whether the process is running in a production environment.
func (c *Config) IsProduction() bool {
	env := strings.ToLower(strings.TrimSpace(c.Environment))
	return env == "production" || env == "prod"
}

func getEnv(key, fallback string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return fallback
}

func getEnvInt(key string, fallback int) int {
	if v := os.Getenv(key); v != "" {
		if n, err := strconv.Atoi(v); err == nil {
			return n
		}
	}
	return fallback
}

func getEnvBool(key string, fallback bool) bool {
	if v := os.Getenv(key); v != "" {
		if b, err := strconv.ParseBool(v); err == nil {
			return b
		}
	}
	return fallback
}

func getEnvOptBool(key string) *bool {
	v := strings.TrimSpace(os.Getenv(key))
	if v == "" {
		return nil
	}
	b, err := strconv.ParseBool(v)
	if err != nil {
		return nil
	}
	return &b
}

func loadDotEnv(path string) {
	f, err := os.Open(path)
	if err != nil {
		return
	}
	defer f.Close()

	scanner := bufio.NewScanner(f)
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		k, v, ok := strings.Cut(line, "=")
		if !ok {
			continue
		}
		k = strings.TrimSpace(k)
		v = strings.Trim(strings.TrimSpace(v), `"'`)
		if k != "" && os.Getenv(k) == "" {
			_ = os.Setenv(k, v)
		}
	}
}
