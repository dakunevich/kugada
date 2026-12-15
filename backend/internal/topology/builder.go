// Package topology builds the deterministic 5-tier Kubernetes Gateway API routing graph.
package topology

import (
	"fmt"
	"math"
	"sort"
	"strings"

	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/labels"

	"github.com/dakunevich/kugada/backend/internal/k8s"
)

// ConditionSummary matches #/components/schemas/ConditionSummary in api/openapi.yaml.
type ConditionSummary struct {
	Type    string `json:"type"`
	Status  string `json:"status"`
	Reason  string `json:"reason,omitempty"`
	Message string `json:"message,omitempty"`
}

// ExtensionRefSummary matches #/components/schemas/ExtensionRefSummary.
type ExtensionRefSummary struct {
	Group string `json:"group"`
	Kind  string `json:"kind"`
	Name  string `json:"name"`
}

// NodeSummary holds entity-specific display metadata for TopologyNode.
type NodeSummary struct {
	ControllerName string                `json:"controllerName,omitempty"`
	Addresses      []string              `json:"addresses,omitempty"`
	Protocol       string                `json:"protocol,omitempty"`
	Port           int                   `json:"port,omitempty"`
	Hostname       string                `json:"hostname,omitempty"`
	Hostnames      []string              `json:"hostnames,omitempty"`
	AttachedRoutes *int                  `json:"attachedRoutes,omitempty"`
	ExtensionRefs  []ExtensionRefSummary `json:"extensionRefs,omitempty"`
	ReadyEndpoints *int                  `json:"readyEndpoints,omitempty"`
	TotalEndpoints *int                  `json:"totalEndpoints,omitempty"`
	Conditions     []ConditionSummary    `json:"conditions,omitempty"`
}

// Node matches #/components/schemas/TopologyNode in api/openapi.yaml.
type Node struct {
	ID             string      `json:"id"`
	Kind           string      `json:"kind"`
	Name           string      `json:"name"`
	Namespace      string      `json:"namespace,omitempty"`
	Status         string      `json:"status"` // healthy, warning, error, unknown
	Missing        bool        `json:"missing,omitempty"`
	ExternalNoRBAC bool        `json:"externalNoRbac,omitempty"`
	Summary        NodeSummary `json:"summary"`
	IssueIDs       []string    `json:"issueIds"`
}

// RefGrantRef identifies a matching ReferenceGrant.
type RefGrantRef struct {
	Namespace string `json:"namespace"`
	Name      string `json:"name"`
}

// EdgeMetadata holds routing and ReferenceGrant details on a TopologyEdge.
type EdgeMetadata struct {
	RuleCount            int          `json:"ruleCount,omitempty"`
	Weight               *int         `json:"weight,omitempty"`
	WeightPercent        *float64     `json:"weightPercent,omitempty"`
	CrossNamespace       bool         `json:"crossNamespace,omitempty"`
	ReferenceGrantStatus string       `json:"referenceGrantStatus,omitempty"` // granted, missing, not_required
	ReferenceGrantRef    *RefGrantRef `json:"referenceGrantRef,omitempty"`
	Reason               string       `json:"reason,omitempty"`
}

// Edge matches #/components/schemas/TopologyEdge in api/openapi.yaml.
type Edge struct {
	ID       string        `json:"id"`
	Source   string        `json:"source"`
	Target   string        `json:"target"`
	Status   string        `json:"status"` // valid, warning, error
	Label    string        `json:"label,omitempty"`
	Metadata *EdgeMetadata `json:"metadata,omitempty"`
}

// Stats matches TopologyResponse.stats.
type Stats struct {
	TotalRoutes  int `json:"totalRoutes"`
	TotalNodes   int `json:"totalNodes"`
	TotalEdges   int `json:"totalEdges"`
	ProblemNodes int `json:"problemNodes"`
}

// Graph matches #/components/schemas/TopologyResponse.
type Graph struct {
	Nodes []Node `json:"nodes"`
	Edges []Edge `json:"edges"`
	Stats Stats  `json:"stats"`
}

// FilterOptions specifies optional query filters for GET /api/v1/topology.
type FilterOptions struct {
	Namespace    string
	GatewayClass string
	Gateway      string // "name" or "namespace/name"
	OnlyProblems bool
	Search       string
	FocusNodeID  string // if set, extracts only the connected subgraph for this node (Detail Relations tab)
}

// Snapshot supplies all cached cluster objects needed for deterministic topology computation.
type Snapshot struct {
	Discovery       k8s.DiscoveryInfo
	GatewayClasses  []*unstructured.Unstructured
	Gateways        []*unstructured.Unstructured
	HTTPRoutes      []*unstructured.Unstructured
	GRPCRoutes      []*unstructured.Unstructured
	TLSRoutes       []*unstructured.Unstructured
	TCPRoutes       []*unstructured.Unstructured
	ReferenceGrants []*unstructured.Unstructured
	Services        []*unstructured.Unstructured
	Namespaces      []*unstructured.Unstructured
	EndpointCounts  map[string]k8s.EndpointCounts // "ns/serviceName" -> counts
}

// StoreReader is the minimal subset of k8s.Store required to build a Snapshot.
type StoreReader interface {
	Discovery() k8s.DiscoveryInfo
	List(plural, namespace string) ([]*unstructured.Unstructured, error)
	EndpointCounts(namespace, serviceName string) (k8s.EndpointCounts, bool)
}

// SnapshotFromStore reads a consistent in-memory Snapshot from a StoreReader.
func SnapshotFromStore(store StoreReader) (Snapshot, error) {
	snap := Snapshot{
		Discovery:      store.Discovery(),
		EndpointCounts: make(map[string]k8s.EndpointCounts),
	}

	var err error
	if snap.GatewayClasses, err = store.List("gatewayclasses", ""); err != nil {
		return snap, err
	}
	if snap.Gateways, err = store.List("gateways", ""); err != nil {
		return snap, err
	}
	if snap.HTTPRoutes, err = store.List("httproutes", ""); err != nil {
		return snap, err
	}
	if snap.GRPCRoutes, err = store.List("grpcroutes", ""); err != nil {
		return snap, err
	}
	if snap.TLSRoutes, err = store.List("tlsroutes", ""); err != nil {
		return snap, err
	}
	if snap.TCPRoutes, err = store.List("tcproutes", ""); err != nil {
		return snap, err
	}
	if snap.ReferenceGrants, err = store.List("referencegrants", ""); err != nil {
		return snap, err
	}
	if snap.Services, err = store.List("services", ""); err != nil {
		return snap, err
	}
	if snap.Namespaces, err = store.List("namespaces", ""); err != nil {
		return snap, err
	}

	for _, svc := range snap.Services {
		key := svc.GetNamespace() + "/" + svc.GetName()
		if counts, ok := store.EndpointCounts(svc.GetNamespace(), svc.GetName()); ok {
			snap.EndpointCounts[key] = counts
		}
	}
	return snap, nil
}

