// Package diagnostics implements Kugada's Gateway API rule engine and overview aggregator.
package diagnostics

import (
	"fmt"
	"sort"
	"strings"

	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"

	"github.com/dakunevich/kugada/backend/internal/k8s"
	"github.com/dakunevich/kugada/backend/internal/metrics"
	"github.com/dakunevich/kugada/backend/internal/topology"
)

// Rule codes matching Section 4.3 of the technical specification and frontend i18n keys.
const (
	CodeGWClassMissing         = "GW_CLASS_MISSING"
	CodeGWNotAccepted          = "GW_NOT_ACCEPTED"
	CodeGWNotProgrammed        = "GW_NOT_PROGRAMMED"
	CodeListenerConflicted     = "LISTENER_CONFLICTED"
	CodeListenerRefsUnresolved = "LISTENER_REFS_UNRESOLVED"
	CodeRouteDetached          = "ROUTE_DETACHED"
	CodeRouteParentMissing     = "ROUTE_PARENT_MISSING"
	CodeRouteBackendMissing    = "ROUTE_BACKEND_MISSING"
	CodeRouteBackendNoEndpoint = "ROUTE_BACKEND_NO_ENDPOINTS"
	CodeRefGrantMissing        = "REF_GRANT_MISSING"
	CodeRefGrantUnused         = "REF_GRANT_UNUSED"
	CodeRouteHostOverlap       = "ROUTE_HOST_OVERLAP"
)

// ResourceRef matches #/components/schemas/ResourceRef in api/openapi.yaml.
type ResourceRef struct {
	Kind      string `json:"kind"`
	Namespace string `json:"namespace,omitempty"`
	Name      string `json:"name"`
}

// SuggestedAction matches DiagnosticIssue.suggestedAction in api/openapi.yaml.
type SuggestedAction struct {
	Type        string         `json:"type"` // copy_yaml_snippet, open_resource
	YAMLSnippet string         `json:"yamlSnippet,omitempty"`
	Payload     map[string]any `json:"payload,omitempty"`
}

// Issue matches #/components/schemas/DiagnosticIssue in api/openapi.yaml.
type Issue struct {
	ID                string           `json:"id"`
	Code              string           `json:"code"`
	Severity          string           `json:"severity"` // error, warning, info
	Resource          ResourceRef      `json:"resource"`
	Params            map[string]any   `json:"params,omitempty"`
	Title             string           `json:"title"`
	Message           string           `json:"message"`
	ControllerMessage string           `json:"controllerMessage,omitempty"`
	Hint              string           `json:"hint"`
	SuggestedAction   *SuggestedAction `json:"suggestedAction,omitempty"`
}

// KindHealthSummary matches #/components/schemas/KindHealthSummary.
type KindHealthSummary struct {
	Kind    string `json:"kind"`
	Total   int    `json:"total"`
	Healthy int    `json:"healthy"`
	Warning int    `json:"warning"`
	Error   int    `json:"error"`
}

// ListenerOverviewItem matches #/components/schemas/ListenerOverviewItem.
type ListenerOverviewItem struct {
	GatewayNamespace string                      `json:"gatewayNamespace"`
	GatewayName      string                      `json:"gatewayName"`
	Addresses        []string                    `json:"addresses,omitempty"`
	Name             string                      `json:"name"`
	Protocol         string                      `json:"protocol"`
	Port             int                         `json:"port"`
	Hostname         string                      `json:"hostname,omitempty"`
	AttachedRoutes   int                         `json:"attachedRoutes"`
	Status           string                      `json:"status"`
	Conditions       []topology.ConditionSummary `json:"conditions"`
}

// IssuesBySeverity summarizes diagnostic counts by severity level.
type IssuesBySeverity struct {
	Error   int `json:"error"`
	Warning int `json:"warning"`
	Info    int `json:"info"`
}

// OverviewResponse matches #/components/schemas/OverviewResponse.
type OverviewResponse struct {
	Kinds            []KindHealthSummary    `json:"kinds"`
	Listeners        []ListenerOverviewItem `json:"listeners"`
	IssuesBySeverity IssuesBySeverity       `json:"issuesBySeverity"`
}

// FilterOptions filters GET /api/v1/diagnostics.
type FilterOptions struct {
	Severity  string
	Namespace string
	Kind      string
}

type parsedGrant struct {
	ns   string
	name string
	from []grantFrom
	to   []grantTo
}

type grantFrom struct {
	group, kind, namespace string
}

type grantTo struct {
	group, kind, name string
}

