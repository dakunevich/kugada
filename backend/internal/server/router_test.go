package server

import (
	"bufio"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"testing/fstest"
	"time"

	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"

	"github.com/dakunevich/kugada/backend/internal/k8s"
	"github.com/dakunevich/kugada/backend/internal/metrics"
	"github.com/dakunevich/kugada/backend/internal/sse"
)

type fakeStore struct {
	synced    bool
	discovery k8s.DiscoveryInfo
	items     map[string][]*unstructured.Unstructured
	endpoints map[string]k8s.EndpointCounts
}

func (f *fakeStore) Synced() bool                { return f.synced }
func (f *fakeStore) Discovery() k8s.DiscoveryInfo { return f.discovery }
func (f *fakeStore) List(plural, namespace string) ([]*unstructured.Unstructured, error) {
	all := f.items[plural]
	out := make([]*unstructured.Unstructured, 0, len(all))
	for _, o := range all {
		if namespace == "" || o.GetNamespace() == namespace {
			out = append(out, o)
		}
	}
	return out, nil
}
func (f *fakeStore) Get(plural, namespace, name string) (*unstructured.Unstructured, bool) {
	for _, o := range f.items[plural] {
		if o.GetNamespace() == namespace && o.GetName() == name {
			return o, true
		}
	}
	return nil, false
}
func (f *fakeStore) EndpointCounts(namespace, serviceName string) (k8s.EndpointCounts, bool) {
	c, ok := f.endpoints[namespace+"/"+serviceName]
	return c, ok
}

func TestHealthzAndReadyz(t *testing.T) {
	store := &fakeStore{synced: false}
	h := NewHandler(
		WithVersion("0.1.0-test"),
		WithMetrics(metrics.New()),
		WithStore(store),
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
	store.synced = true
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/v1/readyz", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /api/v1/readyz (synced) status = %d, want 200", rec.Code)
	}
}