// GatewayClassID returns the deterministic node ID for a GatewayClass.
func GatewayClassID(name string) string { return "GatewayClass/" + name }

// GatewayID returns the deterministic node ID for a Gateway.
func GatewayID(ns, name string) string { return "Gateway/" + ns + "/" + name }

// ListenerID returns the deterministic node ID for a Gateway listener.
func ListenerID(gwNS, gwName, listenerName string) string {
	return "Listener/" + gwNS + "/" + gwName + "/" + listenerName
}

// RouteID returns the deterministic node ID for a route resource.
func RouteID(kind, ns, name string) string { return kind + "/" + ns + "/" + name }

// ServiceID returns the deterministic node ID for a Kubernetes Service.
func ServiceID(ns, name string) string { return "Service/" + ns + "/" + name }

// EdgeID returns the deterministic ID for a directed graph edge.
func EdgeID(src, dst string) string { return "edge:" + src + "->" + dst }

// Build computes the deterministic 5-level routing topology graph and applies FilterOptions.
func Build(snap Snapshot, filter FilterOptions) Graph {
	b := newBuilder(snap)
	b.buildAll()
	full := b.finalize()
	return applyFilter(full, filter)
}

type parsedListener struct {
	name            string
	protocol        string
	port            int
	hostname        string
	allowedFrom     string // Same, All, Selector
	allowedSelector map[string]string
	attachedRoutes  int
	conditions      []ConditionSummary
	status          string
}

type parsedGateway struct {
	obj       *unstructured.Unstructured
	className string
	listeners []parsedListener
}

type parsedRefGrant struct {
	namespace string
	name      string
	from      []refGrantFrom
	to        []refGrantTo
}

type refGrantFrom struct {
	group     string
	kind      string
	namespace string
}

type refGrantTo struct {
	group string
	kind  string
	name  string
}

type builder struct {
	snap          Snapshot
	watchNSSet    map[string]struct{}
	nsLabels      map[string]map[string]string
	gcByName      map[string]*unstructured.Unstructured
	gwByKey       map[string]*parsedGateway
	svcByKey      map[string]*unstructured.Unstructured
	svcPortsByKey map[string]map[int]struct{}
	grantsByNS    map[string][]parsedRefGrant

	nodes map[string]Node
	edges map[string]Edge
}

func newBuilder(snap Snapshot) *builder {
	b := &builder{
		snap:          snap,
		watchNSSet:    make(map[string]struct{}, len(snap.Discovery.WatchNamespaces)),
		nsLabels:      make(map[string]map[string]string, len(snap.Namespaces)),
		gcByName:      make(map[string]*unstructured.Unstructured, len(snap.GatewayClasses)),
		gwByKey:       make(map[string]*parsedGateway, len(snap.Gateways)),
		svcByKey:      make(map[string]*unstructured.Unstructured, len(snap.Services)),
		svcPortsByKey: make(map[string]map[int]struct{}, len(snap.Services)),
		grantsByNS:    make(map[string][]parsedRefGrant),
		nodes:         make(map[string]Node),
		edges:         make(map[string]Edge),
	}

	for _, ns := range snap.Discovery.WatchNamespaces {
		b.watchNSSet[ns] = struct{}{}
	}
	for _, nsObj := range snap.Namespaces {
		b.nsLabels[nsObj.GetName()] = nsObj.GetLabels()
	}
	for _, gc := range snap.GatewayClasses {
		b.gcByName[gc.GetName()] = gc
	}
	for _, svc := range snap.Services {
		key := svc.GetNamespace() + "/" + svc.GetName()
		b.svcByKey[key] = svc
		b.svcPortsByKey[key] = extractServicePorts(svc)
	}
	for _, rg := range snap.ReferenceGrants {
		parsed := parseReferenceGrant(rg)
		b.grantsByNS[parsed.namespace] = append(b.grantsByNS[parsed.namespace], parsed)
	}
	// Deterministic grant lookup order per namespace.
	for ns := range b.grantsByNS {
		sort.Slice(b.grantsByNS[ns], func(i, j int) bool {
			return b.grantsByNS[ns][i].name < b.grantsByNS[ns][j].name
		})
	}
	return b
}

func (b *builder) isOutsideWatchedNamespaces(ns string) bool {
	if ns == "" || len(b.watchNSSet) == 0 {
		return false
	}
	_, ok := b.watchNSSet[ns]
	return !ok
}

func (b *builder) buildAll() {
	// 1. GatewayClasses
	for _, gc := range b.snap.GatewayClasses {
		b.addGatewayClassNode(gc)
	}

	// 2. Gateways + Listeners + GatewayClass -> Gateway -> Listener edges
	for _, gw := range b.snap.Gateways {
		b.addGatewayAndListeners(gw)
	}

	// 3. Routes (HTTP, gRPC, TLS, TCP) -> parent Listeners + backend Services
	routeGroups := []struct {
		kind  string
		items []*unstructured.Unstructured
	}{
		{"HTTPRoute", b.snap.HTTPRoutes},
		{"GRPCRoute", b.snap.GRPCRoutes},
		{"TLSRoute", b.snap.TLSRoutes},
		{"TCPRoute", b.snap.TCPRoutes},
	}
	for _, grp := range routeGroups {
		for _, r := range grp.items {
			b.addRoute(grp.kind, r)
		}
	}
}

