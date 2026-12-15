package k8s

import (
	"context"
	"log/slog"
	"sort"
	"strings"

	authorizationv1 "k8s.io/api/authorization/v1"
	apiextensionsv1 "k8s.io/apiextensions-apiserver/pkg/apis/apiextensions/v1"
	apiextensionsclient "k8s.io/apiextensions-apiserver/pkg/client/clientset/clientset"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime/schema"
	"k8s.io/client-go/discovery"
	"k8s.io/client-go/kubernetes"
)

// Gateway API group and CRD bundle metadata annotation constants.
const (
	GatewayAPIGroup         = "gateway.networking.k8s.io"
	BundleVersionAnnotation = "gateway.networking.k8s.io/bundle-version"
	ChannelAnnotation       = "gateway.networking.k8s.io/channel"
)

// ResourceSpec describes a known Gateway API resource kind and its preferred version order.
type ResourceSpec struct {
	Plural           string
	Kind             string
	ClusterScoped    bool
	PreferredVersion []string
}

// GatewayAPIResources lists all Gateway API kinds supported by Kugada v1.0.
var GatewayAPIResources = []ResourceSpec{
	{Plural: "gatewayclasses", Kind: "GatewayClass", ClusterScoped: true, PreferredVersion: []string{"v1", "v1beta1"}},
	{Plural: "gateways", Kind: "Gateway", ClusterScoped: false, PreferredVersion: []string{"v1", "v1beta1"}},
	{Plural: "httproutes", Kind: "HTTPRoute", ClusterScoped: false, PreferredVersion: []string{"v1", "v1beta1"}},
	{Plural: "grpcroutes", Kind: "GRPCRoute", ClusterScoped: false, PreferredVersion: []string{"v1", "v1alpha2"}},
	{Plural: "tlsroutes", Kind: "TLSRoute", ClusterScoped: false, PreferredVersion: []string{"v1", "v1alpha3", "v1alpha2"}},
	{Plural: "tcproutes", Kind: "TCPRoute", ClusterScoped: false, PreferredVersion: []string{"v1", "v1alpha2"}},
	{Plural: "referencegrants", Kind: "ReferenceGrant", ClusterScoped: false, PreferredVersion: []string{"v1", "v1beta1"}},
}

// Core GVRs always used alongside Gateway API.
var (
	ServiceGVR       = schema.GroupVersionResource{Group: "", Version: "v1", Resource: "services"}
	NamespaceGVR     = schema.GroupVersionResource{Group: "", Version: "v1", Resource: "namespaces"}
	EndpointSliceGVR = schema.GroupVersionResource{Group: "discovery.k8s.io", Version: "v1", Resource: "endpointslices"}
)

// DiscoveredResource matches #/components/schemas/DiscoveredResource in api/openapi.yaml.
type DiscoveredResource struct {
	Group     string `json:"group"`
	Version   string `json:"version"`
	Kind      string `json:"kind"`
	Plural    string `json:"plural"`
	Available bool   `json:"available"`
}

// DiscoveryInfo contains discovered Gateway API metadata and effective RBAC capabilities.
type DiscoveryInfo struct {
	GatewayAPIInstalled   bool                                  `json:"gatewayApiInstalled"`
	BundleVersion         string                                `json:"bundleVersion,omitempty"`
	Channel               string                                `json:"channel,omitempty"`
	RBACScope             string                                `json:"rbacScope"` // "cluster" or "namespaced"
	WatchNamespaces       []string                              `json:"watchNamespaces"`
	Resources             []DiscoveredResource                  `json:"resources"`
	EndpointSlicesEnabled bool                                  `json:"endpointSlicesEnabled"`
	EventsReadable        bool                                  `json:"eventsReadable"`
	GatewayClassReadable  bool                                  `json:"-"`
	NamespacesReadable    bool                                  `json:"-"`
	GVRs                  map[string]schema.GroupVersionResource `json:"-"`
	UsedAPIsFallback      bool                                  `json:"-"`
}

// DiscoveryOptions configures cluster discovery behavior.
type DiscoveryOptions struct {
	WatchNamespaces      []string
	EnableEndpointSlices bool
	Logger               *slog.Logger
}