// Evaluate runs all 12 hybrid diagnostic rules deterministically on a cluster Snapshot.
func Evaluate(snap topology.Snapshot) []Issue {
	watchNS := make(map[string]struct{}, len(snap.Discovery.WatchNamespaces))
	for _, ns := range snap.Discovery.WatchNamespaces {
		watchNS[ns] = struct{}{}
	}
	isOutsideWatched := func(ns string) bool {
		if ns == "" || len(watchNS) == 0 {
			return false
		}
		_, ok := watchNS[ns]
		return !ok
	}

	gcByName := make(map[string]*unstructured.Unstructured, len(snap.GatewayClasses))
	for _, gc := range snap.GatewayClasses {
		gcByName[gc.GetName()] = gc
	}

	gwByKey := make(map[string]*unstructured.Unstructured, len(snap.Gateways))
	for _, gw := range snap.Gateways {
		gwByKey[gw.GetNamespace()+"/"+gw.GetName()] = gw
	}

	svcByKey := make(map[string]*unstructured.Unstructured, len(snap.Services))
	svcPorts := make(map[string]map[int]struct{}, len(snap.Services))
	for _, svc := range snap.Services {
		key := svc.GetNamespace() + "/" + svc.GetName()
		svcByKey[key] = svc
		svcPorts[key] = extractServicePorts(svc)
	}

	grantsByNS := make(map[string][]parsedGrant)
	allGrants := make([]parsedGrant, 0, len(snap.ReferenceGrants))
	for _, rg := range snap.ReferenceGrants {
		pg := parseGrant(rg)
		grantsByNS[pg.ns] = append(grantsByNS[pg.ns], pg)
		allGrants = append(allGrants, pg)
	}
	for ns := range grantsByNS {
		sort.Slice(grantsByNS[ns], func(i, j int) bool { return grantsByNS[ns][i].name < grantsByNS[ns][j].name })
	}

	usedGrants := make(map[string]bool) // "ns/name" -> used
	matchGrant := func(fromGroup, fromKind, fromNS, toGroup, toKind, toNS, toName string) bool {
		for _, g := range grantsByNS[toNS] {
			fromOK := false
			for _, f := range g.from {
				if f.group == fromGroup && f.kind == fromKind && f.namespace == fromNS {
					fromOK = true
					break
				}
			}
			if !fromOK {
				continue
			}
			for _, t := range g.to {
				tg := t.group
				if tg == "core" {
					tg = ""
				}
				if tg == toGroup && t.kind == toKind && (t.name == "" || t.name == toName) {
					usedGrants[g.ns+"/"+g.name] = true
					return true
				}
			}
		}
		return false
	}

	issuesByID := make(map[string]Issue)
	addIssue := func(iss Issue) {
		issuesByID[iss.ID] = iss
	}

	// --- 1. Gateway & Listener rules (Rules 1-5 + cross-NS Secret ReferenceGrant) ---
	for _, gw := range snap.Gateways {
		gwNS := gw.GetNamespace()
		gwName := gw.GetName()
		gwRef := ResourceRef{Kind: "Gateway", Namespace: gwNS, Name: gwName}
		className, _, _ := unstructured.NestedString(gw.Object, "spec", "gatewayClassName")

		// Rule 1: GW_CLASS_MISSING
		if className != "" && snap.Discovery.GatewayClassReadable {
			if _, ok := gcByName[className]; !ok {
				addIssue(Issue{
					ID:       fmt.Sprintf("%s:Gateway/%s/%s:%s", CodeGWClassMissing, gwNS, gwName, className),
					Code:     CodeGWClassMissing,
					Severity: "error",
					Resource: gwRef,
					Params:   map[string]any{"gatewayClass": className, "name": gwNS + "/" + gwName},
					Title:    fmt.Sprintf("GatewayClass %s not found", className),
					Message:  fmt.Sprintf("Gateway %s/%s references missing GatewayClass %q.", gwNS, gwName, className),
					Hint:     "Verify gatewayClassName or ensure the Gateway API controller (e.g. Cilium) is installed.",
				})
			}
		}

		// Rules 2 & 3: GW_NOT_ACCEPTED, GW_NOT_PROGRAMMED
		gwConds := extractConds(gw.Object, "status", "conditions")
		if c, ok := findCond(gwConds, "Accepted"); ok && c.Status != "True" {
			addIssue(Issue{
				ID:                fmt.Sprintf("%s:Gateway/%s/%s", CodeGWNotAccepted, gwNS, gwName),
				Code:              CodeGWNotAccepted,
				Severity:          "error",
				Resource:          gwRef,
				Params:            map[string]any{"name": gwNS + "/" + gwName, "reason": c.Reason},
				Title:             fmt.Sprintf("Gateway %s/%s is not accepted", gwNS, gwName),
				Message:           fmt.Sprintf("Gateway %s/%s has Accepted=%s (%s).", gwNS, gwName, c.Status, c.Reason),
				ControllerMessage: c.Message,
				Hint:              "Inspect Gateway spec, GatewayClass controller status, and controller logs.",
			})
		}
		if c, ok := findCond(gwConds, "Programmed"); ok && c.Status != "True" {
			addIssue(Issue{
				ID:                fmt.Sprintf("%s:Gateway/%s/%s", CodeGWNotProgrammed, gwNS, gwName),
				Code:              CodeGWNotProgrammed,
				Severity:          "error",
				Resource:          gwRef,
				Params:            map[string]any{"name": gwNS + "/" + gwName, "reason": c.Reason},
				Title:             fmt.Sprintf("Gateway %s/%s is not programmed", gwNS, gwName),
				Message:           fmt.Sprintf("Gateway %s/%s has Programmed=%s (%s).", gwNS, gwName, c.Status, c.Reason),
				ControllerMessage: c.Message,
				Hint:              "Check LoadBalancer IPAM allocation, Cilium Envoy configuration, and listener certificates.",
			})
		}

		// Rules 4 & 5: LISTENER_CONFLICTED, LISTENER_REFS_UNRESOLVED
		statusListeners, _, _ := unstructured.NestedSlice(gw.Object, "status", "listeners")
		for _, rawL := range statusListeners {
			lm, ok := rawL.(map[string]any)
			if !ok {
				continue
			}
			lName, _ := lm["name"].(string)
			lConds := extractConds(lm, "conditions")
			lLabel := fmt.Sprintf("%s/%s:%s", gwNS, gwName, lName)

			if c, ok := findCond(lConds, "Conflicted"); ok && c.Status == "True" {
				addIssue(Issue{
					ID:                fmt.Sprintf("%s:Listener/%s/%s/%s", CodeListenerConflicted, gwNS, gwName, lName),
					Code:              CodeListenerConflicted,
					Severity:          "error",
					Resource:          gwRef,
					Params:            map[string]any{"listener": lLabel, "reason": c.Reason},
					Title:             fmt.Sprintf("Listener %s has a conflict", lLabel),
					Message:           fmt.Sprintf("Listener %q on Gateway %s/%s reports Conflicted=True (%s).", lName, gwNS, gwName, c.Reason),
					ControllerMessage: c.Message,
					Hint:              "Resolve duplicate port, protocol, or hostname declarations across listeners.",
				})
			}
			if c, ok := findCond(lConds, "ResolvedRefs"); ok && c.Status != "True" {
				addIssue(Issue{
					ID:                fmt.Sprintf("%s:Listener/%s/%s/%s", CodeListenerRefsUnresolved, gwNS, gwName, lName),
					Code:              CodeListenerRefsUnresolved,
					Severity:          "error",
					Resource:          gwRef,
					Params:            map[string]any{"listener": lLabel, "reason": c.Reason},
					Title:             fmt.Sprintf("Listener %s has unresolved references", lLabel),
					Message:           fmt.Sprintf("Listener %q on Gateway %s/%s reports ResolvedRefs=%s (%s).", lName, gwNS, gwName, c.Status, c.Reason),
					ControllerMessage: c.Message,
					Hint:              "Verify that referenced TLS Secrets exist and cross-namespace references have a ReferenceGrant.",
				})
			}
		}

		// Cross-NS TLS certificateRefs ReferenceGrant check (Rule 10 for Gateway -> Secret)
		specListeners, _, _ := unstructured.NestedSlice(gw.Object, "spec", "listeners")
		for _, rawL := range specListeners {
			lm, ok := rawL.(map[string]any)
			if !ok {
				continue
			}
			tlsMap, ok := lm["tls"].(map[string]any)
			if !ok {
				continue
			}
			certRefs, _ := tlsMap["certificateRefs"].([]any)
			for _, rawCR := range certRefs {
				cr, ok := rawCR.(map[string]any)
				if !ok {
					continue
				}
				certNS, _ := cr["namespace"].(string)
				certName, _ := cr["name"].(string)
				if certNS == "" || certNS == gwNS || certName == "" || isOutsideWatched(certNS) {
					continue
				}
				if !matchGrant(k8s.GatewayAPIGroup, "Gateway", gwNS, "", "Secret", certNS, certName) {
					target := certNS + "/" + certName
					yamlSnippet := GenerateReferenceGrantYAML(k8s.GatewayAPIGroup, "Gateway", gwNS, "", "Secret", certNS, certName)
					addIssue(Issue{
						ID:       fmt.Sprintf("%s:Gateway/%s/%s->Secret/%s/%s", CodeRefGrantMissing, gwNS, gwName, certNS, certName),
						Code:     CodeRefGrantMissing,
						Severity: "error",
						Resource: gwRef,
						Params:   map[string]any{"target": "Secret/" + target, "from": gwNS + "/" + gwName, "toNamespace": certNS},
						Title:    fmt.Sprintf("Missing ReferenceGrant for Secret %s", target),
						Message:  fmt.Sprintf("Gateway %s/%s references TLS Secret %s without a matching ReferenceGrant in namespace %s.", gwNS, gwName, target, certNS),
						Hint:     fmt.Sprintf("Apply a ReferenceGrant in namespace %s allowing Gateway from %s to reference Secret %s.", certNS, gwNS, certName),
						SuggestedAction: &SuggestedAction{
							Type:        "copy_yaml_snippet",
							YAMLSnippet: yamlSnippet,
						},
					})
				}
			}
		}
	}

	// --- 2. Route rules (Rules 6-10 + collect data for Rule 12) ---
	type overlapKey struct {
		gwKey      string
		hostname   string
		pathPrefix string
	}
	overlapRoutes := make(map[overlapKey][]ResourceRef)

	routeGroups := []struct {
		kind  string
		items []*unstructured.Unstructured
	}{
		{"HTTPRoute", snap.HTTPRoutes},
		{"GRPCRoute", snap.GRPCRoutes},
		{"TLSRoute", snap.TLSRoutes},
		{"TCPRoute", snap.TCPRoutes},
	}

	for _, grp := range routeGroups {
		for _, r := range grp.items {
			rNS := r.GetNamespace()
			rName := r.GetName()
			rRef := ResourceRef{Kind: grp.kind, Namespace: rNS, Name: rName}

			parentRefs, _, _ := unstructured.NestedSlice(r.Object, "spec", "parentRefs")
			statusParents, _, _ := unstructured.NestedSlice(r.Object, "status", "parents")

			// Rule 7: ROUTE_PARENT_MISSING
			attachedGateways := make([]string, 0, len(parentRefs))
			for _, rawPR := range parentRefs {
				pr, ok := rawPR.(map[string]any)
				if !ok {
					continue
				}
				pName, _ := pr["name"].(string)
				if pName == "" {
					continue
				}
				pNS, _ := pr["namespace"].(string)
				if pNS == "" {
					pNS = rNS
				}
				gwKey := pNS + "/" + pName
				attachedGateways = append(attachedGateways, gwKey)
				if _, exists := gwByKey[gwKey]; !exists && !isOutsideWatched(pNS) {
					addIssue(Issue{
						ID:       fmt.Sprintf("%s:%s/%s/%s->Gateway/%s", CodeRouteParentMissing, grp.kind, rNS, rName, gwKey),
						Code:     CodeRouteParentMissing,
						Severity: "error",
						Resource: rRef,
						Params:   map[string]any{"parent": gwKey, "name": rNS + "/" + rName},
						Title:    fmt.Sprintf("Parent Gateway %s not found", gwKey),
						Message:  fmt.Sprintf("%s %s/%s references missing parent Gateway %s.", grp.kind, rNS, rName, gwKey),
						Hint:     "Fix spec.parentRefs name/namespace or create the target Gateway.",
					})
				}
			}

			// Rule 6: ROUTE_DETACHED
			acceptedAny := false
			var detachedMsg, detachedReason string
			for _, rawSP := range statusParents {
				sp, ok := rawSP.(map[string]any)
				if !ok {
					continue
				}
				pConds := extractConds(sp, "conditions")
				if c, ok := findCond(pConds, "Accepted"); ok {
					if c.Status == "True" {
						acceptedAny = true
					} else if detachedMsg == "" {
						detachedMsg = c.Message
						detachedReason = c.Reason
					}
				}
			}
			if len(parentRefs) == 0 || (len(statusParents) > 0 && !acceptedAny) {
				addIssue(Issue{
					ID:                fmt.Sprintf("%s:%s/%s/%s", CodeRouteDetached, grp.kind, rNS, rName),
					Code:              CodeRouteDetached,
					Severity:          "warning",
					Resource:          rRef,
					Params:            map[string]any{"name": rNS + "/" + rName, "reason": detachedReason},
					Title:             fmt.Sprintf("%s %s/%s is detached", grp.kind, rNS, rName),
					Message:           fmt.Sprintf("%s %s/%s has no parent Gateway listener with Accepted=True.", grp.kind, rNS, rName),
					ControllerMessage: detachedMsg,
					Hint:              "Check spec.parentRefs, sectionName, hostnames, and Gateway listener allowedRoutes.",
				})
			}

			// Rules 8, 9, 10: backendRefs checks
			rules, _, _ := unstructured.NestedSlice(r.Object, "spec", "rules")
			for _, rawRule := range rules {
				rm, ok := rawRule.(map[string]any)
				if !ok {
					continue
				}
				backendRefs, _, _ := unstructured.NestedSlice(rm, "backendRefs")
				for _, rawBR := range backendRefs {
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
						svcNS = rNS
					}
					port := nestedInt(br, "port")
					svcKey := svcNS + "/" + svcName

					// Rule 8: ROUTE_BACKEND_MISSING (missing Service or missing port)
					if !isOutsideWatched(svcNS) {
						_, svcExists := svcByKey[svcKey]
						missingPort := false
						if svcExists && port > 0 && len(svcPorts[svcKey]) > 0 {
							if _, ok := svcPorts[svcKey][port]; !ok {
								missingPort = true
							}
						}
						if !svcExists || missingPort {
							reason := "Service does not exist"
							if missingPort {
								reason = fmt.Sprintf("Service port %d not found", port)
							}
							addIssue(Issue{
								ID:       fmt.Sprintf("%s:%s/%s/%s->Service/%s:%d", CodeRouteBackendMissing, grp.kind, rNS, rName, svcKey, port),
								Code:     CodeRouteBackendMissing,
								Severity: "error",
								Resource: rRef,
								Params:   map[string]any{"service": svcKey, "port": port, "name": rNS + "/" + rName},
								Title:    fmt.Sprintf("Backend Service %s:%d not found", svcKey, port),
								Message:  fmt.Sprintf("%s %s/%s targets Service %s (port %d): %s.", grp.kind, rNS, rName, svcKey, port, reason),
								Hint:     "Verify Service name, namespace, and declared port in spec.rules[].backendRefs.",
							})
						} else if snap.Discovery.EndpointSlicesEnabled {
							// Rule 9: ROUTE_BACKEND_NO_ENDPOINTS
							if counts, hasEP := snap.EndpointCounts[svcKey]; hasEP && counts.Ready == 0 {
								addIssue(Issue{
									ID:       fmt.Sprintf("%s:%s/%s/%s->Service/%s", CodeRouteBackendNoEndpoint, grp.kind, rNS, rName, svcKey),
									Code:     CodeRouteBackendNoEndpoint,
									Severity: "warning",
									Resource: rRef,
									Params:   map[string]any{"service": svcKey, "name": rNS + "/" + rName},
									Title:    fmt.Sprintf("Service %s has 0 ready endpoints", svcKey),
									Message:  fmt.Sprintf("%s %s/%s routes traffic to Service %s which currently has 0 ready endpoints.", grp.kind, rNS, rName, svcKey),
									Hint:     "Check Service selector and Pod readiness probes (Envoy will likely return HTTP 503).",
								})
							}
						}
					}

					// Rule 10: REF_GRANT_MISSING (cross-namespace Route -> Service)
					if svcNS != rNS && !isOutsideWatched(svcNS) {
						if !matchGrant(k8s.GatewayAPIGroup, grp.kind, rNS, "", "Service", svcNS, svcName) {
							yamlSnippet := GenerateReferenceGrantYAML(k8s.GatewayAPIGroup, grp.kind, rNS, "", "Service", svcNS, svcName)
							addIssue(Issue{
								ID:       fmt.Sprintf("%s:%s/%s/%s->Service/%s", CodeRefGrantMissing, grp.kind, rNS, rName, svcKey),
								Code:     CodeRefGrantMissing,
								Severity: "error",
								Resource: rRef,
								Params:   map[string]any{"target": "Service/" + svcKey, "from": rNS + "/" + rName, "toNamespace": svcNS},
								Title:    fmt.Sprintf("Missing ReferenceGrant for %s", svcKey),
								Message:  fmt.Sprintf("%s %s/%s references cross-namespace Service %s without a matching ReferenceGrant in %s.", grp.kind, rNS, rName, svcKey, svcNS),
								Hint:     fmt.Sprintf("Apply the generated ReferenceGrant in namespace %s to authorize traffic from %s.", svcNS, rNS),
								SuggestedAction: &SuggestedAction{
									Type:        "copy_yaml_snippet",
									YAMLSnippet: yamlSnippet,
								},
							})
						}
					}
				}

				// Collect host + pathPrefix pairs for HTTPRoute overlap check (Rule 12)
				if grp.kind == "HTTPRoute" {
					hostnames, _, _ := unstructured.NestedStringSlice(r.Object, "spec", "hostnames")
					if len(hostnames) == 0 {
						hostnames = []string{"*"}
					}
					prefixes := extractHTTPRoutePathPrefixes(rm)
					for _, gwKey := range attachedGateways {
						for _, h := range hostnames {
							for _, p := range prefixes {
								k := overlapKey{gwKey: gwKey, hostname: strings.ToLower(h), pathPrefix: p}
								overlapRoutes[k] = appendUniqueRef(overlapRoutes[k], rRef)
							}
						}
					}
				}
			}
		}
	}

	// --- 3. Rule 11: REF_GRANT_UNUSED ---
	for _, g := range allGrants {
		if !usedGrants[g.ns+"/"+g.name] {
			addIssue(Issue{
				ID:       fmt.Sprintf("%s:ReferenceGrant/%s/%s", CodeRefGrantUnused, g.ns, g.name),
				Code:     CodeRefGrantUnused,
				Severity: "info",
				Resource: ResourceRef{Kind: "ReferenceGrant", Namespace: g.ns, Name: g.name},
				Params:   map[string]any{"name": g.ns + "/" + g.name},
				Title:    fmt.Sprintf("Unused ReferenceGrant %s/%s", g.ns, g.name),
				Message:  fmt.Sprintf("ReferenceGrant %s/%s is not referenced by any current cross-namespace route or gateway.", g.ns, g.name),
				Hint:     "Safe to review and clean up if no longer needed.",
			})
		}
	}

	// --- 4. Rule 12: ROUTE_HOST_OVERLAP ---
	for k, refs := range overlapRoutes {
		if len(refs) < 2 {
			continue
		}
		sort.Slice(refs, func(i, j int) bool {
			return refs[i].Namespace+"/"+refs[i].Name < refs[j].Namespace+"/"+refs[j].Name
		})
		matchStr := k.hostname + k.pathPrefix
		names := make([]string, 0, len(refs))
		for _, ref := range refs {
			names = append(names, ref.Namespace+"/"+ref.Name)
		}
		for _, ref := range refs {
			addIssue(Issue{
				ID:       fmt.Sprintf("%s:%s/%s/%s:%s:%s", CodeRouteHostOverlap, ref.Kind, ref.Namespace, ref.Name, k.gwKey, matchStr),
				Code:     CodeRouteHostOverlap,
				Severity: "warning",
				Resource: ref,
				Params:   map[string]any{"match": matchStr, "gateway": k.gwKey, "routes": strings.Join(names, ", ")},
				Title:    fmt.Sprintf("Overlapping route match %s", matchStr),
				Message:  fmt.Sprintf("HTTPRoutes (%s) on Gateway %s both declare hostname+pathPrefix %q.", strings.Join(names, ", "), k.gwKey, matchStr),
				Hint:     "Consolidate rules or narrow path/header matches to avoid ambiguous Envoy routing.",
			})
		}
	}

	out := make([]Issue, 0, len(issuesByID))
	for _, iss := range issuesByID {
		out = append(out, iss)
	}
	sort.Slice(out, func(i, j int) bool {
		si, sj := severityRank(out[i].Severity), severityRank(out[j].Severity)
		if si != sj {
			return si < sj
		}
		return out[i].ID < out[j].ID
	})
	return out
}

