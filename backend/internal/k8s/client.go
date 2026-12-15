// Package k8s handles Kubernetes client setup, Gateway API CRD discovery, and read-only Informer caching.
package k8s

import (
	"fmt"
	"os"
	"path/filepath"

	apiextensionsclient "k8s.io/apiextensions-apiserver/pkg/client/clientset/clientset"
	"k8s.io/client-go/discovery"
	"k8s.io/client-go/dynamic"
	"k8s.io/client-go/kubernetes"
	"k8s.io/client-go/rest"
	"k8s.io/client-go/tools/clientcmd"
)

// Clients bundles the Kubernetes clients used by Kugada's discovery and Informer store.
type Clients struct {
	Config        *rest.Config
	Typed         kubernetes.Interface
	Dynamic       dynamic.Interface
	Discovery     discovery.DiscoveryInterface
	APIExtensions apiextensionsclient.Interface
}

// NewClients builds Kubernetes clients from explicit kubeconfig, in-cluster config,
// or the default ~/.kube/config file.
func NewClients(kubeconfigPath, version string) (*Clients, error) {
	cfg, err := buildRESTConfig(kubeconfigPath)
	if err != nil {
		return nil, fmt.Errorf("build kubernetes config: %w", err)
	}

	cfg.QPS = 50
	cfg.Burst = 100
	if version != "" {
		cfg.UserAgent = "kugada/" + version
	} else {
		cfg.UserAgent = "kugada"
	}

	return NewClientsFromConfig(cfg)
}

// NewClientsFromConfig constructs Clients from an existing *rest.Config (useful for envtest).
func NewClientsFromConfig(cfg *rest.Config) (*Clients, error) {
	typed, err := kubernetes.NewForConfig(cfg)
	if err != nil {
		return nil, fmt.Errorf("create typed kubernetes client: %w", err)
	}
	dyn, err := dynamic.NewForConfig(cfg)
	if err != nil {
		return nil, fmt.Errorf("create dynamic kubernetes client: %w", err)
	}
	ext, err := apiextensionsclient.NewForConfig(cfg)
	if err != nil {
		return nil, fmt.Errorf("create apiextensions client: %w", err)
	}

	return &Clients{
		Config:        cfg,
		Typed:         typed,
		Dynamic:       dyn,
		Discovery:     typed.Discovery(),
		APIExtensions: ext,
	}, nil
}

func buildRESTConfig(kubeconfigPath string) (*rest.Config, error) {
	if kubeconfigPath != "" {
		return clientcmd.BuildConfigFromFlags("", kubeconfigPath)
	}

	if cfg, err := rest.InClusterConfig(); err == nil {
		return cfg, nil
	}

	home, err := os.UserHomeDir()
	if err == nil {
		defaultPath := filepath.Join(home, ".kube", "config")
		if _, statErr := os.Stat(defaultPath); statErr == nil {
			return clientcmd.BuildConfigFromFlags("", defaultPath)
		}
	}

	loadingRules := clientcmd.NewDefaultClientConfigLoadingRules()
	return clientcmd.NewNonInteractiveDeferredLoadingClientConfig(
		loadingRules,
		&clientcmd.ConfigOverrides{},
	).ClientConfig()
}
