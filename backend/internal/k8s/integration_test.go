//go:build integration

package k8s_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"

	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"sigs.k8s.io/controller-runtime/pkg/envtest"

	"github.com/dakunevich/kugada/backend/internal/k8s"
	"github.com/dakunevich/kugada/backend/internal/server"
	"github.com/dakunevich/kugada/backend/internal/sse"
)

func TestEnvtestDiscoveryInformerWatchAndSSE(t *testing.T) {
	if os.Getenv("KUBEBUILDER_ASSETS") == "" {
		// Check standard default kubebuilder path before skipping.
		if _, err := os.Stat("/usr/local/kubebuilder/bin/kube-apiserver"); err != nil {
			t.Skip("KUBEBUILDER_ASSETS not set and /usr/local/kubebuilder/bin/kube-apiserver not found; install via `setup-envtest use` to run envtest integration tests")
		}
	}

	env := &envtest.Environment{
		CRDDirectoryPaths:     []string{filepath.Join("testdata", "crds")},
		ErrorIfCRDPathMissing: true,
	}

	cfg, err := env.Start()
	if err != nil {
		t.Fatalf("envtest.Start: %v", err)
	}
	t.Cleanup(func() {
		if stopErr := env.Stop(); stopErr != nil {
			t.Errorf("envtest.Stop: %v", stopErr)
		}
	})

	clients, err := k8s.NewClientsFromConfig(cfg)
	if err != nil {
		t.Fatalf("NewClientsFromConfig: %v", err)
	}

	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	// Create two namespaces to verify WATCH_NAMESPACES filtering as well.
	for _, ns := range []string{"team-a", "team-b"} {
		if _, err := clients.Typed.CoreV1().Namespaces().Create(ctx, &corev1.Namespace{
			ObjectMeta: metav1.ObjectMeta{Name: ns},
		}, metav1.CreateOptions{}); err != nil {
			t.Fatalf("create namespace %s: %v", ns, err)
		}
	}

	// 1. Verify Discovery reads real CRDs + bundle-version + channel.
	disc := k8s.Discover(ctx, clients.APIExtensions, clients.Discovery, clients.Typed, k8s.DiscoveryOptions{
		WatchNamespaces:      []string{"team-a"},
		EnableEndpointSlices: true,
	})
	if !disc.GatewayAPIInstalled || disc.BundleVersion != "v1.2.1" || disc.Channel != "experimental" {
		t.Fatalf("unexpected envtest discovery: %+v", disc)
	}

	// 2. Verify /readyz is 503 before WaitForCacheSync and 200 after.
	broker := sse.NewBroker(sse.BrokerOptions{
		DebounceWindow:    30 * time.Millisecond,
		HeartbeatInterval: 5 * time.Second,
	})
	defer broker.Close()

	store := k8s.NewStore(clients.Dynamic, disc, k8s.StoreOptions{
		OnChange: func(ev k8s.ChangeEvent) {
			broker.Publish(ev.Resource, ev.Action)
		},
	})

	handler := server.NewHandler(
		server.WithStore(store),
		server.WithSSEBroker(broker),
	)

	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/v1/readyz", nil))
	if rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("GET /api/v1/readyz before sync = %d, want 503", rec.Code)
	}

	if err := store.Start(ctx); err != nil {
		t.Fatalf("store.Start: %v", err)
	}

	rec = httptest.NewRecorder()
	handler.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/v1/readyz", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /api/v1/readyz after sync = %d, want 200", rec.Code)
	}

	// 3. Subscribe to SSE, create HTTPRoutes in team-a (watched) and team-b (ignored).
	subCh, unsub := broker.Subscribe()
	defer unsub()

	httpRouteGVR := disc.GVRs["httproutes"]
	for _, ns := range []string{"team-a", "team-b"} {
		route := &unstructured.Unstructured{
			Object: map[string]any{
				"apiVersion": "gateway.networking.k8s.io/v1",
				"kind":       "HTTPRoute",
				"metadata": map[string]any{
					"name":      "demo-route",
					"namespace": ns,
				},
				"spec": map[string]any{
					"hostnames": []any{"demo.kugada.local"},
				},
			},
		}
		if _, err := clients.Dynamic.Resource(httpRouteGVR).Namespace(ns).Create(ctx, route, metav1.CreateOptions{}); err != nil {
			t.Fatalf("create HTTPRoute in %s: %v", ns, err)
		}
	}

	select {
	case ev := <-subCh:
		if ev.Type != "topology_updated" || ev.LastResource != "httproutes" {
			t.Fatalf("unexpected SSE event: %+v", ev)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("timed out waiting for Watch -> SSE delivery")
	}

	routes, err := store.List("httproutes", "")
	if err != nil {
		t.Fatalf("store.List httproutes: %v", err)
	}
	if len(routes) != 1 || routes[0].GetNamespace() != "team-a" {
		t.Fatalf("expected only 1 watched HTTPRoute in team-a, got %d", len(routes))
	}
}
