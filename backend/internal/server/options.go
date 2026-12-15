package server

import (
	"context"
	"io/fs"
	"log/slog"
	"net/http"

	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"

	"github.com/dakunevich/kugada/backend/internal/k8s"
	"github.com/dakunevich/kugada/backend/internal/metrics"
	"github.com/dakunevich/kugada/backend/internal/sse"
)

// EventReader fetches Kubernetes Events for an object UID (degrading cleanly on 403).
type EventReader interface {
	ListForUID(ctx context.Context, namespace, uid string) (k8s.EventsResult, error)
}

// ResourceStore is the read-only interface consumed by HTTP handlers.
type ResourceStore interface {
	Synced() bool
	Discovery() k8s.DiscoveryInfo
	List(plural, namespace string) ([]*unstructured.Unstructured, error)
	Get(plural, namespace, name string) (*unstructured.Unstructured, bool)
	EndpointCounts(namespace, serviceName string) (k8s.EndpointCounts, bool)
}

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
	store          ResourceStore
	eventReader    EventReader
	sseBroker      *sse.Broker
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

// WithStore attaches the read-only Kubernetes Informer store.
func WithStore(store ResourceStore) Option {
	return func(o *options) {
		o.store = store
	}
}

// WithEventReader attaches the Kubernetes Events reader.
func WithEventReader(reader EventReader) Option {
	return func(o *options) {
		o.eventReader = reader
	}
}

// WithSSEBroker attaches the real-time SSE broker for /api/v1/stream.
func WithSSEBroker(broker *sse.Broker) Option {
	return func(o *options) {
		o.sseBroker = broker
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