func (b *builder) addGatewayClassNode(gc *unstructured.Unstructured) {
	cn, _, _ := unstructured.NestedString(gc.Object, "spec", "controllerName")
	conds := extractConditions(gc.Object, "status", "conditions")
	status := healthFromConditions(conds, []string{"Accepted"})

	id := GatewayClassID(gc.GetName())
	b.nodes[id] = Node{
		ID:     id,
		Kind:   "GatewayClass",
		Name:   gc.GetName(),
		Status: status,
		Summary: NodeSummary{
			ControllerName: cn,
			Conditions:     conds,
		},
		IssueIDs: []string{},
	}
}

func (b *builder) addGatewayAndListeners(gw *unstructured.Unstructured) {
	ns := gw.GetNamespace()
	name := gw.GetName()
	gwID := GatewayID(ns, name)
	className, _, _ := unstructured.NestedString(gw.Object, "spec", "gatewayClassName")
	conds := extractConditions(gw.Object, "status", "conditions")
	addrs := extractGatewayAddresses(gw.Object)
	gwStatus := healthFromConditions(conds, []string{"Accepted", "Programmed"})

	listeners := b.parseGatewayListeners(gw)
	// Elevate Gateway health if any listener has an error while Gateway status was healthy/unknown.
	for _, l := range listeners {
		if l.status == "error" && gwStatus == "healthy" {
			gwStatus = "warning"
		}
	}

	b.gwByKey[ns+"/"+name] = &parsedGateway{
		obj:       gw,
		className: className,
		listeners: listeners,
	}

	b.nodes[gwID] = Node{
		ID:        gwID,
		Kind:      "Gateway",
		Name:      name,
		Namespace: ns,
		Status:    gwStatus,
		Summary: NodeSummary{
			Addresses:  addrs,
			Conditions: conds,
		},
		IssueIDs: []string{},
	}

	// Edge: GatewayClass -> Gateway
	if className != "" {
		gcID := GatewayClassID(className)
		edgeStatus := "valid"
		var reason string
		if _, exists := b.gcByName[className]; !exists {
			if !b.snap.Discovery.GatewayClassReadable {
				b.ensureExternalNode(gcID, "GatewayClass", "", className)
			} else {
				b.ensureMissingNode(gcID, "GatewayClass", "", className)
				edgeStatus = "error"
				reason = "GatewayClassNotFound"
			}
		} else if gwStatus == "error" {
			edgeStatus = "error"
		}
		b.putEdge(Edge{
			ID:     EdgeID(gcID, gwID),
			Source: gcID,
			Target: gwID,
			Status: edgeStatus,
			Metadata: &EdgeMetadata{
				Reason: reason,
			},
		})
	}

	// Nodes & Edges: Gateway -> Listener
	for _, l := range listeners {
		lID := ListenerID(ns, name, l.name)
		attached := l.attachedRoutes
		b.nodes[lID] = Node{
			ID:        lID,
			Kind:      "Listener",
			Name:      l.name,
			Namespace: ns,
			Status:    l.status,
			Summary: NodeSummary{
				Protocol:       l.protocol,
				Port:           l.port,
				Hostname:       l.hostname,
				AttachedRoutes: &attached,
				Conditions:     l.conditions,
			},
			IssueIDs: []string{},
		}
		edgeStatus := "valid"
		switch l.status {
		case "error":
			edgeStatus = "error"
		case "warning":
			edgeStatus = "warning"
		}
		b.putEdge(Edge{
			ID:     EdgeID(gwID, lID),
			Source: gwID,
			Target: lID,
			Status: edgeStatus,
			Label:  fmt.Sprintf("%s:%d", l.protocol, l.port),
		})
	}
}

func (b *builder) parseGatewayListeners(gw *unstructured.Unstructured) []parsedListener {
	specListeners, _, _ := unstructured.NestedSlice(gw.Object, "spec", "listeners")
	statusListeners, _, _ := unstructured.NestedSlice(gw.Object, "status", "listeners")

	statusByName := make(map[string]map[string]any, len(statusListeners))
	for _, raw := range statusListeners {
		if m, ok := raw.(map[string]any); ok {
			if n, _ := m["name"].(string); n != "" {
				statusByName[n] = m
			}
		}
	}

	gwNS := gw.GetNamespace()
	out := make([]parsedListener, 0, len(specListeners))
	for _, raw := range specListeners {
		m, ok := raw.(map[string]any)
		if !ok {
			continue
		}
		name, _ := m["name"].(string)
		protocol, _ := m["protocol"].(string)
		port := nestedInt(m, "port")
		hostname, _ := m["hostname"].(string)

		allowedFrom := "Same"
		var allowedSel map[string]string
		if ar, ok := m["allowedRoutes"].(map[string]any); ok {
			if nsMap, ok := ar["namespaces"].(map[string]any); ok {
				if from, ok := nsMap["from"].(string); ok && from != "" {
					allowedFrom = from
				}
				if sel, ok := nsMap["selector"].(map[string]any); ok {
					if ml, ok := sel["matchLabels"].(map[string]any); ok {
						allowedSel = make(map[string]string, len(ml))
						for k, v := range ml {
							if vs, ok := v.(string); ok {
								allowedSel[k] = vs
							}
						}
					}
				}
			}
		}

		// Hybrid check: check cross-NS TLS certificateRefs against ReferenceGrant too.
		certGrantMissing := false
		if tlsMap, ok := m["tls"].(map[string]any); ok {
			if certRefs, ok := tlsMap["certificateRefs"].([]any); ok {
				for _, crRaw := range certRefs {
					cr, ok := crRaw.(map[string]any)
					if !ok {
						continue
					}
					certNS, _ := cr["namespace"].(string)
					certName, _ := cr["name"].(string)
					if certNS != "" && certNS != gwNS {
						if _, granted := b.findReferenceGrant(k8s.GatewayAPIGroup, "Gateway", gwNS, "", "Secret", certNS, certName); !granted {
							certGrantMissing = true
						}
					}
				}
			}
		}

		var conds []ConditionSummary
		attached := 0
		if st, ok := statusByName[name]; ok {
			attached = nestedInt(st, "attachedRoutes")
			conds = extractConditions(st, "conditions")
		}

		status := listenerHealth(conds)
		if certGrantMissing {
			status = "error"
		}

		out = append(out, parsedListener{
			name:            name,
			protocol:        protocol,
			port:            port,
			hostname:        hostname,
			allowedFrom:     allowedFrom,
			allowedSelector: allowedSel,
			attachedRoutes:  attached,
			conditions:      conds,
			status:          status,
		})
	}
	return out
}