// Filter filters issues by optional severity, namespace, and kind.
func Filter(issues []Issue, opts FilterOptions) []Issue {
	if opts.Severity == "" && opts.Namespace == "" && opts.Kind == "" {
		return issues
	}
	out := make([]Issue, 0, len(issues))
	for _, iss := range issues {
		if opts.Severity != "" && !strings.EqualFold(iss.Severity, opts.Severity) {
			continue
		}
		if opts.Namespace != "" && iss.Resource.Namespace != opts.Namespace {
			continue
		}
		if opts.Kind != "" && !strings.EqualFold(iss.Resource.Kind, opts.Kind) {
			continue
		}
		out = append(out, iss)
	}
	return out
}

// ForResource returns all issues belonging to a specific resource.
func ForResource(issues []Issue, kind, namespace, name string) []Issue {
	out := make([]Issue, 0)
	for _, iss := range issues {
		if strings.EqualFold(iss.Resource.Kind, kind) &&
			iss.Resource.Namespace == namespace &&
			iss.Resource.Name == name {
			out = append(out, iss)
		}
	}
	return out
}

// AttachToGraph maps diagnostic issue IDs onto matching TopologyNode.IssueIDs.
func AttachToGraph(graph *topology.Graph, issues []Issue) {
	byNodeID := make(map[string][]string)
	for _, iss := range issues {
		nodeID := resourceNodeID(iss.Resource)
		if nodeID != "" {
			byNodeID[nodeID] = append(byNodeID[nodeID], iss.ID)
		}
		// Listener issues also attach to the Listener node ID encoded in issue.ID if present.
		if strings.HasPrefix(iss.ID, CodeListenerConflicted+":Listener/") ||
			strings.HasPrefix(iss.ID, CodeListenerRefsUnresolved+":Listener/") {
			if idx := strings.Index(iss.ID, ":Listener/"); idx >= 0 {
				lID := iss.ID[idx+1:]
				byNodeID[lID] = append(byNodeID[lID], iss.ID)
			}
		}
	}
	for i := range graph.Nodes {
		if ids, ok := byNodeID[graph.Nodes[i].ID]; ok {
			sort.Strings(ids)
			graph.Nodes[i].IssueIDs = ids
		}
	}
}

