package server

import (
	"io/fs"
	"log/slog"
	"net/http"

	"github.com/dakunevich/kugada/backend/internal/metrics"
)

// ReadinessFunc reports whether backend Informer caches are synced and ready.
type ReadinessFunc func() (ready bool, reason string)

// Middleware wraps an http.Handler (thin extension hook for Kugada Pro Auth/RBAC).
type Middleware func(http.Handler) http.Handler

// RouteRegistrar registers additional HTTP routes onto the core ServeMux
// (thin extension hook for Kugada Pro write/schema endpoints).
type RouteRegistrar func(mux *http.ServeMux)

// Option configures the Kugada HTTP server.
type Option func(*options)

type options struct {
	version        string
	basePath       string
	logger         *slog.Logger
	metrics        *metrics.Collector
	readinessCheck ReadinessFunc
	spaFS          fs.FS
	middlewares    []Middleware
	extraRoutes    []RouteRegistrar
}

// WithVersion sets the version string reported by /api/v1/healthz.
func WithVersion(v string) Option {
	return func(o *options) {
		if v != "" {
			o.version = v
		}
	}
}

// WithBasePath sets the normalized subpath prefix (e.g. "/kugada").
func WithBasePath(basePath string) Option {
	return func(o *options) {
		o.basePath = basePath
	}
}

// WithLogger configures the structured logger.
func WithLogger(logger *slog.Logger) Option {
	return func(o *options) {
		if logger != nil {
			o.logger = logger
		}
	}
}

// WithMetrics attaches the Prometheus collector for HTTP telemetry.
func WithMetrics(c *metrics.Collector) Option {
	return func(o *options) {
		o.metrics = c
	}
}

// WithReadinessCheck supplies the cache-sync readiness probe callback.
func WithReadinessCheck(fn ReadinessFunc) Option {
	return func(o *options) {
		if fn != nil {
			o.readinessCheck = fn
		}
	}
}

// WithSPAFS sets the embedded or local filesystem containing built frontend dist assets.
func WithSPAFS(f fs.FS) Option {
	return func(o *options) {
		o.spaFS = f
	}
}

// WithAuthMiddleware appends a middleware (e.g. OIDC/Token auth in Kugada Pro) to the API chain.
func WithAuthMiddleware(mw Middleware) Option {
	return func(o *options) {
		if mw != nil {
			o.middlewares = append(o.middlewares, mw)
		}
	}
}

// WithExtraRoutes registers additional endpoints onto the core mux (e.g. Kugada Pro modules).
func WithExtraRoutes(fn RouteRegistrar) Option {
	return func(o *options) {
		if fn != nil {
			o.extraRoutes = append(o.extraRoutes, fn)
		}
	}
}
