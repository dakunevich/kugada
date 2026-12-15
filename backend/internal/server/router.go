package server

import (
	"bytes"
	"encoding/json"
	"io/fs"
	"log/slog"
	"net/http"
	"path"
	"strconv"
	"strings"
	"time"

	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"

	"github.com/dakunevich/kugada/backend/internal/config"
	"github.com/dakunevich/kugada/backend/internal/diagnostics"
	"github.com/dakunevich/kugada/backend/internal/k8s"
	"github.com/dakunevich/kugada/backend/internal/topology"
)

var allowedResourceKinds = map[string]struct {
	kind          string
	clusterScoped bool
}{
	"gatewayclasses":  {kind: "GatewayClass", clusterScoped: true},
	"gateways":        {kind: "Gateway", clusterScoped: false},
	"httproutes":      {kind: "HTTPRoute", clusterScoped: false},
	"grpcroutes":      {kind: "GRPCRoute", clusterScoped: false},
	"tlsroutes":       {kind: "TLSRoute", clusterScoped: false},
	"tcproutes":       {kind: "TCPRoute", clusterScoped: false},
	"referencegrants": {kind: "ReferenceGrant", clusterScoped: false},
	"services":        {kind: "Service", clusterScoped: false},
	"namespaces":      {kind: "Namespace", clusterScoped: true},
}

// NewHandler constructs the root HTTP handler with /api/v1 endpoints,
// thin extension hooks, runtime BASE_PATH support, and embedded SPA serving.
func NewHandler(opts ...Option) http.Handler {
	cfg := &options{
		version: "0.1.0-dev",
		logger:  slog.Default(),
	}
	for _, opt := range opts {
		opt(cfg)
	}
	if cfg.readinessCheck == nil {
		if cfg.store != nil {
			cfg.readinessCheck = func() (bool, string) {
				if cfg.store.Synced() {
					return true, ""
				}
				return false, "waiting for kubernetes informer cache sync"
			}
		} else {
			cfg.readinessCheck = func() (bool, string) {
				return true, ""
			}
		}
	}
	cfg.basePath = config.NormalizeBasePath(cfg.basePath)

	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/v1/healthz", handleHealthz(cfg))
	mux.HandleFunc("GET /api/v1/readyz", handleReadyz(cfg))
	mux.HandleFunc("GET /api/v1/discovery", handleDiscovery(cfg))
	mux.HandleFunc("GET /api/v1/overview", handleOverview(cfg))
	mux.HandleFunc("GET /api/v1/diagnostics", handleDiagnostics(cfg))
	mux.HandleFunc("GET /api/v1/topology", handleTopology(cfg))
	mux.HandleFunc("GET /api/v1/resources/{kind}", handleListResources(cfg))
	mux.HandleFunc("GET /api/v1/resources/{kind}/{name}/events", handleGetClusterResourceEvents(cfg))
	mux.HandleFunc("GET /api/v1/resources/{kind}/{name}", handleGetClusterResource(cfg))
	mux.HandleFunc("GET /api/v1/resources/{kind}/{namespace}/{name}/events", handleGetNamespacedResourceEvents(cfg))
	mux.HandleFunc("GET /api/v1/resources/{kind}/{namespace}/{name}", handleGetNamespacedResource(cfg))
	mux.HandleFunc("GET /api/v1/stream", handleStream(cfg))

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

func handleDiscovery(cfg *options) http.HandlerFunc {
	return func(w http.ResponseWriter, _ *http.Request) {
		if cfg.store == nil {
			writeJSON(w, http.StatusServiceUnavailable, ErrorResponse{
				Error: "kubernetes store not initialized",
				Code:  "STORE_UNAVAILABLE",
			})
			return
		}
		writeJSON(w, http.StatusOK, cfg.store.Discovery())
	}
}

func handleOverview(cfg *options) http.HandlerFunc {
	return func(w http.ResponseWriter, _ *http.Request) {
		if cfg.store == nil {
			writeJSON(w, http.StatusServiceUnavailable, ErrorResponse{
				Error: "kubernetes store not initialized",
				Code:  "STORE_UNAVAILABLE",
			})
			return
		}
		snap, err := topology.SnapshotFromStore(cfg.store)
		if err != nil {
			cfg.logger.Error("failed to read snapshot for overview", "error", err)
			writeJSON(w, http.StatusInternalServerError, ErrorResponse{
				Error: "failed to build overview",
				Code:  "OVERVIEW_ERROR",
			})
			return
		}
		issues := diagnostics.Evaluate(snap)
		if cfg.metrics != nil {
			cfg.metrics.ReplaceDiagnosticIssues(diagnostics.MetricCounts(issues))
		}
		writeJSON(w, http.StatusOK, diagnostics.BuildOverview(snap, issues))
	}
}

func handleDiagnostics(cfg *options) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if cfg.store == nil {
			writeJSON(w, http.StatusServiceUnavailable, ErrorResponse{
				Error: "kubernetes store not initialized",
				Code:  "STORE_UNAVAILABLE",
			})
			return
		}
		snap, err := topology.SnapshotFromStore(cfg.store)
		if err != nil {
			cfg.logger.Error("failed to read snapshot for diagnostics", "error", err)
			writeJSON(w, http.StatusInternalServerError, ErrorResponse{
				Error: "failed to evaluate diagnostics",
				Code:  "DIAGNOSTICS_ERROR",
			})
			return
		}
		issues := diagnostics.Evaluate(snap)
		if cfg.metrics != nil {
			cfg.metrics.ReplaceDiagnosticIssues(diagnostics.MetricCounts(issues))
		}
		q := r.URL.Query()
		filtered := diagnostics.Filter(issues, diagnostics.FilterOptions{
			Severity:  strings.TrimSpace(q.Get("severity")),
			Namespace: strings.TrimSpace(q.Get("namespace")),
			Kind:      strings.TrimSpace(q.Get("kind")),
		})
		writeJSON(w, http.StatusOK, DiagnosticsResponse{Issues: filtered})
	}
}

