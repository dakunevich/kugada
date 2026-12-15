package k8s

import (
	"context"
	"sync"
	"testing"
	"time"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/runtime/schema"
	dynamicfake "k8s.io/client-go/dynamic/fake"
)

func newTestDynamicClient(objects ...runtime.Object) *dynamicfake.FakeDynamicClient {
	scheme := runtime.NewScheme()
	gvrs := map[schema.GroupVersionResource]string{
		{Group: GatewayAPIGroup, Version: "v1", Resource: "gatewayclasses"}: "GatewayClassList",
		{Group: GatewayAPIGroup, Version: "v1", Resource: "gateways"}:       "GatewayList",
		{Group: GatewayAPIGroup, Version: "v1", Resource: "httproutes"}:     "HTTPRouteList",
		{Group: GatewayAPIGroup, Version: "v1beta1", Resource: "referencegrants"}: "ReferenceGrantList",
		ServiceGVR:       "ServiceList",
		NamespaceGVR:     "NamespaceList",
		EndpointSliceGVR: "EndpointSliceList",
	}
	return dynamicfake.NewSimpleDynamicClientWithCustomListKinds(scheme, gvrs, objects...)
}

func makeEndpointSlice(ns, name, svcName string, readyStates []bool) *unstructured.Unstructured {
	eps := make([]any, 0, len(readyStates))
	for i, ready := range readyStates {
		eps = append(eps, map[string]any{
			"addresses": []any{"10.0.0." + string(rune('1'+i))},
			"conditions": map[string]any{
				"ready": ready,
			},
		})
	}
	return &unstructured.Unstructured{
		Object: map[string]any{
			"apiVersion": "discovery.k8s.io/v1",
			"kind":       "EndpointSlice",
			"metadata": map[string]any{
				"name":            name,
				"namespace":       ns,
				"resourceVersion": "1",
				"labels": map[string]any{
					endpointSliceServiceLabel: svcName,
				},
			},
			"addressType": "IPv4",
			"endpoints":   eps,
		},
	}
}

func TestStripEndpointSliceTransformDropsAddressesAndKeepsCounts(t *testing.T) {
	raw := makeEndpointSlice("prod", "web-abc", "web", []bool{true, true, false})

	out, err := StripEndpointSliceTransform(raw)
	if err != nil {
		t.Fatalf("StripEndpointSliceTransform error: %v", err)
	}
	compact := out.(*unstructured.Unstructured)

	if _, found, _ := unstructured.NestedSlice(compact.Object, "endpoints"); found {
		t.Error("expected raw endpoints slice to be stripped from cached object")
	}
	if _, found, _ := unstructured.NestedString(compact.Object, "addressType"); found {
		t.Error("expected addressType to be stripped from cached object")
	}

	counts := extractCompactEndpointCounts(compact)
	if counts.Ready != 2 || counts.NotReady != 1 || counts.Total() != 3 {
		t.Errorf("got counts %+v, want ready=2 notReady=1 total=3", counts)
	}
}