// MetricCounts aggregates issues into Prometheus gauge buckets for kugada_diagnostic_issues.
func MetricCounts(issues []Issue) map[metrics.IssueKey]int {
	counts := make(map[metrics.IssueKey]int)
	for _, iss := range issues {
		ns := iss.Resource.Namespace
		if ns == "" {
			ns = "_cluster"
		}
		key := metrics.IssueKey{
			Code:      iss.Code,
			Severity:  iss.Severity,
			Namespace: ns,
		}
		counts[key]++
	}
	return counts
}

// BuildOverview aggregates resource health summaries, listener overview cards, and severity counters.
func BuildOverview(snap topology.Snapshot, issues []Issue) OverviewResponse {
	// Index worst severity per resource key ("Kind/ns/name")
	worstByRes := make(map[string]string)
	for _, iss := range issues {
		k := fmt.Sprintf("%s/%s/%s", iss.Resource.Kind, iss.Resource.Namespace, iss.Resource.Name)
		if prev, ok := worstByRes[k]; !ok || severityRank(iss.Severity) < severityRank(prev) {
			worstByRes[k] = iss.Severity
		}
	}

	summarize := func(kind string, objs []*unstructured.Unstructured) KindHealthSummary {
		sum := KindHealthSummary{Kind: kind, Total: len(objs)}
		for _, o := range objs {
			k := fmt.Sprintf("%s/%s/%s", kind, o.GetNamespace(), o.GetName())
			switch worstByRes[k] {
			case "error":
				sum.Error++
			case "warning":
				sum.Warning++
			default:
				sum.Healthy++
			}
		}
		return sum
	}

	avail := make(map[string]bool)
	for _, r := range snap.Discovery.Resources {
		avail[r.Kind] = r.Available
	}

	kindSpecs := []struct {
		kind string
		objs []*unstructured.Unstructured
	}{
		{"GatewayClass", snap.GatewayClasses},
		{"Gateway", snap.Gateways},
		{"HTTPRoute", snap.HTTPRoutes},
		{"GRPCRoute", snap.GRPCRoutes},
		{"TLSRoute", snap.TLSRoutes},
		{"TCPRoute", snap.TCPRoutes},
		{"ReferenceGrant", snap.ReferenceGrants},
	}

	kinds := make([]KindHealthSummary, 0, len(kindSpecs))
	for _, ks := range kindSpecs {
		if avail[ks.kind] || len(ks.objs) > 0 {
			kinds = append(kinds, summarize(ks.kind, ks.objs))
		}
	}

	// Build Traefik-style Listener entrypoint cards
	listeners := make([]ListenerOverviewItem, 0)
	for _, gw := range snap.Gateways {
		gwNS := gw.GetNamespace()
		gwName := gw.GetName()
		addrs := extractGatewayAddresses(gw.Object)
		specLs, _, _ := unstructured.NestedSlice(gw.Object, "spec", "listeners")
		statusLs, _, _ := unstructured.NestedSlice(gw.Object, "status", "listeners")
		statusByName := make(map[string]map[string]any, len(statusLs))
		for _, raw := range statusLs {
			if m, ok := raw.(map[string]any); ok {
				if n, _ := m["name"].(string); n != "" {
					statusByName[n] = m
				}
			}
		}
		for _, raw := range specLs {
			m, ok := raw.(map[string]any)
			if !ok {
				continue
			}
			lName, _ := m["name"].(string)
			proto, _ := m["protocol"].(string)
			port := nestedInt(m, "port")
			hostname, _ := m["hostname"].(string)

			var conds []topology.ConditionSummary
			attached := 0
			if st, ok := statusByName[lName]; ok {
				attached = nestedInt(st, "attachedRoutes")
				conds = extractConds(st, "conditions")
			}
			if conds == nil {
				conds = []topology.ConditionSummary{}
			}
			status := listenerOverviewStatus(conds)
			listeners = append(listeners, ListenerOverviewItem{
				GatewayNamespace: gwNS,
				GatewayName:      gwName,
				Addresses:        addrs,
				Name:             lName,
				Protocol:         proto,
				Port:             port,
				Hostname:         hostname,
				AttachedRoutes:   attached,
				Status:           status,
				Conditions:       conds,
			})
		}
	}
	sort.Slice(listeners, func(i, j int) bool {
		if listeners[i].Port != listeners[j].Port {
			return listeners[i].Port < listeners[j].Port
		}
		ki := listeners[i].GatewayNamespace + "/" + listeners[i].GatewayName + "/" + listeners[i].Name
		kj := listeners[j].GatewayNamespace + "/" + listeners[j].GatewayName + "/" + listeners[j].Name
		return ki < kj
	})

	sev := IssuesBySeverity{}
	for _, iss := range issues {
		switch iss.Severity {
		case "error":
			sev.Error++
		case "warning":
			sev.Warning++
		case "info":
			sev.Info++
		}
	}

	return OverviewResponse{
		Kinds:            kinds,
		Listeners:        listeners,
		IssuesBySeverity: sev,
	}
}