func handleTopology(cfg *options) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if cfg.store == nil {
			writeJSON(w, http.StatusServiceUnavailable, ErrorResponse{
				Error: "kubernetes store not initialized",
				Code:  "STORE_UNAVAILABLE",
			})
			return
		}
		snap, err := topology.SnapshotFromStore(cfg.store)
		if err != nil {
			cfg.logger.Error("failed to read store snapshot for topology", "error", err)
			writeJSON(w, http.StatusInternalServerError, ErrorResponse{
				Error: "failed to build topology",
				Code:  "TOPOLOGY_ERROR",
			})
			return
		}

		q := r.URL.Query()
		onlyProblems, _ := strconv.ParseBool(q.Get("onlyProblems"))
		graph := topology.Build(snap, topology.FilterOptions{
			Namespace:    strings.TrimSpace(q.Get("namespace")),
			GatewayClass: strings.TrimSpace(q.Get("gatewayClass")),
			Gateway:      strings.TrimSpace(q.Get("gateway")),
			OnlyProblems: onlyProblems,
			Search:       strings.TrimSpace(q.Get("search")),
		})
		issues := diagnostics.Evaluate(snap)
		diagnostics.AttachToGraph(&graph, issues)
		writeJSON(w, http.StatusOK, graph)
	}
}

