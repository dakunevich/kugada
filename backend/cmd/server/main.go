// Command server starts the Kugada HTTP API, SSE stream, embedded SPA, and Prometheus metrics servers.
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
	"github.com/dakunevich/kugada/backend/internal/diagnostics"
	"github.com/dakunevich/kugada/backend/internal/k8s"
	"github.com/dakunevich/kugada/backend/internal/metrics"
	"github.com/dakunevich/kugada/backend/internal/server"
	"github.com/dakunevich/kugada/backend/internal/sse"
	"github.com/dakunevich/kugada/backend/internal/topology"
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

	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	collector := metrics.New()
	collector.SetCacheSynced(false)

	broker := sse.NewBroker(sse.BrokerOptions{
		DebounceWindow:    150 * time.Millisecond,
		HeartbeatInterval: 15 * time.Second,
		OnClientCount:     collector.SetSSEClients,
	})

	clients, err := k8s.NewClients(cfg.Kubeconfig, version)
	if err != nil {
		logger.Error("failed to initialize kubernetes client", "error", err)
		os.Exit(1)
	}

	discCtx, discCancel := context.WithTimeout(ctx, 15*time.Second)
	discoveryInfo := k8s.Discover(
		discCtx,
		clients.APIExtensions,
		clients.Discovery,
		clients.Typed,
		k8s.DiscoveryOptions{
			WatchNamespaces:      cfg.WatchNamespaces,
			EnableEndpointSlices: cfg.EnableEndpointSlices,
			Logger:               logger,
		},
	)
	discCancel()

	logger.Info("discovered kubernetes Gateway API capabilities",
		"gatewayApiInstalled", discoveryInfo.GatewayAPIInstalled,
		"bundleVersion", discoveryInfo.BundleVersion,
		"channel", discoveryInfo.Channel,
		"rbacScope", discoveryInfo.RBACScope,
		"usedAPIsFallback", discoveryInfo.UsedAPIsFallback,
		"endpointSlicesEnabled", discoveryInfo.EndpointSlicesEnabled,
	)

	var store *k8s.Store
	syncDiagnosticMetrics := func() {
		if store == nil || !store.Synced() {
			return
		}
		if snap, err := topology.SnapshotFromStore(store); err == nil {
			issues := diagnostics.Evaluate(snap)
			collector.ReplaceDiagnosticIssues(diagnostics.MetricCounts(issues))
		}
	}

	store = k8s.NewStore(clients.Dynamic, discoveryInfo, k8s.StoreOptions{
		Logger: logger,
		OnChange: func(ev k8s.ChangeEvent) {
			broker.Publish(ev.Resource, ev.Action)
			syncDiagnosticMetrics()
		},
		OnSync: func(synced bool) {
			collector.SetCacheSynced(synced)
			if synced {
				syncDiagnosticMetrics()
			}
		},
	})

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
		server.WithStore(store),
		server.WithEventReader(k8s.NewEventClient(clients.Typed)),
		server.WithSSEBroker(broker),
		server.WithSPAFS(spaFS),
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

	errCh := make(chan error, 3)

	// Start Informer cache sync asynchronously so /api/v1/healthz is 200 immediately
	// while /api/v1/readyz stays 503 until WaitForCacheSync() finishes.
	go func() {
		if err := store.Start(ctx); err != nil && !errors.Is(ctx.Err(), context.Canceled) {
			errCh <- fmt.Errorf("informer store: %w", err)
		}
	}()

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
		logger.Info("shutdown signal received, closing SSE streams and draining connections")
	case err := <-errCh:
		logger.Error("fatal runtime error", "error", err)
		stop()
	}

	// Close SSE streams first so clients reconnect to another HA replica immediately
	// and mainSrv.Shutdown does not wait for long-lived EventSource connections.
	broker.Close()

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
