package k8s

import (
	"context"
	"fmt"
	"log/slog"
	"sort"
	"strings"
	"sync"
	"sync/atomic"

	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/labels"
	"k8s.io/apimachinery/pkg/runtime/schema"
	"k8s.io/client-go/dynamic"
	"k8s.io/client-go/dynamic/dynamicinformer"
	"k8s.io/client-go/tools/cache"
)

const (
	endpointSliceServiceLabel = "kubernetes.io/service-name"
	endpointSummaryField      = "kugadaEndpointSummary"
)

// EndpointCounts summarizes ready vs total endpoints for a Service.
type EndpointCounts struct {
	Ready    int
	NotReady int
}

// Total returns total endpoints (ready + notReady).
func (e EndpointCounts) Total() int {
	return e.Ready + e.NotReady
}

// ChangeEvent describes a cluster resource mutation observed by Informers.
type ChangeEvent struct {
	Action    string `json:"action"` // added, updated, deleted
	Resource  string `json:"resource"`
	Namespace string `json:"namespace,omitempty"`
	Name      string `json:"name"`
}

// Store maintains live read-only Informer caches for Gateway API and core resources.
type Store struct {
	dynClient dynamic.Interface
	discovery DiscoveryInfo
	logger    *slog.Logger
	onChange  func(ChangeEvent)
	onSync    func(bool)

	factories []dynamicinformer.DynamicSharedInformerFactory
	listers   map[string][]cache.GenericLister // plural -> 1 (cluster) or N (per-namespace) listers
	hasSynced []cache.InformerSynced
	synced    atomic.Bool

	epMu        sync.RWMutex
	epBySlice   map[string]sliceEndpointRecord // "ns/sliceName" -> record
	epByService map[string]EndpointCounts      // "ns/serviceName" -> aggregated counts
}

type sliceEndpointRecord struct {
	serviceKey string
	counts     EndpointCounts
}

// StoreOptions configures Store callbacks and logging.
type StoreOptions struct {
	Logger   *slog.Logger
	OnChange func(ChangeEvent)
	OnSync   func(bool)
}

// NewStore prepares DynamicSharedInformerFactories according to DiscoveryInfo
// (cluster-wide or strict per-namespace factories) without starting network watches yet.
func NewStore(dynClient dynamic.Interface, discovery DiscoveryInfo, opts StoreOptions) *Store {
	logger := opts.Logger
	if logger == nil {
		logger = slog.Default()
	}

	s := &Store{
		dynClient:   dynClient,
		discovery:   discovery,
		logger:      logger,
		onChange:    opts.OnChange,
		onSync:      opts.OnSync,
		listers:     make(map[string][]cache.GenericLister),
		epBySlice:   make(map[string]sliceEndpointRecord),
		epByService: make(map[string]EndpointCounts),
	}

	s.registerInformers()
	return s
}

func (s *Store) registerInformers() {
	// Collect namespaced GVRs to watch.
	namespacedGVRs := map[string]schema.GroupVersionResource{
		"services": ServiceGVR,
	}
	for _, spec := range GatewayAPIResources {
		if spec.ClusterScoped {
			continue
		}
		if gvr, ok := s.discovery.GVRs[spec.Plural]; ok {
			namespacedGVRs[spec.Plural] = gvr
		}
	}

	// Cluster-scoped GVRs (only registered when readable by RBAC).
	clusterGVRs := map[string]schema.GroupVersionResource{}
	if s.discovery.GatewayClassReadable {
		if gvr, ok := s.discovery.GVRs["gatewayclasses"]; ok {
			clusterGVRs["gatewayclasses"] = gvr
		}
	}
	if s.discovery.NamespacesReadable {
		clusterGVRs["namespaces"] = NamespaceGVR
	}

	if len(s.discovery.WatchNamespaces) == 0 {
		// Cluster-wide single factory.
		factory := dynamicinformer.NewDynamicSharedInformerFactory(s.dynClient, 0)
		s.factories = append(s.factories, factory)

		for plural, gvr := range clusterGVRs {
			s.attachResourceInformer(factory, plural, gvr)
		}
		for plural, gvr := range namespacedGVRs {
			s.attachResourceInformer(factory, plural, gvr)
		}
		if s.discovery.EndpointSlicesEnabled {
			s.attachEndpointSliceInformer(factory)
		}
		return
	}

	// Strict per-namespace factories so namespaced RBAC never triggers cluster-wide Watch 403s.
	if len(clusterGVRs) > 0 {
		clusterFactory := dynamicinformer.NewDynamicSharedInformerFactory(s.dynClient, 0)
		s.factories = append(s.factories, clusterFactory)
		for plural, gvr := range clusterGVRs {
			s.attachResourceInformer(clusterFactory, plural, gvr)
		}
	}

	for _, ns := range s.discovery.WatchNamespaces {
		nsFactory := dynamicinformer.NewFilteredDynamicSharedInformerFactory(s.dynClient, 0, ns, nil)
		s.factories = append(s.factories, nsFactory)
		for plural, gvr := range namespacedGVRs {
			s.attachResourceInformer(nsFactory, plural, gvr)
		}
		if s.discovery.EndpointSlicesEnabled {
			s.attachEndpointSliceInformer(nsFactory)
		}
	}
}

