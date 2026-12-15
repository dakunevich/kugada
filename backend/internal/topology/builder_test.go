package topology

import (
	"encoding/json"
	"fmt"
	"testing"

	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"

	"github.com/dakunevich/kugada/backend/internal/k8s"
)

func unstr(m map[string]any) *unstructured.Unstructured {
	return &unstructured.Unstructured{Object: m}
}

func baseClusterSnapshot() Snapshot {
	return Snapshot{
		Discovery: k8s.DiscoveryInfo{
			GatewayAPIInstalled:   true,
			RBACScope:             "cluster",
			GatewayClassReadable:  true,
			NamespacesReadable:    true,
			EndpointSlicesEnabled: true,
		},
		Namespaces: []*unstructured.Unstructured{
			unstr(map[string]any{"metadata": map[string]any{"name": "infra"}}),
			unstr(map[string]any{"metadata": map[string]any{"name": "app", "labels": map[string]any{"gateway-access": "allowed"}}}),
			unstr(map[string]any{"metadata": map[string]any{"name": "billing", "labels": map[string]any{"gateway-access": "allowed"}}}),
			unstr(map[string]any{"metadata": map[string]any{"name": "payments"}}),
			unstr(map[string]any{"metadata": map[string]any{"name": "shared"}}),
		},
		GatewayClasses: []*unstructured.Unstructured{
			unstr(map[string]any{
				"metadata": map[string]any{"name": "cilium"},
				"spec":     map[string]any{"controllerName": "io.cilium/gateway-controller"},
				"status": map[string]any{
					"conditions": []any{map[string]any{"type": "Accepted", "status": "True"}},
				},
			}),
		},
		Gateways: []*unstructured.Unstructured{
			unstr(map[string]any{
				"metadata": map[string]any{"name": "main-gw", "namespace": "infra"},
				"spec": map[string]any{
					"gatewayClassName": "cilium",
					"listeners": []any{
						map[string]any{
							"name":     "http",
							"protocol": "HTTP",
							"port":     int64(80),
							"hostname": "*.kugada.local",
							"allowedRoutes": map[string]any{
								"namespaces": map[string]any{
									"from": "Selector",
									"selector": map[string]any{
										"matchLabels": map[string]any{"gateway-access": "allowed"},
									},
								},
							},
						},
						map[string]any{
							"name":     "tls",
							"protocol": "TLS",
							"port":     int64(8443),
							"hostname": "vault.kugada.local",
							"allowedRoutes": map[string]any{
								"namespaces": map[string]any{"from": "All"},
							},
						},
						map[string]any{
							"name":     "tcp",
							"protocol": "TCP",
							"port":     int64(5432),
							"allowedRoutes": map[string]any{
								"namespaces": map[string]any{"from": "All"},
							},
						},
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
							"attachedRoutes": int64(3),
							"conditions": []any{
								map[string]any{"type": "Accepted", "status": "True"},
								map[string]any{"type": "Programmed", "status": "True"},
								map[string]any{"type": "ResolvedRefs", "status": "True"},
							},
						},
					},
				},
			}),
		},
		Services: []*unstructured.Unstructured{
			unstr(map[string]any{
				"metadata": map[string]any{"name": "web-v1", "namespace": "app"},
				"spec":     map[string]any{"ports": []any{map[string]any{"port": int64(8080)}}},
			}),
			unstr(map[string]any{
				"metadata": map[string]any{"name": "web-v2", "namespace": "app"},
				"spec":     map[string]any{"ports": []any{map[string]any{"port": int64(8080)}}},
			}),
			unstr(map[string]any{
				"metadata": map[string]any{"name": "payments-core", "namespace": "payments"},
				"spec":     map[string]any{"ports": []any{map[string]any{"port": int64(80)}}},
			}),
			unstr(map[string]any{
				"metadata": map[string]any{"name": "shared-auth", "namespace": "shared"},
				"spec":     map[string]any{"ports": []any{map[string]any{"port": int64(50051)}}},
			}),
			unstr(map[string]any{
				"metadata": map[string]any{"name": "empty-svc", "namespace": "app"},
				"spec":     map[string]any{"ports": []any{map[string]any{"port": int64(80)}}},
			}),
		},
		EndpointCounts: map[string]k8s.EndpointCounts{
			"app/web-v1":             {Ready: 2, NotReady: 0},
			"app/web-v2":             {Ready: 1, NotReady: 0},
			"payments/payments-core": {Ready: 2, NotReady: 0},
			"shared/shared-auth":     {Ready: 1, NotReady: 0},
			"app/empty-svc":          {Ready: 0, NotReady: 2},
		},
		ReferenceGrants: []*unstructured.Unstructured{
			unstr(map[string]any{
				"metadata": map[string]any{"name": "allow-billing", "namespace": "payments"},
				"spec": map[string]any{
					"from": []any{map[string]any{"group": k8s.GatewayAPIGroup, "kind": "HTTPRoute", "namespace": "billing"}},
					"to":   []any{map[string]any{"group": "", "kind": "Service", "name": "payments-core"}},
				},
			}),
			// Grant for wrong service name: must NOT authorize shared-auth!
			unstr(map[string]any{
				"metadata": map[string]any{"name": "wrong-target", "namespace": "shared"},
				"spec": map[string]any{
					"from": []any{map[string]any{"group": k8s.GatewayAPIGroup, "kind": "HTTPRoute", "namespace": "billing"}},
					"to":   []any{map[string]any{"group": "", "kind": "Service", "name": "other-svc"}},
				},
			}),
		},
		HTTPRoutes: []*unstructured.Unstructured{
			// 1. Weighted route with multi-rule targeting web-v1 + ExtensionRef
			unstr(map[string]any{
				"metadata": map[string]any{"name": "web-route", "namespace": "app"},
				"spec": map[string]any{
					"parentRefs": []any{map[string]any{"name": "main-gw", "namespace": "infra", "sectionName": "http"}},
					"hostnames":  []any{"app.kugada.local"},
					"rules": []any{
						map[string]any{
							"matches": []any{map[string]any{"path": map[string]any{"value": "/api"}}},
							"filters": []any{
								map[string]any{
									"type": "ExtensionRef",
									"extensionRef": map[string]any{
										"group": "cilium.io",
										"kind":  "CiliumEnvoyConfig",
										"name":  "rate-limit",
									},
								},
							},
							"backendRefs": []any{
								map[string]any{"name": "web-v1", "port": int64(8080), "weight": int64(80)},
								map[string]any{"name": "web-v2", "port": int64(8080), "weight": int64(20)},
							},
						},
						map[string]any{
							"matches": []any{map[string]any{"path": map[string]any{"value": "/static"}}},
							"backendRefs": []any{
								map[string]any{"name": "web-v1", "port": int64(8080), "weight": int64(100)},
							},
						},
					},
				},
				"status": map[string]any{
					"parents": []any{
						map[string]any{
							"parentRef": map[string]any{"name": "main-gw", "namespace": "infra", "sectionName": "http"},
							"conditions": []any{
								map[string]any{"type": "Accepted", "status": "True"},
								map[string]any{"type": "ResolvedRefs", "status": "True"},
							},
						},
					},
				},
			}),
			// 2. Cross-NS WITH ReferenceGrant
			unstr(map[string]any{
				"metadata": map[string]any{"name": "pay-route", "namespace": "billing"},
				"spec": map[string]any{
					"parentRefs": []any{map[string]any{"name": "main-gw", "namespace": "infra", "port": int64(80)}},
					"hostnames":  []any{"pay.kugada.local"},
					"rules": []any{
						map[string]any{
							"backendRefs": []any{
								map[string]any{"name": "payments-core", "namespace": "payments", "port": int64(80)},
							},
						},
					},
				},
			}),
			// 3. Cross-NS WITHOUT matching ReferenceGrant + missing Service
			unstr(map[string]any{
				"metadata": map[string]any{"name": "broken-route", "namespace": "billing"},
				"spec": map[string]any{
					"parentRefs": []any{map[string]any{"name": "main-gw", "namespace": "infra"}},
					"hostnames":  []any{"auth.kugada.local"},
					"rules": []any{
						map[string]any{
							"backendRefs": []any{
								map[string]any{"name": "shared-auth", "namespace": "shared", "port": int64(50051)},
								map[string]any{"name": "ghost-svc", "port": int64(8080)},
							},
						},
					},
				},
			}),
			// 4. Service with 0 ready endpoints
			unstr(map[string]any{
				"metadata": map[string]any{"name": "empty-route", "namespace": "app"},
				"spec": map[string]any{
					"parentRefs": []any{map[string]any{"name": "main-gw", "namespace": "infra", "sectionName": "http"}},
					"hostnames":  []any{"empty.kugada.local"},
					"rules": []any{
						map[string]any{
							"backendRefs": []any{
								map[string]any{"name": "empty-svc", "port": int64(80)},
							},
						},
					},
				},
			}),
		},
		TLSRoutes: []*unstructured.Unstructured{
			unstr(map[string]any{
				"metadata": map[string]any{"name": "vault-tls", "namespace": "app"},
				"spec": map[string]any{
					"parentRefs": []any{map[string]any{"name": "main-gw", "namespace": "infra", "sectionName": "tls"}},
					"hostnames":  []any{"vault.kugada.local"},
					"rules": []any{
						map[string]any{"backendRefs": []any{map[string]any{"name": "web-v1", "port": int64(8080)}}},
					},
				},
			}),
		},
		TCPRoutes: []*unstructured.Unstructured{
			unstr(map[string]any{
				"metadata": map[string]any{"name": "pg-tcp", "namespace": "app"},
				"spec": map[string]any{
					"parentRefs": []any{map[string]any{"name": "main-gw", "namespace": "infra", "sectionName": "tcp"}},
					"rules": []any{
						map[string]any{"backendRefs": []any{map[string]any{"name": "web-v1", "port": int64(8080)}}},
					},
				},
			}),
		},
	}
}