func handleListResources(cfg *options) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if cfg.store == nil {
			writeJSON(w, http.StatusServiceUnavailable, ErrorResponse{
				Error: "kubernetes store not initialized",
				Code:  "STORE_UNAVAILABLE",
			})
			return
		}
		plural := strings.ToLower(r.PathValue("kind"))
		meta, ok := allowedResourceKinds[plural]
		if !ok {
			writeJSON(w, http.StatusBadRequest, ErrorResponse{
				Error: "unsupported resource kind: " + plural,
				Code:  "UNSUPPORTED_KIND",
			})
			return
		}

		ns := strings.TrimSpace(r.URL.Query().Get("namespace"))
		if meta.clusterScoped {
			ns = ""
		}

		objs, err := cfg.store.List(plural, ns)
		if err != nil {
			cfg.logger.Error("failed to list resources", "kind", plural, "error", err)
			writeJSON(w, http.StatusInternalServerError, ErrorResponse{
				Error: "failed to list resources",
				Code:  "LIST_ERROR",
			})
			return
		}

		var allIssues []diagnostics.Issue
		if snap, snapErr := topology.SnapshotFromStore(cfg.store); snapErr == nil {
			allIssues = diagnostics.Evaluate(snap)
		}

		items := make([]ResourceListItem, 0, len(objs))
		for _, obj := range objs {
			item := toResourceListItem(cfg.store, meta.kind, obj)
			item.IssueCount = len(diagnostics.ForResource(allIssues, meta.kind, obj.GetNamespace(), obj.GetName()))
			items = append(items, item)
		}

		writeJSON(w, http.StatusOK, ResourceListResponse{
			Kind:  meta.kind,
			Items: items,
		})
	}
}

func handleGetClusterResource(cfg *options) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		serveResourceDetail(cfg, w, r.PathValue("kind"), "", r.PathValue("name"))
	}
}

func handleGetNamespacedResource(cfg *options) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		serveResourceDetail(cfg, w, r.PathValue("kind"), r.PathValue("namespace"), r.PathValue("name"))
	}
}

func handleGetClusterResourceEvents(cfg *options) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		serveResourceEvents(cfg, w, r, r.PathValue("kind"), "", r.PathValue("name"))
	}
}

func handleGetNamespacedResourceEvents(cfg *options) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		serveResourceEvents(cfg, w, r, r.PathValue("kind"), r.PathValue("namespace"), r.PathValue("name"))
	}
}

func serveResourceEvents(cfg *options, w http.ResponseWriter, r *http.Request, rawKind, namespace, name string) {
	if cfg.store == nil {
		writeJSON(w, http.StatusServiceUnavailable, ErrorResponse{
			Error: "kubernetes store not initialized",
			Code:  "STORE_UNAVAILABLE",
		})
		return
	}
	plural := strings.ToLower(rawKind)
	if _, ok := allowedResourceKinds[plural]; !ok {
		writeJSON(w, http.StatusBadRequest, ErrorResponse{
			Error: "unsupported resource kind: " + plural,
			Code:  "UNSUPPORTED_KIND",
		})
		return
	}
	obj, found := cfg.store.Get(plural, namespace, name)
	if !found {
		writeJSON(w, http.StatusNotFound, ErrorResponse{
			Error: "resource not found",
			Code:  "NOT_FOUND",
		})
		return
	}

	if cfg.eventReader == nil || !cfg.store.Discovery().EventsReadable {
		writeJSON(w, http.StatusOK, k8s.EventsResult{
			Readable: false,
			Reason:   "RBAC forbidden: insufficient permissions to list Events",
			Items:    []k8s.EventItem{},
		})
		return
	}

	res, err := cfg.eventReader.ListForUID(r.Context(), obj.GetNamespace(), string(obj.GetUID()))
	if err != nil {
		cfg.logger.Warn("failed to fetch events for resource", "kind", plural, "name", name, "error", err)
		writeJSON(w, http.StatusOK, k8s.EventsResult{
			Readable: false,
			Reason:   err.Error(),
			Items:    []k8s.EventItem{},
		})
		return
	}
	writeJSON(w, http.StatusOK, res)
}