// GenerateReferenceGrantYAML builds a clean, ready-to-apply gateway.networking.k8s.io/v1beta1
// ReferenceGrant YAML manifest for kubectl / GitOps.
func GenerateReferenceGrantYAML(fromGroup, fromKind, fromNS, toGroup, toKind, toNS, toName string) string {
	grantName := sanitizeK8sName(fmt.Sprintf("allow-%s-to-%s", fromNS, toName))
	var sb strings.Builder
	sb.WriteString("apiVersion: gateway.networking.k8s.io/v1beta1\n")
	sb.WriteString("kind: ReferenceGrant\n")
	sb.WriteString("metadata:\n")
	fmt.Fprintf(&sb, "  name: %s\n", grantName)
	fmt.Fprintf(&sb, "  namespace: %s\n", toNS)
	sb.WriteString("spec:\n")
	sb.WriteString("  from:\n")
	fmt.Fprintf(&sb, "    - group: %s\n", fromGroup)
	fmt.Fprintf(&sb, "      kind: %s\n", fromKind)
	fmt.Fprintf(&sb, "      namespace: %s\n", fromNS)
	sb.WriteString("  to:\n")
	fmt.Fprintf(&sb, "    - group: %q\n", toGroup)
	fmt.Fprintf(&sb, "      kind: %s\n", toKind)
	if toName != "" {
		fmt.Fprintf(&sb, "      name: %s\n", toName)
	}
	return sb.String()
}