func (s *Store) attachResourceInformer(factory dynamicinformer.DynamicSharedInformerFactory, plural string, gvr schema.GroupVersionResource) {
	gi := factory.ForResource(gvr)
	inf := gi.Informer()

	_, _ = inf.AddEventHandler(cache.ResourceEventHandlerFuncs{
		AddFunc: func(obj any) {
			s.emitResourceChange("added", plural, obj)
		},
		UpdateFunc: func(oldObj, newObj any) {
			if sameResourceVersion(oldObj, newObj) {
				return
			}
			s.emitResourceChange("updated", plural, newObj)
		},
		DeleteFunc: func(obj any) {
			s.emitResourceChange("deleted", plural, obj)
		},
	})

	s.listers[plural] = append(s.listers[plural], gi.Lister())
	s.hasSynced = append(s.hasSynced, inf.HasSynced)
}

func (s *Store) attachEndpointSliceInformer(factory dynamicinformer.DynamicSharedInformerFactory) {
	gi := factory.ForResource(EndpointSliceGVR)
	inf := gi.Informer()

	if err := inf.SetTransform(StripEndpointSliceTransform); err != nil {
		s.logger.Warn("failed to set EndpointSlice transform", "error", err)
	}

	_, _ = inf.AddEventHandler(cache.ResourceEventHandlerFuncs{
		AddFunc: func(obj any) {
			s.handleEndpointSliceUpsert(obj, false)
		},
		UpdateFunc: func(_, newObj any) {
			s.handleEndpointSliceUpsert(newObj, false)
		},
		DeleteFunc: func(obj any) {
			s.handleEndpointSliceUpsert(obj, true)
		},
	})

	s.hasSynced = append(s.hasSynced, inf.HasSynced)
}

// StripEndpointSliceTransform drops raw pod IP addresses, ports, and managedFields from
// EndpointSlice objects before caching them in memory, retaining only ready/notReady counts.
func StripEndpointSliceTransform(obj any) (any, error) {
	u, ok := obj.(*unstructured.Unstructured)
	if !ok {
		return obj, nil
	}

	readyCount, notReadyCount := countEndpointSliceReadiness(u)
	svcName := ""
	if lbls := u.GetLabels(); lbls != nil {
		svcName = lbls[endpointSliceServiceLabel]
	}

	compact := &unstructured.Unstructured{
		Object: map[string]any{
			"apiVersion": u.GetAPIVersion(),
			"kind":       u.GetKind(),
			"metadata": map[string]any{
				"name":            u.GetName(),
				"namespace":       u.GetNamespace(),
				"uid":             string(u.GetUID()),
				"resourceVersion": u.GetResourceVersion(),
				"labels": map[string]any{
					endpointSliceServiceLabel: svcName,
				},
			},
			endpointSummaryField: map[string]any{
				"ready":    int64(readyCount),
				"notReady": int64(notReadyCount),
			},
		},
	}
	return compact, nil
}

func countEndpointSliceReadiness(u *unstructured.Unstructured) (ready int, notReady int) {
	endpoints, found, err := unstructured.NestedSlice(u.Object, "endpoints")
	if err != nil || !found {
		return 0, 0
	}
	for _, rawEP := range endpoints {
		ep, ok := rawEP.(map[string]any)
		if !ok {
			continue
		}
		isReady := true // Per Kubernetes EndpointSlice API, nil conditions.ready implies ready.
		if conds, ok := ep["conditions"].(map[string]any); ok {
			if r, exists := conds["ready"]; exists {
				if rb, ok := r.(bool); ok {
					isReady = rb
				}
			}
		}
		if isReady {
			ready++
		} else {
			notReady++
		}
	}
	return ready, notReady
}