func indexNodes(g Graph) map[string]Node {
	m := make(map[string]Node, len(g.Nodes))
	for _, n := range g.Nodes {
		m[n.ID] = n
	}
	return m
}

func indexEdges(g Graph) map[string]Edge {
	m := make(map[string]Edge, len(g.Edges))
	for _, e := range g.Edges {
		m[e.ID] = e
	}
	return m
}

func TestBuildFullTopologySemantics(t *testing.T) {
	snap := baseClusterSnapshot()
	g := Build(snap, FilterOptions{})

	nodes := indexNodes(g)
	edges := indexEdges(g)

	// 1. Multi-rule aggregation + ExtensionRef on web-route
	webNode, ok := nodes[RouteID("HTTPRoute", "app", "web-route")]
	if !ok {
		t.Fatal("missing HTTPRoute/app/web-route node")
	}
	if len(webNode.Summary.ExtensionRefs) != 1 || webNode.Summary.ExtensionRefs[0].Kind != "CiliumEnvoyConfig" {
		t.Errorf("expected CiliumEnvoyConfig ExtensionRef, got %+v", webNode.Summary.ExtensionRefs)
	}
	webToV1 := edges[EdgeID(webNode.ID, ServiceID("app", "web-v1"))]
	if webToV1.Metadata == nil || webToV1.Metadata.RuleCount != 2 {
		t.Errorf("expected web-route -> web-v1 edge aggregated with ruleCount=2, got %+v", webToV1)
	}
	webToV2 := edges[EdgeID(webNode.ID, ServiceID("app", "web-v2"))]
	if webToV2.Metadata == nil || webToV2.Metadata.WeightPercent == nil || *webToV2.Metadata.WeightPercent != 20 {
		t.Errorf("expected web-route -> web-v2 weightPercent=20, got %+v", webToV2)
	}

	// 2. Cross-NS ReferenceGrant GRANTED
	payEdge := edges[EdgeID(RouteID("HTTPRoute", "billing", "pay-route"), ServiceID("payments", "payments-core"))]
	if payEdge.Status != "valid" || payEdge.Metadata == nil || payEdge.Metadata.ReferenceGrantStatus != "granted" {
		t.Errorf("expected valid granted cross-NS edge for pay-route, got %+v", payEdge)
	}

	// 3. Cross-NS ReferenceGrant MISSING (wrong target name in grant) + missing virtual Service
	noGrantEdge := edges[EdgeID(RouteID("HTTPRoute", "billing", "broken-route"), ServiceID("shared", "shared-auth"))]
	if noGrantEdge.Status != "error" || noGrantEdge.Metadata == nil || noGrantEdge.Metadata.ReferenceGrantStatus != "missing" {
		t.Errorf("expected error missing ReferenceGrant for broken-route -> shared-auth, got %+v", noGrantEdge)
	}
	ghostSvc := nodes[ServiceID("billing", "ghost-svc")]
	if !ghostSvc.Missing || ghostSvc.Status != "error" {
		t.Errorf("expected virtual missing Service node for ghost-svc, got %+v", ghostSvc)
	}

	// 4. 0 ready endpoints warning
	emptySvc := nodes[ServiceID("app", "empty-svc")]
	if emptySvc.Status != "warning" || emptySvc.Summary.ReadyEndpoints == nil || *emptySvc.Summary.ReadyEndpoints != 0 {
		t.Errorf("expected warning status with 0 ready endpoints for empty-svc, got %+v", emptySvc)
	}

	// 5. TLSRoute and TCPRoute linked to their Listeners
	if _, ok := edges[EdgeID(ListenerID("infra", "main-gw", "tls"), RouteID("TLSRoute", "app", "vault-tls"))]; !ok {
		t.Error("expected Listener(tls) -> TLSRoute(vault-tls) edge")
	}
	if _, ok := edges[EdgeID(ListenerID("infra", "main-gw", "tcp"), RouteID("TCPRoute", "app", "pg-tcp"))]; !ok {
		t.Error("expected Listener(tcp) -> TCPRoute(pg-tcp) edge")
	}
}