func (b *builder) addRoute(kind string, route *unstructured.Unstructured) {
	ns := route.GetNamespace()
	name := route.GetName()
	rID := RouteID(kind, ns, name)

	hostnames, _, _ := unstructured.NestedStringSlice(route.Object, "spec", "hostnames")
	extRefs := extractExtensionRefs(route.Object)
	parentStatuses := extractRouteParentStatuses(route.Object, ns)

	routeStatus := routeHealthFromParentStatuses(parentStatuses)
	hasErrorEdge := false
	hasWarnEdge := false

	// 1. ParentRefs -> Listener / Gateway edges
	parentRefs, _, _ := unstructured.NestedSlice(route.Object, "spec", "parentRefs")
	for _, rawPR := range parentRefs {
		pr, ok := rawPR.(map[string]any)
		if !ok {
			continue
		}
		prName, _ := pr["name"].(string)
		if prName == "" {
			continue
		}
		prNS, _ := pr["namespace"].(string)
		if prNS == "" {
			prNS = ns
		}
		sectionName, _ := pr["sectionName"].(string)
		prPort := nestedInt(pr, "port")
		prKey := parentRefKey(prNS, prName, sectionName, prPort)
		pStatus, hasParentStatus := findParentStatus(parentStatuses, prKey, prNS, prName, sectionName)

		gwKey := prNS + "/" + prName
		gwID := GatewayID(prNS, prName)
		gw, exists := b.gwByKey[gwKey]
		if !exists {
			if b.isOutsideWatchedNamespaces(prNS) {
				b.ensureExternalNode(gwID, "Gateway", prNS, prName)
				b.putEdge(Edge{
					ID:     EdgeID(gwID, rID),
					Source: gwID,
					Target: rID,
					Status: "valid",
					Metadata: &EdgeMetadata{
						CrossNamespace: prNS != ns,
						Reason:         "ExternalNoRBAC",
					},
				})
			} else {
				b.ensureMissingNode(gwID, "Gateway", prNS, prName)
				hasErrorEdge = true
				b.putEdge(Edge{
					ID:     EdgeID(gwID, rID),
					Source: gwID,
					Target: rID,
					Status: "error",
					Label:  "ParentMissing",
					Metadata: &EdgeMetadata{
						CrossNamespace: prNS != ns,
						Reason:         "ParentGatewayNotFound",
					},
				})
			}
			continue
		}

		matchedListeners, rejectReason := b.matchRouteToListeners(gw, kind, ns, hostnames, sectionName, prPort)
		if len(matchedListeners) == 0 {
			hasErrorEdge = true
			reason := rejectReason
			if hasParentStatus && pStatus.acceptedReason != "" {
				reason = pStatus.acceptedReason
			}
			b.putEdge(Edge{
				ID:     EdgeID(gwID, rID),
				Source: gwID,
				Target: rID,
				Status: "error",
				Label:  reason,
				Metadata: &EdgeMetadata{
					CrossNamespace: prNS != ns,
					Reason:         reason,
				},
			})
			continue
		}

		for _, l := range matchedListeners {
			lID := ListenerID(prNS, prName, l.name)
			edgeStatus := "valid"
			reason := ""
			label := firstMatchingHostname(l.hostname, hostnames)

			// Hybrid reconciliation: controller status is authoritative when present.
			if hasParentStatus {
				if pStatus.accepted == "False" {
					edgeStatus = "error"
					reason = pStatus.acceptedReason
					if reason != "" {
						label = reason
					}
					hasErrorEdge = true
				} else if pStatus.resolvedRefs == "False" {
					edgeStatus = "warning"
					reason = pStatus.resolvedReason
					hasWarnEdge = true
				}
			}

			b.putEdge(Edge{
				ID:     EdgeID(lID, rID),
				Source: lID,
				Target: rID,
				Status: edgeStatus,
				Label:  label,
				Metadata: &EdgeMetadata{
					CrossNamespace: prNS != ns,
					Reason:         reason,
				},
			})
		}
	}

	// 2. Rules -> BackendRefs -> Service edges (aggregating multiple rules targeting the same Service)
	type aggBackend struct {
		svcNS       string
		svcName     string
		ruleCount   int
		totalWeight int
		pctSum      float64
		firstPath   string
		missingPort bool
		ports       []int
	}
	aggBySvc := make(map[string]*aggBackend)
	aggOrder := make([]string, 0)

	rules, _, _ := unstructured.NestedSlice(route.Object, "spec", "rules")
	for _, rawRule := range rules {
		ruleMap, ok := rawRule.(map[string]any)
		if !ok {
			continue
		}
		rulePath := extractFirstMatchLabel(kind, ruleMap)
		backendRefs, _, _ := unstructured.NestedSlice(ruleMap, "backendRefs")
		if len(backendRefs) == 0 {
			continue
		}

		// Compute total weight within this rule (Gateway API defaults omitted weight to 1).
		ruleWeightSum := 0
		weights := make([]int, len(backendRefs))
		for i, rawBR := range backendRefs {
			br, ok := rawBR.(map[string]any)
			if !ok {
				continue
			}
			w := 1
			if _, hasW := br["weight"]; hasW {
				w = nestedInt(br, "weight")
			}
			if w < 0 {
				w = 0
			}
			weights[i] = w
			ruleWeightSum += w
		}

		seenInRule := make(map[string]struct{})
		for i, rawBR := range backendRefs {
			br, ok := rawBR.(map[string]any)
			if !ok {
				continue
			}
			brKind, _ := br["kind"].(string)
			if brKind != "" && brKind != "Service" {
				continue
			}
			brGroup, _ := br["group"].(string)
			if brGroup != "" && brGroup != "core" {
				continue
			}
			svcName, _ := br["name"].(string)
			if svcName == "" {
				continue
			}
			svcNS, _ := br["namespace"].(string)
			if svcNS == "" {
				svcNS = ns
			}
			port := nestedInt(br, "port")
			svcKey := svcNS + "/" + svcName

			agg, exists := aggBySvc[svcKey]
			if !exists {
				agg = &aggBackend{
					svcNS:     svcNS,
					svcName:   svcName,
					firstPath: rulePath,
				}
				aggBySvc[svcKey] = agg
				aggOrder = append(aggOrder, svcKey)
			}
			if _, counted := seenInRule[svcKey]; !counted {
				agg.ruleCount++
				seenInRule[svcKey] = struct{}{}
			}
			agg.totalWeight += weights[i]
			if ruleWeightSum > 0 {
				agg.pctSum += (float64(weights[i]) / float64(ruleWeightSum)) * 100.0
			}
			if port > 0 {
				agg.ports = append(agg.ports, port)
				if ports, svcExists := b.svcPortsByKey[svcKey]; svcExists && len(ports) > 0 {
					if _, portOK := ports[port]; !portOK {
						agg.missingPort = true
					}
				}
			}
		}
	}

	sort.Strings(aggOrder)
	for _, svcKey := range aggOrder {
		agg := aggBySvc[svcKey]
		svcID := ServiceID(agg.svcNS, agg.svcName)
		crossNS := agg.svcNS != ns

		edgeStatus := "valid"
		reason := ""
		grantStatus := "not_required"
		var grantRef *RefGrantRef

		// Check Service existence / RBAC scope / EndpointSlice readiness.
		svcObj, svcExists := b.svcByKey[svcKey]
		if !svcExists {
			if b.isOutsideWatchedNamespaces(agg.svcNS) {
				b.ensureExternalNode(svcID, "Service", agg.svcNS, agg.svcName)
			} else {
				b.ensureMissingNode(svcID, "Service", agg.svcNS, agg.svcName)
				edgeStatus = "error"
				reason = "BackendNotFound"
				hasErrorEdge = true
			}
		} else {
			b.ensureServiceNode(svcObj)
			if agg.missingPort {
				edgeStatus = "error"
				reason = "BackendPortNotFound"
				hasErrorEdge = true
			} else if counts, ok := b.snap.EndpointCounts[svcKey]; ok && counts.Ready == 0 {
				edgeStatus = "warning"
				reason = "NoReadyEndpoints"
				hasWarnEdge = true
			}
		}

		// Cross-namespace ReferenceGrant check.
		if crossNS {
			if rg, granted := b.findReferenceGrant(k8s.GatewayAPIGroup, kind, ns, "", "Service", agg.svcNS, agg.svcName); granted {
				grantStatus = "granted"
				grantRef = &RefGrantRef{Namespace: rg.namespace, Name: rg.name}
			} else if !b.isOutsideWatchedNamespaces(agg.svcNS) {
				grantStatus = "missing"
				edgeStatus = "error"
				reason = "RefNotPermitted"
				hasErrorEdge = true
			}
		}

		avgPct := 0.0
		if agg.ruleCount > 0 {
			avgPct = math.Round((agg.pctSum/float64(agg.ruleCount))*10) / 10
		}
		weight := agg.totalWeight
		label := formatBackendEdgeLabel(agg.ruleCount, agg.firstPath, avgPct)

		b.putEdge(Edge{
			ID:     EdgeID(rID, svcID),
			Source: rID,
			Target: svcID,
			Status: edgeStatus,
			Label:  label,
			Metadata: &EdgeMetadata{
				RuleCount:            agg.ruleCount,
				Weight:               &weight,
				WeightPercent:        &avgPct,
				CrossNamespace:       crossNS,
				ReferenceGrantStatus: grantStatus,
				ReferenceGrantRef:    grantRef,
				Reason:               reason,
			},
		})
	}

	// Reconcile overall Route node status (hybrid: status + spec errors/warnings).
	if hasErrorEdge {
		routeStatus = "error"
	} else if hasWarnEdge && routeStatus != "error" {
		routeStatus = "warning"
	}

	b.nodes[rID] = Node{
		ID:        rID,
		Kind:      kind,
		Name:      name,
		Namespace: ns,
		Status:    routeStatus,
		Summary: NodeSummary{
			Hostnames:     hostnames,
			ExtensionRefs: extRefs,
			Conditions:    flattenParentConditions(parentStatuses),
		},
		IssueIDs: []string{},
	}
}