func extractCompactEndpointCounts(u *unstructured.Unstructured) EndpointCounts {
	if summary, found, _ := unstructured.NestedMap(u.Object, endpointSummaryField); found {
		r, _, _ := unstructured.NestedInt64(summary, "ready")
		nr, _, _ := unstructured.NestedInt64(summary, "notReady")
		return EndpointCounts{Ready: int(r), NotReady: int(nr)}
	}
	r, nr := countEndpointSliceReadiness(u)
	return EndpointCounts{Ready: r, NotReady: nr}
}

func (s *Store) handleEndpointSliceUpsert(obj any, deleted bool) {
	u := unwrapUnstructured(obj)
	if u == nil {
		return
	}

	sliceKey := u.GetNamespace() + "/" + u.GetName()
	svcName := ""
	if lbls := u.GetLabels(); lbls != nil {
		svcName = lbls[endpointSliceServiceLabel]
	}
	svcKey := ""
	if svcName != "" {
		svcKey = u.GetNamespace() + "/" + svcName
	}

	var transitioned bool
	var affectedSvc string

	s.epMu.Lock()
	prevRec, hadPrev := s.epBySlice[sliceKey]
	if svcKey == "" && hadPrev {
		svcKey = prevRec.serviceKey
	}
	if svcKey != "" {
		prevTotal := s.epByService[svcKey]
		if deleted {
			delete(s.epBySlice, sliceKey)
		} else {
			counts := extractCompactEndpointCounts(u)
			s.epBySlice[sliceKey] = sliceEndpointRecord{
				serviceKey: svcKey,
				counts:     counts,
			}
		}

		// Re-aggregate all slices belonging to this service.
		var nextTotal EndpointCounts
		hasSlices := false
		for _, rec := range s.epBySlice {
			if rec.serviceKey == svcKey {
				nextTotal.Ready += rec.counts.Ready
				nextTotal.NotReady += rec.counts.NotReady
				hasSlices = true
			}
		}
		if hasSlices {
			s.epByService[svcKey] = nextTotal
		} else {
			delete(s.epByService, svcKey)
		}

		// Suppress SSE noise during rolling updates: emit only on 0 <-> >0 ready transitions.
		wasZero := prevTotal.Ready == 0
		isZero := nextTotal.Ready == 0
		if wasZero != isZero {
			transitioned = true
			affectedSvc = svcName
		}
	}
	s.epMu.Unlock()

	if transitioned && s.synced.Load() && s.onChange != nil {
		action := "updated"
		if deleted {
			action = "deleted"
		}
		s.onChange(ChangeEvent{
			Action:    action,
			Resource:  "endpointslices",
			Namespace: u.GetNamespace(),
			Name:      affectedSvc,
		})
	}
}

func (s *Store) emitResourceChange(action, plural string, obj any) {
	if !s.synced.Load() || s.onChange == nil {
		return
	}
	u := unwrapUnstructured(obj)
	if u == nil {
		return
	}
	s.onChange(ChangeEvent{
		Action:    action,
		Resource:  plural,
		Namespace: u.GetNamespace(),
		Name:      u.GetName(),
	})
}

func unwrapUnstructured(obj any) *unstructured.Unstructured {
	if u, ok := obj.(*unstructured.Unstructured); ok {
		return u
	}
	if tomb, ok := obj.(cache.DeletedFinalStateUnknown); ok {
		if u, ok := tomb.Obj.(*unstructured.Unstructured); ok {
			return u
		}
	}
	return nil
}

func sameResourceVersion(oldObj, newObj any) bool {
	ou := unwrapUnstructured(oldObj)
	nu := unwrapUnstructured(newObj)
	if ou == nil || nu == nil {
		return false
	}
	return ou.GetResourceVersion() != "" && ou.GetResourceVersion() == nu.GetResourceVersion()
}

