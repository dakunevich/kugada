package k8s

import (
	"context"
	"testing"

	authorizationv1 "k8s.io/api/authorization/v1"
	apiextensionsv1 "k8s.io/apiextensions-apiserver/pkg/apis/apiextensions/v1"
	apiextensionsfake "k8s.io/apiextensions-apiserver/pkg/client/clientset/clientset/fake"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/runtime/schema"
	fakediscovery "k8s.io/client-go/discovery/fake"
	k8sfake "k8s.io/client-go/kubernetes/fake"
	k8stesting "k8s.io/client-go/testing"
)

func makeGatewayCRD(plural, kind string, versions []string, bundle, channel string) *apiextensionsv1.CustomResourceDefinition {
	crdVersions := make([]apiextensionsv1.CustomResourceDefinitionVersion, 0, len(versions))
	for _, v := range versions {
		crdVersions = append(crdVersions, apiextensionsv1.CustomResourceDefinitionVersion{
			Name:   v,
			Served: true,
		})
	}
	annotations := map[string]string{}
	if bundle != "" {
		annotations[BundleVersionAnnotation] = bundle
	}
	if channel != "" {
		annotations[ChannelAnnotation] = channel
	}
	return &apiextensionsv1.CustomResourceDefinition{
		ObjectMeta: metav1.ObjectMeta{
			Name:        plural + "." + GatewayAPIGroup,
			Annotations: annotations,
		},
		Spec: apiextensionsv1.CustomResourceDefinitionSpec{
			Group: GatewayAPIGroup,
			Names: apiextensionsv1.CustomResourceDefinitionNames{
				Plural: plural,
				Kind:   kind,
			},
			Versions: crdVersions,
		},
	}
}

func allowAllSSAR(client *k8sfake.Clientset, deniedResources map[string]bool) {
	client.PrependReactor("create", "selfsubjectaccessreviews", func(action k8stesting.Action) (bool, runtime.Object, error) {
		createAction := action.(k8stesting.CreateAction)
		sar := createAction.GetObject().(*authorizationv1.SelfSubjectAccessReview)
		allowed := !deniedResources[sar.Spec.ResourceAttributes.Resource]
		sar.Status.Allowed = allowed
		return true, sar, nil
	})
}

func TestDiscoverFromCRDsPreferredVersions(t *testing.T) {
	ext := apiextensionsfake.NewSimpleClientset(
		makeGatewayCRD("gatewayclasses", "GatewayClass", []string{"v1beta1", "v1"}, "v1.2.1", "experimental"),
		makeGatewayCRD("gateways", "Gateway", []string{"v1beta1", "v1"}, "v1.2.1", "experimental"),
		makeGatewayCRD("httproutes", "HTTPRoute", []string{"v1"}, "", ""),
		makeGatewayCRD("tlsroutes", "TLSRoute", []string{"v1alpha2", "v1alpha3"}, "", ""),
		makeGatewayCRD("referencegrants", "ReferenceGrant", []string{"v1beta1"}, "", ""),
	)
	typed := k8sfake.NewSimpleClientset()
	allowAllSSAR(typed, nil)

	info := Discover(context.Background(), ext, typed.Discovery(), typed, DiscoveryOptions{
		EnableEndpointSlices: true,
	})

	if !info.GatewayAPIInstalled {
		t.Fatal("expected GatewayAPIInstalled = true")
	}
	if info.BundleVersion != "v1.2.1" || info.Channel != "experimental" {
		t.Errorf("bundle=%q channel=%q, want v1.2.1 / experimental", info.BundleVersion, info.Channel)
	}
	if info.RBACScope != "cluster" {
		t.Errorf("RBACScope = %q, want cluster", info.RBACScope)
	}
	if !info.EndpointSlicesEnabled || !info.EventsReadable {
		t.Errorf("expected EndpointSlicesEnabled & EventsReadable true, got %+v", info)
	}
	if got := info.GVRs["gateways"].Version; got != "v1" {
		t.Errorf("gateways preferred version = %q, want v1", got)
	}
	if got := info.GVRs["tlsroutes"].Version; got != "v1alpha3" {
		t.Errorf("tlsroutes preferred version = %q, want v1alpha3", got)
	}
	if got := info.GVRs["referencegrants"].Version; got != "v1beta1" {
		t.Errorf("referencegrants preferred version = %q, want v1beta1", got)
	}
	if _, ok := info.GVRs["tcproutes"]; ok {
		t.Errorf("tcproutes should not be marked available when CRD is absent")
	}
}

func TestDiscoverFallbackToAPIsOnCRD403AndStrictNamespaceRBAC(t *testing.T) {
	ext := apiextensionsfake.NewSimpleClientset()
	ext.PrependReactor("list", "customresourcedefinitions", func(_ k8stesting.Action) (bool, runtime.Object, error) {
		return true, nil, apierrors.NewForbidden(
			schema.GroupResource{Group: "apiextensions.k8s.io", Resource: "customresourcedefinitions"},
			"",
			nil,
		)
	})

	typed := k8sfake.NewSimpleClientset()
	fakeDisc := typed.Discovery().(*fakediscovery.FakeDiscovery)
	fakeDisc.Resources = []*metav1.APIResourceList{
		{
			GroupVersion: GatewayAPIGroup + "/v1",
			APIResources: []metav1.APIResource{
				{Name: "gateways", Kind: "Gateway"},
				{Name: "gateways/status", Kind: "Gateway"},
				{Name: "httproutes", Kind: "HTTPRoute"},
			},
		},
		{
			GroupVersion: GatewayAPIGroup + "/v1beta1",
			APIResources: []metav1.APIResource{
				{Name: "referencegrants", Kind: "ReferenceGrant"},
			},
		},
	}

	// Simulate strict namespace-scoped RBAC: no cluster-scoped gatewayclasses/namespaces, no events, no endpointslices.
	allowAllSSAR(typed, map[string]bool{
		"gatewayclasses": true,
		"namespaces":     true,
		"events":         true,
		"endpointslices": true,
	})

	info := Discover(context.Background(), ext, fakeDisc, typed, DiscoveryOptions{
		WatchNamespaces:      []string{"team-a"},
		EnableEndpointSlices: true,
	})

	if !info.UsedAPIsFallback {
		t.Error("expected UsedAPIsFallback = true when CRD list returns 403")
	}
	if !info.GatewayAPIInstalled {
		t.Fatal("expected GatewayAPIInstalled = true via /apis fallback")
	}
	if info.GVRs["httproutes"].Version != "v1" {
		t.Errorf("httproutes version = %q, want v1", info.GVRs["httproutes"].Version)
	}
	if info.GVRs["referencegrants"].Version != "v1beta1" {
		t.Errorf("referencegrants version = %q, want v1beta1", info.GVRs["referencegrants"].Version)
	}
	if info.RBACScope != "namespaced" {
		t.Errorf("RBACScope = %q, want namespaced", info.RBACScope)
	}
	if info.GatewayClassReadable || info.NamespacesReadable || info.EventsReadable || info.EndpointSlicesEnabled {
		t.Errorf("expected restricted RBAC flags to be false, got %+v", info)
	}
}
