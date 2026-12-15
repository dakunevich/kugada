package server

import (
	"bytes"
	"encoding/json"
	"io/fs"
	"log/slog"
	"net/http"
	"path"
	"strings"
	"time"

	"github.com/dakunevich/kugada/backend/internal/config"
)

// NewHandler constructs the root HTTP handler with /api/v1 endpoints,
// thin extension hooks, runtime BASE_PATH support, and embedded SPA serving.
func NewHandler(opts ...Option) http.Handler {
	cfg := &options{
		version: "0.1.0-dev",
		logger:  slog.Default(),
		readinessCheck: func() (bool, string) {
			return true, ""
		},
	}
	for _, opt := range opts {
		opt(cfg)
	}
	cfg.basePath = config.NormalizeBasePath(cfg.basePath)

	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/v1/healthz", handleHealthz(cfg))
	mux.HandleFunc("GET /api/v1/readyz", handleReadyz(cfg))

	for _, reg := range cfg.extraRoutes {
		reg(mux)
	}

	if cfg.spaFS != nil {
		mux.Handle("/", newSPAHandler(cfg.spaFS, cfg.basePath))
	} else {
		mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
			if strings.HasPrefix(r.URL.Path, "/api/") {
				writeJSON(w, http.StatusNotFound, ErrorResponse{Error: "endpoint not found", Code: "NOT_FOUND"})
				return
			}
			w.Header().Set("Content-Type", "text/plain; charset=utf-8")
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte("Kugada backend running (SPA not embedded)"))
		})
	}

	var handler http.Handler = mux
	// Apply custom extension middlewares (e.g. Kugada Pro auth) in registration order.
	for i := len(cfg.middlewares) - 1; i >= 0; i-- {
		handler = cfg.middlewares[i](handler)
	}

	handler = observeMiddleware(cfg, handler)
	handler = recoveryMiddleware(cfg.logger, handler)

	if cfg.basePath != "" {
		handler = basePathMiddleware(cfg.basePath, handler)
	}

	return handler
}

func handleHealthz(cfg *options) http.HandlerFunc {
	return func(w http.ResponseWriter, _ *http.Request) {
		writeJSON(w, http.StatusOK, HealthResponse{
			Status:  "ok",
			Version: cfg.version,
		})
	}
}

func handleReadyz(cfg *options) http.HandlerFunc {
	return func(w http.ResponseWriter, _ *http.Request) {
		ready, reason := cfg.readinessCheck()
		status := http.StatusOK
		if !ready {
			status = http.StatusServiceUnavailable
		}
		writeJSON(w, status, ReadyResponse{
			Ready:       ready,
			CacheSynced: ready,
			Reason:      reason,
		})
	}
}

func writeJSON(w http.ResponseWriter, status int, payload any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(payload)
}

func newSPAHandler(spaFS fs.FS, basePath string) http.Handler {
	fileServer := http.FileServer(http.FS(spaFS))
	rawIndex, err := fs.ReadFile(spaFS, "index.html")
	var renderedIndex []byte
	if err == nil {
		renderedIndex = injectRuntimeConfig(rawIndex, basePath)
	}

	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasPrefix(r.URL.Path, "/api/") {
			writeJSON(w, http.StatusNotFound, ErrorResponse{Error: "endpoint not found", Code: "NOT_FOUND"})
			return
		}

		clean := strings.TrimPrefix(path.Clean(r.URL.Path), "/")
		if clean != "" && clean != "." {
			if info, statErr := fs.Stat(spaFS, clean); statErr == nil && !info.IsDir() {
				fileServer.ServeHTTP(w, r)
				return
			}
		}

		if len(renderedIndex) == 0 {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Header().Set("Cache-Control", "no-cache")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write(renderedIndex)
	})
}

// injectRuntimeConfig embeds <base href="..."> and window.__KUGADA_CONFIG__ into index.html
// so the same container image works seamlessly at "/" or any subpath such as "/kugada".
func injectRuntimeConfig(indexHTML []byte, basePath string) []byte {
	cfgJSON, _ := json.Marshal(struct {
		BasePath string `json:"basePath"`
	}{BasePath: basePath})

	baseHref := "/"
	if basePath != "" {
		baseHref = basePath + "/"
	}
	snippet := []byte(`<base href="` + baseHref + `"><script>window.__KUGADA_CONFIG__=` + string(cfgJSON) + `;</script>`)

	if idx := bytes.Index(indexHTML, []byte("<head>")); idx >= 0 {
		insertAt := idx + len("<head>")
		out := make([]byte, 0, len(indexHTML)+len(snippet))
		out = append(out, indexHTML[:insertAt]...)
		out = append(out, snippet...)
		out = append(out, indexHTML[insertAt:]...)
		return out
	}
	return append(snippet, indexHTML...)
}

func basePathMiddleware(basePath string, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == basePath {
			http.Redirect(w, r, basePath+"/", http.StatusMovedPermanently)
			return
		}
		if strings.HasPrefix(r.URL.Path, basePath+"/") {
			r2 := r.Clone(r.Context())
			r2.URL.Path = strings.TrimPrefix(r.URL.Path, basePath)
			if r2.URL.Path == "" {
				r2.URL.Path = "/"
			}
			next.ServeHTTP(w, r2)
			return
		}
		http.NotFound(w, r)
	})
}

type statusRecorder struct {
	http.ResponseWriter
	status int
}

func (sr *statusRecorder) WriteHeader(code int) {
	sr.status = code
	sr.ResponseWriter.WriteHeader(code)
}

func (sr *statusRecorder) Flush() {
	if flusher, ok := sr.ResponseWriter.(http.Flusher); ok {
		flusher.Flush()
	}
}

func observeMiddleware(cfg *options, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		rec := &statusRecorder{ResponseWriter: w, status: http.StatusOK}
		next.ServeHTTP(rec, r)
		dur := time.Since(start)

		if cfg.metrics != nil {
			routeLabel := routeMetricLabel(r.URL.Path)
			cfg.metrics.ObserveHTTP(r.Method, routeLabel, rec.status, dur)
		}
		if r.URL.Path != "/api/v1/healthz" && r.URL.Path != "/api/v1/readyz" {
			cfg.logger.Debug("http request",
				"method", r.Method,
				"path", r.URL.Path,
				"status", rec.status,
				"duration_ms", dur.Milliseconds(),
			)
		}
	})
}

func routeMetricLabel(p string) string {
	switch {
	case strings.HasPrefix(p, "/api/v1/resources/"):
		return "/api/v1/resources/:kind"
	case strings.HasPrefix(p, "/api/v1/"):
		return p
	default:
		return "spa"
	}
}

func recoveryMiddleware(logger *slog.Logger, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		defer func() {
			if rec := recover(); rec != nil {
				logger.Error("http handler panic recovered", "panic", rec, "path", r.URL.Path)
				writeJSON(w, http.StatusInternalServerError, ErrorResponse{
					Error: "internal server error",
					Code:  "INTERNAL_ERROR",
				})
			}
		}()
		next.ServeHTTP(w, r)
	})
}