func TestBuildStrictWatchNamespacesMarksExternalNoRBACInsteadOfMissing(t *testing.T) {
	snap := Snapshot{
		Discovery: k8s.DiscoveryInfo{
			GatewayAPIInstalled:  true,
			RBACScope:            "namespaced",
			WatchNamespaces:      []string{"team-a"},
			GatewayClassReadable: false,
			NamespacesReadable:   false,
		},
		HTTPRoutes: []*unstructured.Unstructured{
			unstr(map[string]any{
				"metadata": map[string]any{"name": "r1", "namespace": "team-a"},
				"spec": map[string]any{
					"parentRefs": []any{map[string]any{"name": "shared-gw", "namespace": "infra-gw"}},
					"rules": []any{
						map[string]any{
							"backendRefs": []any{
								map[string]any{"name": "ext-svc", "namespace": "shared-services", "port": int64(80)},
							},
						},
					},
				},
			}),
		},
	}

	g := Build(snap, FilterOptions{})
	nodes := indexNodes(g)

	extGW := nodes[GatewayID("infra-gw", "shared-gw")]
	if !extGW.ExternalNoRBAC || extGW.Missing {
		t.Errorf("expected Gateway in unwatched namespace to be ExternalNoRBAC=true, Missing=false; got %+v", extGW)
	}

	extSvc := nodes[ServiceID("shared-services", "ext-svc")]
	if !extSvc.ExternalNoRBAC || extSvc.Missing {
		t.Errorf("expected Service in unwatched namespace to be ExternalNoRBAC=true, Missing=false; got %+v", extSvc)
	}
}