func serveResourceDetail(cfg *options, w http.ResponseWriter, rawKind, namespace, name string) {
	if cfg.store == nil {
		writeJSON(w, http.StatusServiceUnavailable, ErrorResponse{
			Error: "kubernetes store not initialized",
			Code:  "STORE_UNAVAILABLE",
		})
		return
	}
	plural := strings.ToLower(rawKind)
	meta, ok := allowedResourceKinds[plural]
	if !ok {
		writeJSON(w, http.StatusBadRequest, ErrorResponse{
			Error: "unsupported resource kind: " + plural,
			Code:  "UNSUPPORTED_KIND",
		})
		return
	}

	obj, found := cfg.store.Get(plural, namespace, name)
	if !found {
		writeJSON(w, http.StatusNotFound, ErrorResponse{
			Error: "resource not found",
			Code:  "NOT_FOUND",
		})
		return
	}

	relations := topology.Graph{Nodes: []topology.Node{}, Edges: []topology.Edge{}}
	resDiagnostics := []diagnostics.Issue{}
	if snap, err := topology.SnapshotFromStore(cfg.store); err == nil {
		allIssues := diagnostics.Evaluate(snap)
		resDiagnostics = diagnostics.ForResource(allIssues, meta.kind, obj.GetNamespace(), obj.GetName())
		focusID := focusNodeIDForResource(meta.kind, obj.GetNamespace(), obj.GetName())
		if focusID != "" {
			relations = topology.Build(snap, topology.FilterOptions{FocusNodeID: focusID})
			diagnostics.AttachToGraph(&relations, allIssues)
		}
	}

	writeJSON(w, http.StatusOK, ResourceDetailResponse{
		Kind:        meta.kind,
		Namespace:   obj.GetNamespace(),
		Name:        obj.GetName(),
		Status:      deriveBasicHealthStatus(cfg.store, meta.kind, obj),
		Raw:         obj.Object,
		Diagnostics: resDiagnostics,
		Relations:   relations,
	})
}

func focusNodeIDForResource(kind, namespace, name string) string {
	switch kind {
	case "GatewayClass":
		return topology.GatewayClassID(name)
	case "Gateway":
		return topology.GatewayID(namespace, name)
	case "HTTPRoute", "GRPCRoute", "TLSRoute", "TCPRoute":
		return topology.RouteID(kind, namespace, name)
	case "Service":
		return topology.ServiceID(namespace, name)
	default:
		return ""
	}
}

func handleStream(cfg *options) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if cfg.sseBroker == nil {
			writeJSON(w, http.StatusServiceUnavailable, ErrorResponse{
				Error: "sse stream not initialized",
				Code:  "STREAM_UNAVAILABLE",
			})
			return
		}
		cfg.sseBroker.ServeHTTP(w, r)
	}
}