func (b *builder) ensureServiceNode(svc *unstructured.Unstructured) {
	ns := svc.GetNamespace()
	name := svc.GetName()
	id := ServiceID(ns, name)
	if _, exists := b.nodes[id]; exists {
		return
	}

	status := "healthy"
	summary := NodeSummary{}
	if counts, ok := b.snap.EndpointCounts[ns+"/"+name]; ok {
		r := counts.Ready
		t := counts.Total()
		summary.ReadyEndpoints = &r
		summary.TotalEndpoints = &t
		if r == 0 {
			status = "warning"
		}
	}

	b.nodes[id] = Node{
		ID:        id,
		Kind:      "Service",
		Name:      name,
		Namespace: ns,
		Status:    status,
		Summary:   summary,
		IssueIDs:  []string{},
	}
}

func (b *builder) ensureMissingNode(id, kind, ns, name string) {
	if _, exists := b.nodes[id]; exists {
		return
	}
	b.nodes[id] = Node{
		ID:        id,
		Kind:      kind,
		Name:      name,
		Namespace: ns,
		Status:    "error",
		Missing:   true,
		IssueIDs:  []string{},
	}
}

func (b *builder) ensureExternalNode(id, kind, ns, name string) {
	if _, exists := b.nodes[id]; exists {
		return
	}
	b.nodes[id] = Node{
		ID:             id,
		Kind:           kind,
		Name:           name,
		Namespace:      ns,
		Status:         "unknown",
		ExternalNoRBAC: true,
		IssueIDs:       []string{},
	}
}

func (b *builder) putEdge(e Edge) {
	b.edges[e.ID] = e
}

func (b *builder) matchRouteToListeners(
	gw *parsedGateway,
	routeKind string,
	routeNS string,
	routeHostnames []string,
	sectionName string,
	port int,
) ([]parsedListener, string) {
	gwNS := gw.obj.GetNamespace()
	var matched []parsedListener
	lastReject := "NoMatchingListener"

	for _, l := range gw.listeners {
		if sectionName != "" && l.name != sectionName {
			continue
		}
		if port > 0 && l.port != port {
			continue
		}
		if !protocolCompatible(l.protocol, routeKind) {
			lastReject = "NotAllowedByListeners"
			continue
		}
		if !b.namespaceAllowed(gwNS, l, routeNS) {
			lastReject = "NotAllowedByListeners"
			continue
		}
		if routeKind != "TCPRoute" && !hostnamesIntersect(l.hostname, routeHostnames) {
			lastReject = "NoMatchingListenerHostname"
			continue
		}
		matched = append(matched, l)
	}
	return matched, lastReject
}

