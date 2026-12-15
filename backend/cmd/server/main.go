package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/dakunevich/kugada/backend/internal/config"
	"github.com/dakunevich/kugada/backend/internal/metrics"
	"github.com/dakunevich/kugada/backend/internal/server"
	"github.com/dakunevich/kugada/backend/web"
)

var version = "0.1.0-dev"

func main() {
	cfg, err := config.Load()
	if err != nil {
		fmt.Fprintf(os.Stderr, "failed to load config: %v\n", err)
		os.Exit(1)
	}

	logger := slog.New(slog.NewJSONHandler(os.Stdout, &slog.HandlerOptions{
		Level: cfg.LogLevel,
	}))
	slog.SetDefault(logger)

	collector := metrics.New()
	// Iteration 0 stub: cache is marked synced immediately; Iteration 1 wires WaitForCacheSync().
	collector.SetCacheSynced(true)

	spaFS, err := web.DistFS()
	if err != nil {
		logger.Error("failed to initialize embedded SPA filesystem", "error", err)
		os.Exit(1)
	}

	handler := server.NewHandler(
		server.WithVersion(version),
		server.WithBasePath(cfg.BasePath),
		server.WithLogger(logger),
		server.WithMetrics(collector),
		server.WithSPAFS(spaFS),
		server.WithReadinessCheck(func() (bool, string) {
			return true, ""
		}),
	)

	mainSrv := &http.Server{
		Addr:              fmt.Sprintf(":%d", cfg.Port),
		Handler:           handler,
		ReadHeaderTimeout: 10 * time.Second,
	}

	var metricsSrv *http.Server
	if cfg.MetricsEnabled {
		metricsMux := http.NewServeMux()
		metricsMux.Handle("/metrics", collector.Handler())
		metricsSrv = &http.Server{
			Addr:              cfg.MetricsAddr,
			Handler:           metricsMux,
			ReadHeaderTimeout: 5 * time.Second,
		}
	}

	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	errCh := make(chan error, 2)
	go func() {
		logger.Info("starting Kugada HTTP server",
			"addr", mainSrv.Addr,
			"basePath", cfg.BasePath,
			"version", version,
		)
		if err := mainSrv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			errCh <- fmt.Errorf("main server: %w", err)
		}
	}()

	if metricsSrv != nil {
		go func() {
			logger.Info("starting Kugada Prometheus metrics server", "addr", metricsSrv.Addr)
			if err := metricsSrv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
				errCh <- fmt.Errorf("metrics server: %w", err)
			}
		}()
	}

	select {
	case <-ctx.Done():
		logger.Info("shutdown signal received, draining connections")
	case err := <-errCh:
		logger.Error("server exited with error", "error", err)
		stop()
	}

	shutdownCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	if err := mainSrv.Shutdown(shutdownCtx); err != nil {
		logger.Error("graceful shutdown of main server failed", "error", err)
	}
	if metricsSrv != nil {
		if err := metricsSrv.Shutdown(shutdownCtx); err != nil {
			logger.Error("graceful shutdown of metrics server failed", "error", err)
		}
	}
	logger.Info("Kugada stopped cleanly")
}