// Discover inspects installed Gateway API CRDs (falling back to /apis on 403)
// and probes effective read permissions for optional/cluster-scoped resources.
func Discover(
	ctx context.Context,
	extClient apiextensionsclient.Interface,
	discClient discovery.DiscoveryInterface,
	typedClient kubernetes.Interface,
	opts DiscoveryOptions,
) DiscoveryInfo {
	logger := opts.Logger
	if logger == nil {
		logger = slog.Default()
	}

	watchNS := make([]string, len(opts.WatchNamespaces))
	copy(watchNS, opts.WatchNamespaces)

	info := DiscoveryInfo{
		RBACScope:       "cluster",
		WatchNamespaces: watchNS,
		GVRs:            make(map[string]schema.GroupVersionResource),
	}
	if len(watchNS) > 0 {
		info.RBACScope = "namespaced"
	}

	servedVersions := make(map[string][]string) // plural -> versions

	// 1. Primary path: read CRDs to get bundle-version, channel, and served versions.
	crdOK := false
	if extClient != nil {
		crdList, err := extClient.ApiextensionsV1().CustomResourceDefinitions().List(ctx, metav1.ListOptions{})
		if err == nil {
			crdOK = true
			extractFromCRDs(crdList.Items, &info, servedVersions)
		} else {
			if apierrors.IsForbidden(err) {
				logger.Info("CRD list returned 403 Forbidden; falling back to /apis discovery")
			} else {
				logger.Warn("CRD list failed; falling back to /apis discovery", "error", err)
			}
		}
	}

	// 2. Fallback path: use /apis discovery when CRD listing is forbidden/unavailable or empty.
	if (!crdOK || len(servedVersions) == 0) && discClient != nil {
		info.UsedAPIsFallback = !crdOK
		extractFromAPIsDiscovery(discClient, servedVersions, logger)
	}

	// 3. Pick highest preferred version for each known Gateway API resource.
	resources := make([]DiscoveredResource, 0, len(GatewayAPIResources))
	for _, spec := range GatewayAPIResources {
		versions := servedVersions[spec.Plural]
		chosen := pickPreferredVersion(versions, spec.PreferredVersion)
		avail := chosen != ""
		if avail {
			info.GatewayAPIInstalled = true
			info.GVRs[spec.Plural] = schema.GroupVersionResource{
				Group:    GatewayAPIGroup,
				Version:  chosen,
				Resource: spec.Plural,
			}
		}
		resources = append(resources, DiscoveredResource{
			Group:     GatewayAPIGroup,
			Version:   chosen,
			Kind:      spec.Kind,
			Plural:    spec.Plural,
			Available: avail,
		})
	}
	info.Resources = resources

	// 4. Probe RBAC permissions for cluster-scoped and optional resources.
	probeNamespace := ""
	if len(watchNS) > 0 {
		probeNamespace = watchNS[0]
	}

	info.GatewayClassReadable = canListWatch(ctx, typedClient, GatewayAPIGroup, "gatewayclasses", "")
	info.NamespacesReadable = canListWatch(ctx, typedClient, "", "namespaces", "")
	info.EventsReadable = canListWatch(ctx, typedClient, "", "events", probeNamespace)
	if opts.EnableEndpointSlices {
		info.EndpointSlicesEnabled = canListWatch(ctx, typedClient, "discovery.k8s.io", "endpointslices", probeNamespace)
	}

	if !info.GatewayClassReadable || !info.NamespacesReadable {
		info.RBACScope = "namespaced"
	}

	return info
}

func extractFromCRDs(crds []apiextensionsv1.CustomResourceDefinition, info *DiscoveryInfo, served map[string][]string) {
	for i := range crds {
		crd := &crds[i]
		if crd.Spec.Group != GatewayAPIGroup {
			continue
		}
		if info.BundleVersion == "" && crd.Annotations[BundleVersionAnnotation] != "" {
			info.BundleVersion = crd.Annotations[BundleVersionAnnotation]
		}
		if info.Channel == "" && crd.Annotations[ChannelAnnotation] != "" {
			info.Channel = crd.Annotations[ChannelAnnotation]
		}
		plural := strings.ToLower(crd.Spec.Names.Plural)
		for _, v := range crd.Spec.Versions {
			if v.Served {
				served[plural] = append(served[plural], v.Name)
			}
		}
	}
}

func extractFromAPIsDiscovery(disc discovery.DiscoveryInterface, served map[string][]string, logger *slog.Logger) {
	groups, err := disc.ServerGroups()
	if err != nil {
		logger.Warn("failed to query /apis ServerGroups", "error", err)
		return
	}

	for _, g := range groups.Groups {
		if g.Name != GatewayAPIGroup {
			continue
		}
		for _, v := range g.Versions {
			resList, resErr := disc.ServerResourcesForGroupVersion(v.GroupVersion)
			if resErr != nil && resList == nil {
				logger.Debug("skipping groupVersion in /apis discovery", "groupVersion", v.GroupVersion, "error", resErr)
				continue
			}
			for _, r := range resList.APIResources {
				if strings.Contains(r.Name, "/") {
					continue // skip subresources like gateways/status
				}
				plural := strings.ToLower(r.Name)
				served[plural] = append(served[plural], v.Version)
			}
		}
	}
}

func pickPreferredVersion(available, preferredOrder []string) string {
	if len(available) == 0 {
		return ""
	}
	availSet := make(map[string]struct{}, len(available))
	for _, v := range available {
		availSet[v] = struct{}{}
	}
	for _, pref := range preferredOrder {
		if _, ok := availSet[pref]; ok {
			return pref
		}
	}
	// Deterministic fallback if an unknown newer version is served.
	sorted := append([]string(nil), available...)
	sort.Strings(sorted)
	return sorted[len(sorted)-1]
}

// canListWatch uses SelfSubjectAccessReview to verify read access without triggering informer error loops.
// If SSAR is not supported by the cluster/mock, it defaults to true (optimistic) and lets runtime handlers degrade on 403.
func canListWatch(ctx context.Context, typed kubernetes.Interface, group, resource, namespace string) bool {
	if typed == nil {
		return true
	}
	for _, verb := range []string{"list", "watch"} {
		sar := &authorizationv1.SelfSubjectAccessReview{
			Spec: authorizationv1.SelfSubjectAccessReviewSpec{
				ResourceAttributes: &authorizationv1.ResourceAttributes{
					Namespace: namespace,
					Verb:      verb,
					Group:     group,
					Resource:  resource,
				},
			},
		}
		res, err := typed.AuthorizationV1().SelfSubjectAccessReviews().Create(ctx, sar, metav1.CreateOptions{})
		if err != nil {
			// If SSAR endpoint itself is unavailable, stay optimistic rather than falsely hiding data.
			return true
		}
		if !res.Status.Allowed {
			return false
		}
	}
	return true
}