func (b *builder) namespaceAllowed(gwNS string, l parsedListener, routeNS string) bool {
	switch l.allowedFrom {
	case "All":
		return true
	case "Selector":
		if len(l.allowedSelector) == 0 {
			return true
		}
		nsLbls, ok := b.nsLabels[routeNS]
		if !ok {
			return false
		}
		return labels.SelectorFromSet(l.allowedSelector).Matches(labels.Set(nsLbls))
	default: // "Same"
		return gwNS == routeNS
	}
}

func (b *builder) findReferenceGrant(
	fromGroup, fromKind, fromNS string,
	toGroup, toKind, toNS, toName string,
) (parsedRefGrant, bool) {
	grants := b.grantsByNS[toNS]
	for _, rg := range grants {
		fromOK := false
		for _, f := range rg.from {
			if f.group == fromGroup && f.kind == fromKind && f.namespace == fromNS {
				fromOK = true
				break
			}
		}
		if !fromOK {
			continue
		}
		for _, t := range rg.to {
			normToGroup := t.group
			if normToGroup == "core" {
				normToGroup = ""
			}
			if normToGroup == toGroup && t.kind == toKind && (t.name == "" || t.name == toName) {
				return rg, true
			}
		}
	}
	return parsedRefGrant{}, false
}

func (b *builder) finalize() Graph {
	nodes := make([]Node, 0, len(b.nodes))
	for _, n := range b.nodes {
		nodes = append(nodes, n)
	}
	sort.Slice(nodes, func(i, j int) bool {
		return nodes[i].ID < nodes[j].ID
	})

	edges := make([]Edge, 0, len(b.edges))
	for _, e := range b.edges {
		edges = append(edges, e)
	}
	sort.Slice(edges, func(i, j int) bool {
		return edges[i].ID < edges[j].ID
	})

	return Graph{
		Nodes: nodes,
		Edges: edges,
		Stats: computeStats(nodes, edges),
	}
}

func computeStats(nodes []Node, edges []Edge) Stats {
	stats := Stats{
		TotalNodes: len(nodes),
		TotalEdges: len(edges),
	}
	for _, n := range nodes {
		switch n.Kind {
		case "HTTPRoute", "GRPCRoute", "TLSRoute", "TCPRoute":
			stats.TotalRoutes++
		}
		if n.Status == "error" || n.Status == "warning" || n.Missing {
			stats.ProblemNodes++
		}
	}
	return stats
}

// applyFilter preserves complete connected upstream+downstream routing chains for matched nodes.
func applyFilter(g Graph, f FilterOptions) Graph {
	if f.Namespace == "" && f.GatewayClass == "" && f.Gateway == "" && !f.OnlyProblems && f.Search == "" && f.FocusNodeID == "" {
		return g
	}

	nodeByID := make(map[string]Node, len(g.Nodes))
	for _, n := range g.Nodes {
		nodeByID[n.ID] = n
	}

	// Build directional adjacency maps for upstream (parents) and downstream (children) traversal.
	parents := make(map[string][]string)
	children := make(map[string][]string)
	for _, e := range g.Edges {
		children[e.Source] = append(children[e.Source], e.Target)
		parents[e.Target] = append(parents[e.Target], e.Source)
	}

	// FocusNodeID mode (Detail page Relations tab): keep entire upstream+downstream chain of that node.
	if f.FocusNodeID != "" {
		if _, ok := nodeByID[f.FocusNodeID]; !ok {
			return Graph{Nodes: []Node{}, Edges: []Edge{}}
		}
		keep := expandChain([]string{f.FocusNodeID}, parents, children)
		return sliceGraph(g, keep)
	}

	// Collect seed nodes matching all active filter predicates.
	// Note: each active criterion narrows the set of matching chains via intersection.
	var allowedSet map[string]struct{}

	intersect := func(seeds []string) {
		chain := expandChain(seeds, parents, children)
		if allowedSet == nil {
			allowedSet = chain
			return
		}
		for id := range allowedSet {
			if _, ok := chain[id]; !ok {
				delete(allowedSet, id)
			}
		}
	}

	if f.GatewayClass != "" {
		intersect([]string{GatewayClassID(f.GatewayClass)})
	}

	if f.Gateway != "" {
		var seeds []string
		for _, n := range g.Nodes {
			if n.Kind != "Gateway" {
				continue
			}
			full := n.Namespace + "/" + n.Name
			if n.Name == f.Gateway || full == f.Gateway || n.ID == f.Gateway {
				seeds = append(seeds, n.ID)
			}
		}
		intersect(seeds)
	}

	if f.Namespace != "" {
		var seeds []string
		for _, n := range g.Nodes {
			if n.Namespace == f.Namespace {
				seeds = append(seeds, n.ID)
			}
		}
		intersect(seeds)
	}

	if f.Search != "" {
		q := strings.ToLower(strings.TrimSpace(f.Search))
		var seeds []string
		for _, n := range g.Nodes {
			if nodeMatchesSearch(n, q) {
				seeds = append(seeds, n.ID)
			}
		}
		for _, e := range g.Edges {
			if strings.Contains(strings.ToLower(e.Label), q) {
				seeds = append(seeds, e.Source, e.Target)
			}
		}
		intersect(seeds)
	}

	if f.OnlyProblems {
		var seeds []string
		for _, n := range g.Nodes {
			if n.Status == "error" || n.Status == "warning" || n.Missing {
				seeds = append(seeds, n.ID)
			}
		}
		for _, e := range g.Edges {
			if e.Status == "error" || e.Status == "warning" {
				seeds = append(seeds, e.Source, e.Target)
			}
		}
		intersect(seeds)
	}

	return sliceGraph(g, allowedSet)
}