// --- Helpers ---

func resourceNodeID(r ResourceRef) string {
	switch r.Kind {
	case "GatewayClass":
		return topology.GatewayClassID(r.Name)
	case "Gateway":
		return topology.GatewayID(r.Namespace, r.Name)
	case "HTTPRoute", "GRPCRoute", "TLSRoute", "TCPRoute":
		return topology.RouteID(r.Kind, r.Namespace, r.Name)
	case "Service":
		return topology.ServiceID(r.Namespace, r.Name)
	default:
		return ""
	}
}

func severityRank(s string) int {
	switch s {
	case "error":
		return 0
	case "warning":
		return 1
	case "info":
		return 2
	default:
		return 3
	}
}

func extractConds(obj map[string]any, fields ...string) []topology.ConditionSummary {
	raw, found, _ := unstructured.NestedSlice(obj, fields...)
	if !found || len(raw) == 0 {
		return nil
	}
	out := make([]topology.ConditionSummary, 0, len(raw))
	for _, item := range raw {
		m, ok := item.(map[string]any)
		if !ok {
			continue
		}
		t, _ := m["type"].(string)
		s, _ := m["status"].(string)
		r, _ := m["reason"].(string)
		msg, _ := m["message"].(string)
		if t != "" {
			out = append(out, topology.ConditionSummary{Type: t, Status: s, Reason: r, Message: msg})
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Type < out[j].Type })
	return out
}

