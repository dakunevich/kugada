package diagnostics

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"sigs.k8s.io/yaml"

	"github.com/dakunevich/kugada/backend/internal/k8s"
	"github.com/dakunevich/kugada/backend/internal/metrics"
	"github.com/dakunevich/kugada/backend/internal/topology"
)

func u(m map[string]any) *unstructured.Unstructured {
	return &unstructured.Unstructured{Object: m}
}

func TestEvaluateCoversAll12DiagnosticRulesAndValidReferenceGrantYAML(t *testing.T) {
	snap := topology.Snapshot{
		Discovery: k8s.DiscoveryInfo{
			GatewayAPIInstalled:   true,
			RBACScope:             "cluster",
			GatewayClassReadable:  true,
			NamespacesReadable:    true,
			EndpointSlicesEnabled: true,
			Resources: []k8s.DiscoveredResource{
				{Kind: "GatewayClass", Available: true},
				{Kind: "Gateway", Available: true},
				{Kind: "HTTPRoute", Available: true},
				{Kind: "ReferenceGrant", Available: true},
			},
		},
		GatewayClasses: []*unstructured.Unstructured{
			u(map[string]any{"metadata": map[string]any{"name": "cilium"}}),
		},
		Gateways: []*unstructured.Unstructured{
			// Healthy gateway
			u(map[string]any{
				"metadata": map[string]any{"name": "main-gw", "namespace": "infra"},
				"spec": map[string]any{
					"gatewayClassName": "cilium",
					"listeners": []any{
						map[string]any{"name": "http", "protocol": "HTTP", "port": int64(80)},
					},
				},
				"status": map[string]any{
					"addresses": []any{map[string]any{"value": "10.0.0.50"}},
					"conditions": []any{
						map[string]any{"type": "Accepted", "status": "True"},
						map[string]any{"type": "Programmed", "status": "True"},
					},
					"listeners": []any{
						map[string]any{
							"name":           "http",
							"attachedRoutes": int64(2),
							"conditions": []any{
								map[string]any{"type": "Accepted", "status": "True"},
								map[string]any{"type": "Programmed", "status": "True"},
								map[string]any{"type": "ResolvedRefs", "status": "True"},
							},
						},
					},
				},
			}),
			// Broken gateway triggering GW_CLASS_MISSING, GW_NOT_ACCEPTED, GW_NOT_PROGRAMMED,
			// LISTENER_CONFLICTED, LISTENER_REFS_UNRESOLVED
			u(map[string]any{
				"metadata": map[string]any{"name": "broken-gw", "namespace": "infra"},
				"spec": map[string]any{
					"gatewayClassName": "nonexistent-class",
					"listeners": []any{
						map[string]any{"name": "dup", "protocol": "HTTP", "port": int64(8080)},
						map[string]any{"name": "tls", "protocol": "HTTPS", "port": int64(443)},
					},
				},
				"status": map[string]any{
					"conditions": []any{
						map[string]any{"type": "Accepted", "status": "False", "reason": "Invalid", "message": "class missing"},
						map[string]any{"type": "Programmed", "status": "False", "reason": "Pending", "message": "envoy error"},
					},
					"listeners": []any{
						map[string]any{
							"name": "dup",
							"conditions": []any{
								map[string]any{"type": "Conflicted", "status": "True", "reason": "HostnameConflict"},
							},
						},
						map[string]any{
							"name": "tls",
							"conditions": []any{
								map[string]any{"type": "ResolvedRefs", "status": "False", "reason": "InvalidCertificateRef"},
							},
						},
					},
				},
			}),
		},
		Services: []*unstructured.Unstructured{
			u(map[string]any{
				"metadata": map[string]any{"name": "web-v1", "namespace": "app"},
				"spec":     map[string]any{"ports": []any{map[string]any{"port": int64(8080)}}},
			}),
			u(map[string]any{
				"metadata": map[string]any{"name": "empty-svc", "namespace": "app"},
				"spec":     map[string]any{"ports": []any{map[string]any{"port": int64(80)}}},
			}),
			u(map[string]any{
				"metadata": map[string]any{"name": "shared-auth", "namespace": "shared"},
				"spec":     map[string]any{"ports": []any{map[string]any{"port": int64(50051)}}},
			}),
		},
		EndpointCounts: map[string]k8s.EndpointCounts{
			"app/web-v1":         {Ready: 2, NotReady: 0},
			"app/empty-svc":      {Ready: 0, NotReady: 1},
			"shared/shared-auth": {Ready: 1, NotReady: 0},
		},
		ReferenceGrants: []*unstructured.Unstructured{
			// Unused grant -> REF_GRANT_UNUSED
			u(map[string]any{
				"metadata": map[string]any{"name": "unused-grant", "namespace": "shared"},
				"spec": map[string]any{
					"from": []any{map[string]any{"group": k8s.GatewayAPIGroup, "kind": "HTTPRoute", "namespace": "other"}},
					"to":   []any{map[string]any{"group": "", "kind": "Service", "name": "nope"}},
				},
			}),
		},
		HTTPRoutes: []*unstructured.Unstructured{
			// Route A: triggers ROUTE_HOST_OVERLAP with Route B + ROUTE_BACKEND_NO_ENDPOINTS
			u(map[string]any{
				"metadata": map[string]any{"name": "overlap-a", "namespace": "app"},
				"spec": map[string]any{
					"parentRefs": []any{map[string]any{"name": "main-gw", "namespace": "infra"}},
					"hostnames":  []any{"app.kugada.local"},
					"rules": []any{
						map[string]any{
							"matches":     []any{map[string]any{"path": map[string]any{"type": "PathPrefix", "value": "/api"}}},
							"backendRefs": []any{map[string]any{"name": "empty-svc", "port": int64(80)}},
						},
					},
				},
				"status": map[string]any{
					"parents": []any{
						map[string]any{"conditions": []any{map[string]any{"type": "Accepted", "status": "True"}}},
					},
				},
			}),
			// Route B: triggers ROUTE_HOST_OVERLAP + ROUTE_BACKEND_MISSING + REF_GRANT_MISSING
			u(map[string]any{
				"metadata": map[string]any{"name": "overlap-b", "namespace": "billing"},
				"spec": map[string]any{
					"parentRefs": []any{map[string]any{"name": "main-gw", "namespace": "infra"}},
					"hostnames":  []any{"app.kugada.local"},
					"rules": []any{
						map[string]any{
							"matches": []any{map[string]any{"path": map[string]any{"type": "PathPrefix", "value": "/api"}}},
							"backendRefs": []any{
								map[string]any{"name": "ghost-svc", "port": int64(8080)},
								map[string]any{"name": "shared-auth", "namespace": "shared", "port": int64(50051)},
							},
						},
					},
				},
				"status": map[string]any{
					"parents": []any{
						map[string]any{"conditions": []any{map[string]any{"type": "Accepted", "status": "True"}}},
					},
				},
			}),
			// Route C: triggers ROUTE_PARENT_MISSING + ROUTE_DETACHED
			u(map[string]any{
				"metadata": map[string]any{"name": "detached-route", "namespace": "app"},
				"spec": map[string]any{
					"parentRefs": []any{map[string]any{"name": "no-such-gw", "namespace": "infra"}},
					"rules":      []any{},
				},
				"status": map[string]any{
					"parents": []any{
						map[string]any{"conditions": []any{map[string]any{"type": "Accepted", "status": "False", "reason": "NoMatchingParent"}}},
					},
				},
			}),
		},
	}

	issues := Evaluate(snap)

	seenCodes := make(map[string]Issue)
	for _, iss := range issues {
		seenCodes[iss.Code] = iss
	}

	expectedCodes := []string{
		CodeGWClassMissing,
		CodeGWNotAccepted,
		CodeGWNotProgrammed,
		CodeListenerConflicted,
		CodeListenerRefsUnresolved,
		CodeRouteDetached,
		CodeRouteParentMissing,
		CodeRouteBackendMissing,
		CodeRouteBackendNoEndpoint,
		CodeRefGrantMissing,
		CodeRefGrantUnused,
		CodeRouteHostOverlap,
	}

	for _, code := range expectedCodes {
		if _, ok := seenCodes[code]; !ok {
			t.Errorf("expected diagnostic rule %s to fire, but it was missing", code)
		}
	}

	// Verify REF_GRANT_MISSING generates valid parseable ReferenceGrant YAML.
	rgIssue := seenCodes[CodeRefGrantMissing]
	if rgIssue.SuggestedAction == nil || rgIssue.SuggestedAction.YAMLSnippet == "" {
		t.Fatalf("REF_GRANT_MISSING missing suggestedAction.yamlSnippet")
	}
	var parsed map[string]any
	if err := yaml.Unmarshal([]byte(rgIssue.SuggestedAction.YAMLSnippet), &parsed); err != nil {
		t.Fatalf("generated ReferenceGrant YAML failed to parse: %v\nYAML:\n%s", err, rgIssue.SuggestedAction.YAMLSnippet)
	}
	if parsed["apiVersion"] != "gateway.networking.k8s.io/v1beta1" || parsed["kind"] != "ReferenceGrant" {
		t.Errorf("unexpected ReferenceGrant header: %+v", parsed)
	}
	meta := parsed["metadata"].(map[string]any)
	if meta["namespace"] != "shared" {
		t.Errorf("ReferenceGrant namespace = %v, want shared", meta["namespace"])
	}

	// Verify AttachToGraph attaches issueIds onto topology nodes.
	graph := topology.Build(snap, topology.FilterOptions{})
	AttachToGraph(&graph, issues)
	foundAttached := false
	for _, n := range graph.Nodes {
		if n.ID == topology.GatewayID("infra", "broken-gw") && len(n.IssueIDs) > 0 {
			foundAttached = true
		}
	}
	if !foundAttached {
		t.Error("expected AttachToGraph to populate issueIds on Gateway/infra/broken-gw")
	}

	// Verify BuildOverview aggregates counts & listeners.
	overview := BuildOverview(snap, issues)
	if len(overview.Listeners) != 3 {
		t.Errorf("overview listeners count = %d, want 3", len(overview.Listeners))
	}
	if overview.IssuesBySeverity.Error == 0 || overview.IssuesBySeverity.Warning == 0 || overview.IssuesBySeverity.Info == 0 {
		t.Errorf("expected non-zero error/warning/info counts, got %+v", overview.IssuesBySeverity)
	}

	// Verify Prometheus gauge kugada_diagnostic_issues updates and clears cleanly.
	collector := metrics.New()
	collector.ReplaceDiagnosticIssues(MetricCounts(issues))

	rec := httptest.NewRecorder()
	collector.Handler().ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/metrics", nil))
	if !strings.Contains(rec.Body.String(), `kugada_diagnostic_issues{code="REF_GRANT_MISSING",namespace="billing",severity="error"} 1`) {
		t.Errorf("expected REF_GRANT_MISSING metric in /metrics output:\n%s", rec.Body.String())
	}

	// Clearing issues resets gauge cleanly.
	collector.ReplaceDiagnosticIssues(MetricCounts(nil))
	rec = httptest.NewRecorder()
	collector.Handler().ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/metrics", nil))
	if strings.Contains(rec.Body.String(), `code="REF_GRANT_MISSING"`) {
		t.Errorf("expected REF_GRANT_MISSING metric to disappear after resolution")
	}
}