// Start launches all Informer factories and blocks until initial WaitForCacheSync completes
// or ctx is canceled.
func (s *Store) Start(ctx context.Context) error {
	for _, f := range s.factories {
		f.Start(ctx.Done())
	}

	if len(s.hasSynced) > 0 {
		if !cache.WaitForCacheSync(ctx.Done(), s.hasSynced...) {
			return fmt.Errorf("informer caches failed to sync before context cancellation")
		}
	}

	s.synced.Store(true)
	if s.onSync != nil {
		s.onSync(true)
	}
	s.logger.Info("kubernetes informer caches synced",
		"rbacScope", s.discovery.RBACScope,
		"watchNamespaces", s.discovery.WatchNamespaces,
		"endpointSlicesEnabled", s.discovery.EndpointSlicesEnabled,
	)
	return nil
}

// Synced reports whether WaitForCacheSync has completed.
func (s *Store) Synced() bool {
	return s.synced.Load()
}

// Discovery returns the cluster discovery metadata snapshot.
func (s *Store) Discovery() DiscoveryInfo {
	return s.discovery
}

// EndpointCounts returns aggregated ready/notReady counts for a Service.
func (s *Store) EndpointCounts(namespace, serviceName string) (EndpointCounts, bool) {
	s.epMu.RLock()
	defer s.epMu.RUnlock()
	c, ok := s.epByService[namespace+"/"+serviceName]
	return c, ok
}

// List returns cached objects for a plural resource kind (optionally filtered by namespace),
// sorted deterministically by namespace/name.
func (s *Store) List(plural, namespace string) ([]*unstructured.Unstructured, error) {
	plural = strings.ToLower(plural)

	// In strict namespace-scoped mode without cluster Namespace RBAC, synthesize watched namespaces.
	if plural == "namespaces" && !s.discovery.NamespacesReadable && len(s.discovery.WatchNamespaces) > 0 {
		items := make([]*unstructured.Unstructured, 0, len(s.discovery.WatchNamespaces))
		for _, ns := range s.discovery.WatchNamespaces {
			items = append(items, &unstructured.Unstructured{
				Object: map[string]any{
					"apiVersion": "v1",
					"kind":       "Namespace",
					"metadata": map[string]any{
						"name": ns,
					},
				},
			})
		}
		sortUnstructured(items)
		return items, nil
	}

	listers := s.listers[plural]
	if len(listers) == 0 {
		return []*unstructured.Unstructured{}, nil
	}

	var result []*unstructured.Unstructured
	for _, lister := range listers {
		var (
			objs []any
			err  error
		)
		if namespace != "" {
			raw, listErr := lister.ByNamespace(namespace).List(labels.Everything())
			err = listErr
			for _, o := range raw {
				objs = append(objs, o)
			}
		} else {
			raw, listErr := lister.List(labels.Everything())
			err = listErr
			for _, o := range raw {
				objs = append(objs, o)
			}
		}
		if err != nil {
			return nil, fmt.Errorf("list %s: %w", plural, err)
		}
		for _, o := range objs {
			if u, ok := o.(*unstructured.Unstructured); ok {
				result = append(result, u.DeepCopy())
			}
		}
	}

	sortUnstructured(result)
	return result, nil
}

// Get retrieves a single cached object by plural kind, optional namespace, and name.
func (s *Store) Get(plural, namespace, name string) (*unstructured.Unstructured, bool) {
	plural = strings.ToLower(plural)

	if plural == "namespaces" && !s.discovery.NamespacesReadable {
		for _, ns := range s.discovery.WatchNamespaces {
			if ns == name {
				return &unstructured.Unstructured{
					Object: map[string]any{
						"apiVersion": "v1",
						"kind":       "Namespace",
						"metadata":   map[string]any{"name": ns},
					},
				}, true
			}
		}
		return nil, false
	}

	listers := s.listers[plural]
	for _, lister := range listers {
		var (
			obj any
			err error
		)
		if namespace != "" {
			obj, err = lister.ByNamespace(namespace).Get(name)
		} else {
			obj, err = lister.Get(name)
		}
		if err == nil && obj != nil {
			if u, ok := obj.(*unstructured.Unstructured); ok {
				return u.DeepCopy(), true
			}
		}
	}
	return nil, false
}

func sortUnstructured(items []*unstructured.Unstructured) {
	sort.Slice(items, func(i, j int) bool {
		ni, nj := items[i].GetNamespace(), items[j].GetNamespace()
		if ni != nj {
			return ni < nj
		}
		return items[i].GetName() < items[j].GetName()
	})
}