func findCond(conds []topology.ConditionSummary, typ string) (topology.ConditionSummary, bool) {
	for _, c := range conds {
		if c.Type == typ {
			return c, true
		}
	}
	return topology.ConditionSummary{}, false
}

func listenerOverviewStatus(conds []topology.ConditionSummary) string {
	if len(conds) == 0 {
		return "unknown"
	}
	for _, c := range conds {
		if c.Type == "Conflicted" && c.Status == "True" {
			return "error"
		}
		if (c.Type == "Accepted" || c.Type == "Programmed" || c.Type == "ResolvedRefs") && c.Status != "True" {
			return "error"
		}
	}
	return "healthy"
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

func parseGrant(rg *unstructured.Unstructured) parsedGrant {
	out := parsedGrant{ns: rg.GetNamespace(), name: rg.GetName()}
	if froms, ok, _ := unstructured.NestedSlice(rg.Object, "spec", "from"); ok {
		for _, raw := range froms {
			if m, ok := raw.(map[string]any); ok {
				g, _ := m["group"].(string)
				k, _ := m["kind"].(string)
				ns, _ := m["namespace"].(string)
				out.from = append(out.from, grantFrom{group: g, kind: k, namespace: ns})
			}
		}
	}
	if tos, ok, _ := unstructured.NestedSlice(rg.Object, "spec", "to"); ok {
		for _, raw := range tos {
			if m, ok := raw.(map[string]any); ok {
				g, _ := m["group"].(string)
				k, _ := m["kind"].(string)
				n, _ := m["name"].(string)
				out.to = append(out.to, grantTo{group: g, kind: k, name: n})
			}
		}
	}
	return out
}

func extractHTTPRoutePathPrefixes(rule map[string]any) []string {
	matches, _ := rule["matches"].([]any)
	if len(matches) == 0 {
		return []string{"/"}
	}
	var out []string
	for _, raw := range matches {
		m, ok := raw.(map[string]any)
		if !ok {
			continue
		}
		if p, ok := m["path"].(map[string]any); ok {
			pt, _ := p["type"].(string)
			val, _ := p["value"].(string)
			if val != "" && (pt == "" || pt == "PathPrefix") {
				out = append(out, val)
			}
		}
	}
	if len(out) == 0 {
		return []string{"/"}
	}
	return out
}

func appendUniqueRef(list []ResourceRef, item ResourceRef) []ResourceRef {
	for _, existing := range list {
		if existing == item {
			return list
		}
	}
	return append(list, item)
}

func sanitizeK8sName(raw string) string {
	s := strings.ToLower(raw)
	var b strings.Builder
	for _, r := range s {
		if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') || r == '-' {
			b.WriteRune(r)
		} else {
			b.WriteRune('-')
		}
	}
	res := strings.Trim(b.String(), "-")
	if len(res) > 63 {
		res = strings.TrimRight(res[:63], "-")
	}
	if res == "" {
		return "allow-reference"
	}
	return res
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