func TestStoreCachesResourcesAndSuppressesEndpointRollingUpdateNoise(t *testing.T) {
	route := &unstructured.Unstructured{
		Object: map[string]any{
			"apiVersion": GatewayAPIGroup + "/v1",
			"kind":       "HTTPRoute",
			"metadata": map[string]any{
				"name":            "web-route",
				"namespace":       "app",
				"resourceVersion": "10",
			},
		},
	}
	ep := makeEndpointSlice("app", "web-1", "web", []bool{true, true})
	dyn := newTestDynamicClient(route, ep)

	disc := DiscoveryInfo{
		GatewayAPIInstalled:   true,
		RBACScope:             "cluster",
		GatewayClassReadable:  true,
		NamespacesReadable:    true,
		EndpointSlicesEnabled: true,
		GVRs: map[string]schema.GroupVersionResource{
			"gatewayclasses": {Group: GatewayAPIGroup, Version: "v1", Resource: "gatewayclasses"},
			"gateways":       {Group: GatewayAPIGroup, Version: "v1", Resource: "gateways"},
			"httproutes":     {Group: GatewayAPIGroup, Version: "v1", Resource: "httproutes"},
		},
	}

	var (
		mu     sync.Mutex
		events []ChangeEvent
	)
	store := NewStore(dyn, disc, StoreOptions{
		OnChange: func(ev ChangeEvent) {
			mu.Lock()
			events = append(events, ev)
			mu.Unlock()
		},
	})

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	if err := store.Start(ctx); err != nil {
		t.Fatalf("store.Start failed: %v", err)
	}
	if !store.Synced() {
		t.Fatal("expected store.Synced() = true")
	}

	// Verify cached HTTPRoute list & get.
	routes, err := store.List("httproutes", "app")
	if err != nil || len(routes) != 1 || routes[0].GetName() != "web-route" {
		t.Fatalf("unexpected httproutes list: len=%d err=%v", len(routes), err)
	}
	if got, ok := store.Get("httproutes", "app", "web-route"); !ok || got.GetName() != "web-route" {
		t.Fatalf("expected Get(httproutes, app, web-route) to succeed")
	}

	// Verify EndpointCounts aggregated.
	counts, ok := store.EndpointCounts("app", "web")
	if !ok || counts.Ready != 2 {
		t.Fatalf("EndpointCounts(app, web) = %+v (ok=%v), want ready=2", counts, ok)
	}

	// 1. Update EndpointSlice 2 -> 3 ready: should NOT trigger SSE change event (rolling update noise).
	ep2 := makeEndpointSlice("app", "web-1", "web", []bool{true, true, true})
	ep2.SetResourceVersion("2")
	if _, err := dyn.Resource(EndpointSliceGVR).Namespace("app").Update(ctx, ep2, metav1.UpdateOptions{}); err != nil {
		t.Fatalf("update EndpointSlice 2->3: %v", err)
	}
	time.Sleep(80 * time.Millisecond)

	mu.Lock()
	if len(events) != 0 {
		t.Errorf("expected 0 SSE events for 2->3 ready transition, got %+v", events)
	}
	mu.Unlock()

	// 2. Update EndpointSlice 3 -> 0 ready: MUST trigger SSE change event!
	ep0 := makeEndpointSlice("app", "web-1", "web", []bool{false})
	ep0.SetResourceVersion("3")
	if _, err := dyn.Resource(EndpointSliceGVR).Namespace("app").Update(ctx, ep0, metav1.UpdateOptions{}); err != nil {
		t.Fatalf("update EndpointSlice 3->0: %v", err)
	}

	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		mu.Lock()
		n := len(events)
		mu.Unlock()
		if n > 0 {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}

	mu.Lock()
	defer mu.Unlock()
	if len(events) != 1 || events[0].Resource != "endpointslices" || events[0].Name != "web" {
		t.Fatalf("expected 1 endpointslices transition event for web, got %+v", events)
	}
}

func TestStoreStrictWatchNamespacesSynthesizesNamespaces(t *testing.T) {
	routeA := &unstructured.Unstructured{
		Object: map[string]any{
			"apiVersion": GatewayAPIGroup + "/v1",
			"kind":       "HTTPRoute",
			"metadata":   map[string]any{"name": "r-a", "namespace": "team-a"},
		},
	}
	routeB := &unstructured.Unstructured{
		Object: map[string]any{
			"apiVersion": GatewayAPIGroup + "/v1",
			"kind":       "HTTPRoute",
			"metadata":   map[string]any{"name": "r-b", "namespace": "team-b"},
		},
	}
	dyn := newTestDynamicClient(routeA, routeB)

	disc := DiscoveryInfo{
		GatewayAPIInstalled:   true,
		RBACScope:             "namespaced",
		WatchNamespaces:       []string{"team-a"},
		GatewayClassReadable:  false,
		NamespacesReadable:    false,
		EndpointSlicesEnabled: false,
		GVRs: map[string]schema.GroupVersionResource{
			"httproutes": {Group: GatewayAPIGroup, Version: "v1", Resource: "httproutes"},
		},
	}

	store := NewStore(dyn, disc, StoreOptions{})
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	if err := store.Start(ctx); err != nil {
		t.Fatalf("store.Start failed: %v", err)
	}

	routes, err := store.List("httproutes", "")
	if err != nil {
		t.Fatalf("List httproutes: %v", err)
	}
	if len(routes) != 1 || routes[0].GetNamespace() != "team-a" {
		t.Fatalf("expected only team-a route in strict namespace mode, got %d items", len(routes))
	}

	namespaces, err := store.List("namespaces", "")
	if err != nil || len(namespaces) != 1 || namespaces[0].GetName() != "team-a" {
		t.Fatalf("expected synthesized team-a namespace, got %+v (err=%v)", namespaces, err)
	}
}