func TestBuildFiltersOnlyProblemsAndDeterminism(t *testing.T) {
	snap1 := baseClusterSnapshot()
	snap2 := baseClusterSnapshot()
	// Reverse slices in snap2 to guarantee input order independence (critical for HA replicas).
	for i, j := 0, len(snap2.HTTPRoutes)-1; i < j; i, j = i+1, j-1 {
		snap2.HTTPRoutes[i], snap2.HTTPRoutes[j] = snap2.HTTPRoutes[j], snap2.HTTPRoutes[i]
	}
	for i, j := 0, len(snap2.Services)-1; i < j; i, j = i+1, j-1 {
		snap2.Services[i], snap2.Services[j] = snap2.Services[j], snap2.Services[i]
	}

	b1, _ := json.Marshal(Build(snap1, FilterOptions{}))
	b2, _ := json.Marshal(Build(snap2, FilterOptions{}))
	if string(b1) != string(b2) {
		t.Fatalf("topology output is NOT deterministic across shuffled input slices")
	}

	// OnlyProblems filter hides healthy pay-route while preserving broken-route chain.
	prob := Build(snap1, FilterOptions{OnlyProblems: true})
	pNodes := indexNodes(prob)
	if _, ok := pNodes[RouteID("HTTPRoute", "billing", "broken-route")]; !ok {
		t.Error("OnlyProblems should keep broken-route")
	}
	if _, ok := pNodes[GatewayClassID("cilium")]; !ok {
		t.Error("OnlyProblems should preserve upstream GatewayClass chain for broken-route")
	}
	if _, ok := pNodes[RouteID("HTTPRoute", "billing", "pay-route")]; ok {
		t.Error("OnlyProblems should exclude healthy pay-route")
	}
}

