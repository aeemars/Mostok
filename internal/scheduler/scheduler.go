// Package scheduler runs the daily weekday market-close AI analysis job in-process.
package scheduler

import (
	"context"
	"log/slog"
	"time"
)

// ShouldRunAt reports whether a weekday market-close job should fire at now.
func ShouldRunAt(now time.Time, hour, minute int) bool {
	wd := now.Weekday()
	if wd == time.Saturday || wd == time.Sunday {
		return false
	}
	return now.Hour() == hour && now.Minute() == minute
}

// Start launches a background goroutine that invokes job once per weekday at hour:minute until ctx is canceled.
func Start(ctx context.Context, hour, minute int, job func(context.Context) error) {
	slog.Info("scheduler started", "hour", hour, "minute", minute)
	go func() {
		ticker := time.NewTicker(30 * time.Second)
		defer ticker.Stop()

		var lastRunDay string
		for {
			select {
			case <-ctx.Done():
				slog.Info("scheduler stopped")
				return
			case now := <-ticker.C:
				dayKey := now.Format("2006-01-02")
				if dayKey == lastRunDay || !ShouldRunAt(now, hour, minute) {
					continue
				}
				lastRunDay = dayKey
				slog.Info("running scheduled AI analysis workflow")
				if err := job(ctx); err != nil {
					slog.Error("scheduled workflow failed", "err", err)
				}
			}
		}
	}()
}