func toResourceListItem(store ResourceStore, kind string, obj *unstructured.Unstructured) ResourceListItem {
	summary := map[string]any{}
	switch kind {
	case "GatewayClass":
		if cn, ok, _ := unstructured.NestedString(obj.Object, "spec", "controllerName"); ok {
			summary["controllerName"] = cn
		}
	case "Gateway":
		if gcn, ok, _ := unstructured.NestedString(obj.Object, "spec", "gatewayClassName"); ok {
			summary["gatewayClassName"] = gcn
		}
		if listeners, ok, _ := unstructured.NestedSlice(obj.Object, "spec", "listeners"); ok {
			summary["listenerCount"] = len(listeners)
		}
		if addrs, ok, _ := unstructured.NestedSlice(obj.Object, "status", "addresses"); ok {
			vals := make([]string, 0, len(addrs))
			for _, a := range addrs {
				if m, ok := a.(map[string]any); ok {
					if v, ok := m["value"].(string); ok && v != "" {
						vals = append(vals, v)
					}
				}
			}
			if len(vals) > 0 {
				summary["addresses"] = vals
			}
		}
	case "HTTPRoute", "GRPCRoute", "TLSRoute", "TCPRoute":
		if hostnames, ok, _ := unstructured.NestedStringSlice(obj.Object, "spec", "hostnames"); ok && len(hostnames) > 0 {
			summary["hostnames"] = hostnames
		}
		if parentRefs, ok, _ := unstructured.NestedSlice(obj.Object, "spec", "parentRefs"); ok && len(parentRefs) > 0 {
			parents := make([]string, 0, len(parentRefs))
			for _, rawPR := range parentRefs {
				if pr, ok := rawPR.(map[string]any); ok {
					pName, _ := pr["name"].(string)
					pNS, _ := pr["namespace"].(string)
					sec, _ := pr["sectionName"].(string)
					if pNS == "" {
						pNS = obj.GetNamespace()
					}
					label := pNS + "/" + pName
					if sec != "" {
						label += ":" + sec
					}
					parents = append(parents, label)
				}
			}
			summary["parentRefs"] = parents
		}
		if rules, ok, _ := unstructured.NestedSlice(obj.Object, "spec", "rules"); ok {
			summary["ruleCount"] = len(rules)
			seenBackends := map[string]struct{}{}
			backends := make([]string, 0)
			for _, rawR := range rules {
				rm, ok := rawR.(map[string]any)
				if !ok {
					continue
				}
				brs, _ := rm["backendRefs"].([]any)
				for _, rawBR := range brs {
					br, ok := rawBR.(map[string]any)
					if !ok {
						continue
					}
					bName, _ := br["name"].(string)
					bNS, _ := br["namespace"].(string)
					if bName == "" {
						continue
					}
					if bNS == "" {
						bNS = obj.GetNamespace()
					}
					label := bNS + "/" + bName
					if _, dup := seenBackends[label]; !dup {
						seenBackends[label] = struct{}{}
						backends = append(backends, label)
					}
				}
			}
			if len(backends) > 0 {
				summary["backends"] = backends
			}
		}
	case "ReferenceGrant":
		if froms, ok, _ := unstructured.NestedSlice(obj.Object, "spec", "from"); ok {
			summary["fromCount"] = len(froms)
		}
		if tos, ok, _ := unstructured.NestedSlice(obj.Object, "spec", "to"); ok {
			summary["toCount"] = len(tos)
		}
	case "Service":
		if st, ok, _ := unstructured.NestedString(obj.Object, "spec", "type"); ok {
			summary["type"] = st
		}
		if counts, ok := store.EndpointCounts(obj.GetNamespace(), obj.GetName()); ok {
			summary["readyEndpoints"] = counts.Ready
			summary["totalEndpoints"] = counts.Total()
		}
	}

	return ResourceListItem{
		Kind:              kind,
		Namespace:         obj.GetNamespace(),
		Name:              obj.GetName(),
		Status:            deriveBasicHealthStatus(store, kind, obj),
		CreationTimestamp: obj.GetCreationTimestamp().Time,
		Summary:           summary,
		IssueCount:        0,
	}
}

func deriveBasicHealthStatus(store ResourceStore, kind string, obj *unstructured.Unstructured) string {
	switch kind {
	case "Service":
		if counts, ok := store.EndpointCounts(obj.GetNamespace(), obj.GetName()); ok && counts.Ready == 0 {
			return "warning"
		}
		return "healthy"
	case "Namespace", "ReferenceGrant":
		return "healthy"
	case "GatewayClass", "Gateway":
		conds, found, _ := unstructured.NestedSlice(obj.Object, "status", "conditions")
		if !found || len(conds) == 0 {
			return "unknown"
		}
		for _, raw := range conds {
			c, ok := raw.(map[string]any)
			if !ok {
				continue
			}
			t, _ := c["type"].(string)
			s, _ := c["status"].(string)
			if (t == "Accepted" || t == "Programmed") && s != "True" {
				return "error"
			}
		}
		return "healthy"
	default:
		// Routes: inspect status.parents[].conditions
		parents, found, _ := unstructured.NestedSlice(obj.Object, "status", "parents")
		if !found || len(parents) == 0 {
			return "unknown"
		}
		hasError := false
		for _, rawP := range parents {
			pm, ok := rawP.(map[string]any)
			if !ok {
				continue
			}
			conds, _ := pm["conditions"].([]any)
			for _, rawC := range conds {
				cm, ok := rawC.(map[string]any)
				if !ok {
					continue
				}
				t, _ := cm["type"].(string)
				s, _ := cm["status"].(string)
				if (t == "Accepted" || t == "ResolvedRefs") && s != "True" {
					hasError = true
				}
			}
		}
		if hasError {
			return "error"
		}
		return "healthy"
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