func TestDiscoveryAndResourcesEndpoints(t *testing.T) {
	store := &fakeStore{
		synced: true,
		discovery: k8s.DiscoveryInfo{
			GatewayAPIInstalled:   true,
			BundleVersion:         "v1.2.1",
			Channel:               "experimental",
			RBACScope:             "cluster",
			WatchNamespaces:       []string{},
			EndpointSlicesEnabled: true,
			EventsReadable:        true,
			Resources: []k8s.DiscoveredResource{
				{Group: k8s.GatewayAPIGroup, Version: "v1", Kind: "HTTPRoute", Plural: "httproutes", Available: true},
			},
		},
		items: map[string][]*unstructured.Unstructured{
			"gatewayclasses": {
				{
					Object: map[string]any{
						"apiVersion": "gateway.networking.k8s.io/v1",
						"kind":       "GatewayClass",
						"metadata":   map[string]any{"name": "cilium"},
						"spec":       map[string]any{"controllerName": "io.cilium/gateway-controller"},
						"status": map[string]any{
							"conditions": []any{
								map[string]any{"type": "Accepted", "status": "True"},
							},
						},
					},
				},
			},
			"httproutes": {
				{
					Object: map[string]any{
						"apiVersion": "gateway.networking.k8s.io/v1",
						"kind":       "HTTPRoute",
						"metadata":   map[string]any{"name": "web-route", "namespace": "app"},
						"spec":       map[string]any{"hostnames": []any{"app.kugada.local"}},
						"status": map[string]any{
							"parents": []any{
								map[string]any{
									"conditions": []any{
										map[string]any{"type": "Accepted", "status": "True"},
										map[string]any{"type": "ResolvedRefs", "status": "True"},
									},
								},
							},
						},
					},
				},
				{
					Object: map[string]any{
						"apiVersion": "gateway.networking.k8s.io/v1",
						"kind":       "HTTPRoute",
						"metadata":   map[string]any{"name": "pay-route", "namespace": "billing"},
					},
				},
			},
			"services": {
				{
					Object: map[string]any{
						"apiVersion": "v1",
						"kind":       "Service",
						"metadata":   map[string]any{"name": "empty-svc", "namespace": "app"},
					},
				},
			},
		},
		endpoints: map[string]k8s.EndpointCounts{
			"app/empty-svc": {Ready: 0, NotReady: 1},
		},
	}

	h := NewHandler(WithStore(store))

	// 1. /api/v1/discovery
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/v1/discovery", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /api/v1/discovery status = %d, want 200", rec.Code)
	}
	var disc k8s.DiscoveryInfo
	if err := json.Unmarshal(rec.Body.Bytes(), &disc); err != nil {
		t.Fatalf("unmarshal discovery: %v", err)
	}
	if !disc.GatewayAPIInstalled || disc.BundleVersion != "v1.2.1" {
		t.Errorf("unexpected discovery payload: %+v", disc)
	}

	// 2. /api/v1/resources/httproutes?namespace=app
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/v1/resources/httproutes?namespace=app", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("GET httproutes status = %d, want 200", rec.Code)
	}
	var listResp ResourceListResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &listResp); err != nil {
		t.Fatalf("unmarshal list: %v", err)
	}
	if len(listResp.Items) != 1 || listResp.Items[0].Name != "web-route" || listResp.Items[0].Status != "healthy" {
		t.Errorf("unexpected httproutes list response: %+v", listResp)
	}

	// 3. /api/v1/resources/services (0 ready endpoints -> warning status)
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/v1/resources/services", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("GET services status = %d, want 200", rec.Code)
	}
	var svcResp ResourceListResponse
	_ = json.Unmarshal(rec.Body.Bytes(), &svcResp)
	if len(svcResp.Items) != 1 || svcResp.Items[0].Status != "warning" {
		t.Errorf("expected warning status for 0-endpoint service, got %+v", svcResp)
	}

	// 4. Cluster-scoped detail: /api/v1/resources/gatewayclasses/cilium
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/v1/resources/gatewayclasses/cilium", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("GET gatewayclass detail status = %d, want 200", rec.Code)
	}

	// 5. Namespaced detail: /api/v1/resources/httproutes/app/web-route
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/v1/resources/httproutes/app/web-route", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("GET httproute detail status = %d, want 200", rec.Code)
	}
	var detail ResourceDetailResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &detail); err != nil {
		t.Fatalf("unmarshal detail: %v", err)
	}
	if detail.Kind != "HTTPRoute" || detail.Name != "web-route" || detail.Raw == nil {
		t.Errorf("unexpected detail payload: %+v", detail)
	}

	// 6. Unknown kind -> 400; missing object -> 404
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/v1/resources/secrets", nil))
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("GET secrets status = %d, want 400 (secrets are never exposed)", rec.Code)
	}
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/v1/resources/httproutes/app/missing", nil))
	if rec.Code != http.StatusNotFound {
		t.Fatalf("GET missing route status = %d, want 404", rec.Code)
	}

	// 7. /api/v1/topology endpoint
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/v1/topology?search=web-route", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /api/v1/topology status = %d, want 200", rec.Code)
	}
	if !strings.Contains(rec.Body.String(), `"web-route"`) {
		t.Errorf("expected web-route in /api/v1/topology response, got: %s", rec.Body.String())
	}

	// 8. /api/v1/overview and /api/v1/diagnostics endpoints
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/v1/overview", nil))
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"issuesBySeverity"`) {
		t.Fatalf("GET /api/v1/overview = %d %s", rec.Code, rec.Body.String())
	}
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/v1/diagnostics", nil))
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"issues"`) {
		t.Fatalf("GET /api/v1/diagnostics = %d %s", rec.Code, rec.Body.String())
	}
}

func TestStreamEndpointUnderBasePath(t *testing.T) {
	broker := sse.NewBroker(sse.BrokerOptions{
		DebounceWindow:    15 * time.Millisecond,
		HeartbeatInterval: 5 * time.Second,
	})
	defer broker.Close()

	h := NewHandler(
		WithBasePath("/kugada"),
		WithSSEBroker(broker),
	)
	srv := httptest.NewServer(h)
	defer srv.Close()

	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()

	req, _ := http.NewRequestWithContext(ctx, http.MethodGet, srv.URL+"/kugada/api/v1/stream", nil)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("GET /kugada/api/v1/stream: %v", err)
	}
	defer func() { _ = resp.Body.Close() }()

	scanner := bufio.NewScanner(resp.Body)
	if !scanner.Scan() || scanner.Text() != "event: connected" {
		t.Fatalf("expected 'event: connected', got %q", scanner.Text())
	}

	broker.Publish("httproutes", "added")

	for scanner.Scan() {
		if scanner.Text() == "event: topology_updated" {
			return
		}
	}
	t.Fatal("did not receive topology_updated over /kugada/api/v1/stream")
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