func expandChain(seeds []string, parents, children map[string][]string) map[string]struct{} {
	keep := make(map[string]struct{}, len(seeds)*4)
	walk := func(start []string, adj map[string][]string) {
		queue := append([]string(nil), start...)
		visited := make(map[string]struct{}, len(start))
		for _, s := range start {
			visited[s] = struct{}{}
			keep[s] = struct{}{}
		}
		for len(queue) > 0 {
			curr := queue[0]
			queue = queue[1:]
			for _, next := range adj[curr] {
				if _, seen := visited[next]; !seen {
					visited[next] = struct{}{}
					keep[next] = struct{}{}
					queue = append(queue, next)
				}
			}
		}
	}
	walk(seeds, parents)
	walk(seeds, children)
	return keep
}

func sliceGraph(g Graph, keep map[string]struct{}) Graph {
	nodes := make([]Node, 0, len(keep))
	for _, n := range g.Nodes {
		if _, ok := keep[n.ID]; ok {
			nodes = append(nodes, n)
		}
	}
	edges := make([]Edge, 0)
	for _, e := range g.Edges {
		if _, sOK := keep[e.Source]; sOK {
			if _, tOK := keep[e.Target]; tOK {
				edges = append(edges, e)
			}
		}
	}
	return Graph{
		Nodes: nodes,
		Edges: edges,
		Stats: computeStats(nodes, edges),
	}
}

func nodeMatchesSearch(n Node, q string) bool {
	if strings.Contains(strings.ToLower(n.Name), q) ||
		strings.Contains(strings.ToLower(n.Namespace), q) ||
		strings.Contains(strings.ToLower(n.Kind), q) ||
		strings.Contains(strings.ToLower(n.Summary.ControllerName), q) ||
		strings.Contains(strings.ToLower(n.Summary.Hostname), q) {
		return true
	}
	for _, h := range n.Summary.Hostnames {
		if strings.Contains(strings.ToLower(h), q) {
			return true
		}
	}
	for _, a := range n.Summary.Addresses {
		if strings.Contains(strings.ToLower(a), q) {
			return true
		}
	}
	return false
}

// --- Pure helpers ---

func protocolCompatible(listenerProtocol, routeKind string) bool {
	p := strings.ToUpper(listenerProtocol)
	switch routeKind {
	case "HTTPRoute", "GRPCRoute":
		return p == "HTTP" || p == "HTTPS"
	case "TLSRoute":
		return p == "TLS"
	case "TCPRoute":
		return p == "TCP"
	default:
		return false
	}
}

func hostnamesIntersect(listenerHost string, routeHosts []string) bool {
	if listenerHost == "" || len(routeHosts) == 0 {
		return true
	}
	for _, rh := range routeHosts {
		if hostnameMatches(listenerHost, rh) || hostnameMatches(rh, listenerHost) {
			return true
		}
	}
	return false
}

func firstMatchingHostname(listenerHost string, routeHosts []string) string {
	if len(routeHosts) == 0 {
		return listenerHost
	}
	for _, rh := range routeHosts {
		if listenerHost == "" || hostnameMatches(listenerHost, rh) || hostnameMatches(rh, listenerHost) {
			return rh
		}
	}
	return routeHosts[0]
}

// hostnameMatches implements Gateway API wildcard matching (e.g. "*.example.com" matches "app.example.com").
func hostnameMatches(pattern, candidate string) bool {
	p := strings.ToLower(strings.TrimSuffix(pattern, "."))
	c := strings.ToLower(strings.TrimSuffix(candidate, "."))
	if p == "" || p == c {
		return true
	}
	if strings.HasPrefix(p, "*.") {
		suffix := p[1:] // ".example.com"
		return strings.HasSuffix(c, suffix) && len(c) > len(suffix)
	}
	return false
}

func extractConditions(obj map[string]any, fields ...string) []ConditionSummary {
	rawConds, found, _ := unstructured.NestedSlice(obj, fields...)
	if !found || len(rawConds) == 0 {
		return nil
	}
	out := make([]ConditionSummary, 0, len(rawConds))
	for _, raw := range rawConds {
		m, ok := raw.(map[string]any)
		if !ok {
			continue
		}
		t, _ := m["type"].(string)
		s, _ := m["status"].(string)
		r, _ := m["reason"].(string)
		msg, _ := m["message"].(string)
		if t == "" {
			continue
		}
		out = append(out, ConditionSummary{
			Type:    t,
			Status:  s,
			Reason:  r,
			Message: msg,
		})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Type < out[j].Type })
	return out
}

func healthFromConditions(conds []ConditionSummary, requiredTrue []string) string {
	if len(conds) == 0 {
		return "unknown"
	}
	byType := make(map[string]string, len(conds))
	for _, c := range conds {
		byType[c.Type] = c.Status
	}
	for _, req := range requiredTrue {
		if st, ok := byType[req]; ok && st != "True" {
			return "error"
		}
	}
	return "healthy"
}

func listenerHealth(conds []ConditionSummary) string {
	if len(conds) == 0 {
		return "unknown"
	}
	for _, c := range conds {
		switch c.Type {
		case "Conflicted":
			if c.Status == "True" {
				return "error"
			}
		case "Accepted", "Programmed", "ResolvedRefs":
			if c.Status != "True" {
				return "error"
			}
		}
	}
	return "healthy"
}

type routeParentStatus struct {
	key            string
	gwNS           string
	gwName         string
	sectionName    string
	accepted       string
	acceptedReason string
	resolvedRefs   string
	resolvedReason string
	conditions     []ConditionSummary
}

func parentRefKey(ns, name, section string, port int) string {
	return fmt.Sprintf("%s/%s/%s/%d", ns, name, section, port)
}

func extractRouteParentStatuses(obj map[string]any, routeNS string) []routeParentStatus {
	rawParents, found, _ := unstructured.NestedSlice(obj, "status", "parents")
	if !found || len(rawParents) == 0 {
		return nil
	}
	out := make([]routeParentStatus, 0, len(rawParents))
	for _, raw := range rawParents {
		m, ok := raw.(map[string]any)
		if !ok {
			continue
		}
		pr, _ := m["parentRef"].(map[string]any)
		gwName, _ := pr["name"].(string)
		gwNS, _ := pr["namespace"].(string)
		if gwNS == "" {
			gwNS = routeNS
		}
		sec, _ := pr["sectionName"].(string)
		port := nestedInt(pr, "port")
		conds := extractConditions(m, "conditions")

		ps := routeParentStatus{
			key:         parentRefKey(gwNS, gwName, sec, port),
			gwNS:        gwNS,
			gwName:      gwName,
			sectionName: sec,
			conditions:  conds,
		}
		for _, c := range conds {
			if c.Type == "Accepted" {
				ps.accepted = c.Status
				ps.acceptedReason = c.Reason
			}
			if c.Type == "ResolvedRefs" {
				ps.resolvedRefs = c.Status
				ps.resolvedReason = c.Reason
			}
		}
		out = append(out, ps)
	}
	return out
}

