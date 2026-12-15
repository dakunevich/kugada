package server

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/dakunevich/kugada/backend/internal/metrics"
)

func TestHealthzAndReadyz(t *testing.T) {
	ready := false
	h := NewHandler(
		WithVersion("0.1.0-test"),
		WithMetrics(metrics.New()),
		WithReadinessCheck(func() (bool, string) {
			if !ready {
				return false, "informer cache syncing"
			}
			return true, ""
		}),
	)

	// /api/v1/healthz -> 200
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/v1/healthz", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /api/v1/healthz status = %d, want 200", rec.Code)
	}
	var health HealthResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &health); err != nil {
		t.Fatalf("unmarshal healthz: %v", err)
	}
	if health.Status != "ok" || health.Version != "0.1.0-test" {
		t.Errorf("unexpected healthz response: %+v", health)
	}

	// /api/v1/readyz while syncing -> 503
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/v1/readyz", nil))
	if rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("GET /api/v1/readyz (unsynced) status = %d, want 503", rec.Code)
	}

	// /api/v1/readyz once synced -> 200
	ready = true
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/v1/readyz", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /api/v1/readyz (synced) status = %d, want 200", rec.Code)
	}
}

func TestSPAEmbedAndBasePathInjection(t *testing.T) {
	spa := fstest.MapFS{
		"index.html":    {Data: []byte(`<!doctype html><html><head><title>Kugada</title></head><body><div id="root"></div></body></html>`)},
		"assets/app.js": {Data: []byte(`console.log("kugada");`)},
	}

	h := NewHandler(
		WithBasePath("/kugada"),
		WithSPAFS(spa),
	)

	// Redirect /kugada -> /kugada/
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/kugada", nil))
	if rec.Code != http.StatusMovedPermanently || rec.Header().Get("Location") != "/kugada/" {
		t.Fatalf("GET /kugada = %d (%q), want 301 -> /kugada/", rec.Code, rec.Header().Get("Location"))
	}

	// SPA deep route returns injected index.html
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/kugada/topology", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /kugada/topology status = %d, want 200", rec.Code)
	}
	body := rec.Body.String()
	if !strings.Contains(body, `<base href="/kugada/">`) {
		t.Errorf("index.html missing base href injection: %s", body)
	}
	if !strings.Contains(body, `window.__KUGADA_CONFIG__={"basePath":"/kugada"};`) {
		t.Errorf("index.html missing __KUGADA_CONFIG__ injection: %s", body)
	}

	// Static asset served properly under BASE_PATH
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/kugada/assets/app.js", nil))
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `kugada`) {
		t.Fatalf("GET /kugada/assets/app.js = %d %q", rec.Code, rec.Body.String())
	}

	// Healthz works under BASE_PATH
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/kugada/api/v1/healthz", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /kugada/api/v1/healthz status = %d, want 200", rec.Code)
	}

	// Unknown /api route returns JSON 404 (never index.html)
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/kugada/api/v1/does-not-exist", nil))
	if rec.Code != http.StatusNotFound {
		t.Fatalf("GET /kugada/api/v1/does-not-exist status = %d, want 404", rec.Code)
	}
}

func TestExtensionHooks(t *testing.T) {
	h := NewHandler(
		WithAuthMiddleware(func(next http.Handler) http.Handler {
			return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("X-Kugada-Hook", "active")
				next.ServeHTTP(w, r)
			})
		}),
		WithExtraRoutes(func(mux *http.ServeMux) {
			mux.HandleFunc("GET /api/v1/pro/ping", func(w http.ResponseWriter, _ *http.Request) {
				writeJSON(w, http.StatusOK, map[string]string{"pro": "ok"})
			})
		}),
	)

	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/v1/pro/ping", nil))
	if rec.Code != http.StatusOK || rec.Header().Get("X-Kugada-Hook") != "active" {
		t.Fatalf("extension hook test failed: status=%d header=%q", rec.Code, rec.Header().Get("X-Kugada-Hook"))
	}
}