func BenchmarkBuild300Routes500Nodes(b *testing.B) {
	snap := baseClusterSnapshot()
	snap.HTTPRoutes = make([]*unstructured.Unstructured, 0, 300)
	snap.Services = make([]*unstructured.Unstructured, 0, 200)
	for i := 0; i < 200; i++ {
		name := fmt.Sprintf("svc-%03d", i)
		snap.Services = append(snap.Services, unstr(map[string]any{
			"metadata": map[string]any{"name": name, "namespace": "app"},
			"spec":     map[string]any{"ports": []any{map[string]any{"port": int64(8080)}}},
		}))
		snap.EndpointCounts["app/"+name] = k8s.EndpointCounts{Ready: 2}
	}
	for i := 0; i < 300; i++ {
		svcA := fmt.Sprintf("svc-%03d", i%200)
		svcB := fmt.Sprintf("svc-%03d", (i+1)%200)
		snap.HTTPRoutes = append(snap.HTTPRoutes, unstr(map[string]any{
			"metadata": map[string]any{"name": fmt.Sprintf("route-%03d", i), "namespace": "app"},
			"spec": map[string]any{
				"parentRefs": []any{map[string]any{"name": "main-gw", "namespace": "infra", "sectionName": "http"}},
				"hostnames":  []any{fmt.Sprintf("app-%03d.kugada.local", i)},
				"rules": []any{
					map[string]any{
						"matches": []any{map[string]any{"path": map[string]any{"value": "/v1"}}},
						"backendRefs": []any{
							map[string]any{"name": svcA, "port": int64(8080), "weight": int64(80)},
							map[string]any{"name": svcB, "port": int64(8080), "weight": int64(20)},
						},
					},
				},
			},
		}))
	}

	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		g := Build(snap, FilterOptions{})
		if g.Stats.TotalRoutes < 300 || g.Stats.TotalNodes < 500 {
			b.Fatalf("unexpected benchmark graph size: %+v", g.Stats)
		}
	}
}