func findParentStatus(list []routeParentStatus, key, ns, name, section string) (routeParentStatus, bool) {
	for _, p := range list {
		if p.key == key {
			return p, true
		}
	}
	for _, p := range list {
		if p.gwNS == ns && p.gwName == name && (section == "" || p.sectionName == section) {
			return p, true
		}
	}
	return routeParentStatus{}, false
}

func routeHealthFromParentStatuses(list []routeParentStatus) string {
	if len(list) == 0 {
		return "unknown"
	}
	anyAccepted := false
	for _, p := range list {
		if p.accepted == "True" {
			anyAccepted = true
		}
		if p.accepted == "False" || p.resolvedRefs == "False" {
			return "error"
		}
	}
	if !anyAccepted {
		return "warning"
	}
	return "healthy"
}

func flattenParentConditions(list []routeParentStatus) []ConditionSummary {
	if len(list) == 0 {
		return nil
	}
	return list[0].conditions
}

func extractGatewayAddresses(obj map[string]any) []string {
	addrs, found, _ := unstructured.NestedSlice(obj, "status", "addresses")
	if !found || len(addrs) == 0 {
		return nil
	}
	out := make([]string, 0, len(addrs))
	for _, raw := range addrs {
		if m, ok := raw.(map[string]any); ok {
			if v, ok := m["value"].(string); ok && v != "" {
				out = append(out, v)
			}
		}
	}
	return out
}

func extractServicePorts(svc *unstructured.Unstructured) map[int]struct{} {
	ports := make(map[int]struct{})
	rawPorts, found, _ := unstructured.NestedSlice(svc.Object, "spec", "ports")
	if !found {
		return ports
	}
	for _, raw := range rawPorts {
		if m, ok := raw.(map[string]any); ok {
			if p := nestedInt(m, "port"); p > 0 {
				ports[p] = struct{}{}
			}
		}
	}
	return ports
}

func parseReferenceGrant(rg *unstructured.Unstructured) parsedRefGrant {
	out := parsedRefGrant{
		namespace: rg.GetNamespace(),
		name:      rg.GetName(),
	}
	if froms, ok, _ := unstructured.NestedSlice(rg.Object, "spec", "from"); ok {
		for _, raw := range froms {
			if m, ok := raw.(map[string]any); ok {
				g, _ := m["group"].(string)
				k, _ := m["kind"].(string)
				ns, _ := m["namespace"].(string)
				out.from = append(out.from, refGrantFrom{group: g, kind: k, namespace: ns})
			}
		}
	}
	if tos, ok, _ := unstructured.NestedSlice(rg.Object, "spec", "to"); ok {
		for _, raw := range tos {
			if m, ok := raw.(map[string]any); ok {
				g, _ := m["group"].(string)
				k, _ := m["kind"].(string)
				n, _ := m["name"].(string)
				out.to = append(out.to, refGrantTo{group: g, kind: k, name: n})
			}
		}
	}
	return out
}

func extractExtensionRefs(obj map[string]any) []ExtensionRefSummary {
	rules, found, _ := unstructured.NestedSlice(obj, "spec", "rules")
	if !found {
		return nil
	}
	seen := make(map[string]struct{})
	var out []ExtensionRefSummary
	for _, rawRule := range rules {
		rm, ok := rawRule.(map[string]any)
		if !ok {
			continue
		}
		filters, _ := rm["filters"].([]any)
		for _, rawF := range filters {
			fm, ok := rawF.(map[string]any)
			if !ok {
				continue
			}
			if t, _ := fm["type"].(string); t != "ExtensionRef" {
				continue
			}
			er, ok := fm["extensionRef"].(map[string]any)
			if !ok {
				continue
			}
			g, _ := er["group"].(string)
			k, _ := er["kind"].(string)
			n, _ := er["name"].(string)
			key := g + "/" + k + "/" + n
			if _, exists := seen[key]; !exists && n != "" {
				seen[key] = struct{}{}
				out = append(out, ExtensionRefSummary{Group: g, Kind: k, Name: n})
			}
		}
	}
	sort.Slice(out, func(i, j int) bool {
		return out[i].Group+"/"+out[i].Kind+"/"+out[i].Name < out[j].Group+"/"+out[j].Kind+"/"+out[j].Name
	})
	return out
}

func extractFirstMatchLabel(kind string, rule map[string]any) string {
	matches, _ := rule["matches"].([]any)
	if len(matches) == 0 {
		return ""
	}
	first, ok := matches[0].(map[string]any)
	if !ok {
		return ""
	}
	switch kind {
	case "HTTPRoute":
		if p, ok := first["path"].(map[string]any); ok {
			if val, _ := p["value"].(string); val != "" {
				return val
			}
		}
	case "GRPCRoute":
		if m, ok := first["method"].(map[string]any); ok {
			svc, _ := m["service"].(string)
			method, _ := m["method"].(string)
			if svc != "" && method != "" {
				return svc + "/" + method
			}
			if svc != "" {
				return svc
			}
		}
	}
	return ""
}

func formatBackendEdgeLabel(ruleCount int, firstPath string, pct float64) string {
	pctStr := fmt.Sprintf("%.0f%%", pct)
	if ruleCount > 1 {
		return fmt.Sprintf("%d rules • %s", ruleCount, pctStr)
	}
	if firstPath != "" {
		return fmt.Sprintf("%s • %s", firstPath, pctStr)
	}
	return pctStr
}

func nestedInt(m map[string]any, key string) int {
	if m == nil {
		return 0
	}
	switch v := m[key].(type) {
	case int:
		return v
	case int64:
		return int(v)
	case int32:
		return int(v)
	case float64:
		return int(v)
	default:
		return 0
	}
}
