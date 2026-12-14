// Command server runs the Stock Sentinel Go HTTP application.
package main

import (
	"context"
	"errors"
	"io/fs"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/aeemars/stock-sentinel/internal/config"
	"github.com/aeemars/stock-sentinel/internal/db"
	"github.com/aeemars/stock-sentinel/internal/handlers"
	"github.com/aeemars/stock-sentinel/internal/market"
	"github.com/aeemars/stock-sentinel/internal/middleware"
	"github.com/aeemars/stock-sentinel/internal/scheduler"
	"github.com/aeemars/stock-sentinel/internal/views"
	"github.com/aeemars/stock-sentinel/internal/workflow"
	"github.com/aeemars/stock-sentinel/web"
)

func main() {
	net.DefaultResolver.PreferGo = false
	cfg := config.Load()

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	pool, err := db.InitDB(ctx, cfg.EffectiveDatabaseURL())
	if err != nil {
		slog.Error("failed to initialize database", "err", err)
		os.Exit(1)
	}
	defer pool.Close()

	scheduler.Start(ctx, cfg.MarketCloseHour, cfg.MarketCloseMinute, func(jobCtx context.Context) error {
		return workflow.RunRootWorkflow(jobCtx, pool, cfg, nil, nil)
	})

	renderer, err := views.NewRenderer()
	if err != nil {
		slog.Error("failed to load HTML templates", "err", err)
		os.Exit(1)
	}

	mkt := market.NewClient()
	srvHandlers := handlers.NewServer(cfg, pool, mkt, renderer)

	mux := http.NewServeMux()
	staticFS, _ := fs.Sub(web.Assets, "static")
	mux.Handle("GET /static/", http.StripPrefix("/static/", http.FileServer(http.FS(staticFS))))
	srvHandlers.RegisterRoutes(mux)
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"status":"ok"}`))
	})

	handler := middleware.SecurityHeaders(
		middleware.Performance(
			middleware.GZip(
				middleware.Session(cfg)(mux),
			),
		),
	)

	srv := &http.Server{
		Addr:              ":" + cfg.Port,
		Handler:           handler,
		ReadHeaderTimeout: 10 * time.Second,
	}

	go func() {
		slog.Info("Stock Sentinel listening", "port", cfg.Port)
		if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			slog.Error("server failed", "err", err)
			os.Exit(1)
		}
	}()

	<-ctx.Done()
	shutdownCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	_ = srv.Shutdown(shutdownCtx)
}
