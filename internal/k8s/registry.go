package k8s

import (
	"context"
	"fmt"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/client-go/discovery"
)

// GVK identifies a Kubernetes API resource for dynamic client calls.
type GVK struct {
	Group   string
	Version string
	Kind    string
	Plural  string
}

var (
	// InferencePoolGVK is the GAIE InferencePool resource (stable API).
	InferencePoolGVK = GVK{
		Group: "inference.networking.k8s.io", Version: "v1", Kind: "InferencePool", Plural: "inferencepools",
	}
	// InferenceObjectiveGVK is the GAIE InferenceObjective routing resource.
	InferenceObjectiveGVK = GVK{
		Group: "inference.networking.k8s.io", Version: "v1", Kind: "InferenceObjective", Plural: "inferenceobjectives",
	}
	// InferenceModelGVK is the legacy InferenceModel routing resource.
	InferenceModelGVK = GVK{
		Group: "inference.networking.x-k8s.io", Version: "v1alpha2", Kind: "InferenceModel", Plural: "inferencemodels",
	}
	// InferenceModelRewriteGVK is the llm-d model rewrite CRD.
	InferenceModelRewriteGVK = GVK{
		Group: "llm-d.ai", Version: "v1alpha2", Kind: "InferenceModelRewrite", Plural: "inferencemodelrewrites",
	}
	// InferencePoolImportGVK is the cross-cluster pool import CRD.
	InferencePoolImportGVK = GVK{
		Group: "inference.networking.x-k8s.io", Version: "v1alpha1", Kind: "InferencePoolImport", Plural: "inferencepoolimports",
	}
	// HTTPRouteGVK is the Gateway API HTTPRoute resource.
	HTTPRouteGVK = GVK{
		Group: "gateway.networking.k8s.io", Version: "v1", Kind: "HTTPRoute", Plural: "httproutes",
	}
	// GatewayGVK is the Gateway API Gateway resource.
	GatewayGVK = GVK{
		Group: "gateway.networking.k8s.io", Version: "v1", Kind: "Gateway", Plural: "gateways",
	}
)

// Registry tracks which inference and Gateway API resources exist on the cluster.
type Registry struct {
	discovery discovery.DiscoveryInterface
	available map[string]bool
}

// NewRegistry constructs a Registry that probes the API server on Discover.
func NewRegistry(discovery discovery.DiscoveryInterface) *Registry {
	return &Registry{discovery: discovery, available: map[string]bool{}}
}

// Discover records available inference API resources from the discovery client.
func (r *Registry) Discover(ctx context.Context) error {
	resources, err := r.discovery.ServerResourcesForGroupVersion("inference.networking.k8s.io/v1")
	if err == nil {
		for _, res := range resources.APIResources {
			r.available[res.Name] = true
		}
	}
	legacy, err := r.discovery.ServerResourcesForGroupVersion("inference.networking.x-k8s.io/v1alpha2")
	if err == nil {
		for _, res := range legacy.APIResources {
			r.available[res.Name] = true
		}
	}
	return nil
}

// RoutingGVK returns InferenceObjective or InferenceModel depending on cluster support.
func (r *Registry) RoutingGVK() GVK {
	if r.available["inferenceobjectives"] {
		return InferenceObjectiveGVK
	}
	if r.available["inferencemodels"] {
		return InferenceModelGVK
	}
	return InferenceObjectiveGVK
}

// HasCRD reports whether the given resource plural was seen during Discover.
func (r *Registry) HasCRD(plural string) bool {
	return r.available[plural]
}

// ListCRDs returns a coarse list of routing-related CRD plurals (best-effort).
func (r *Registry) ListCRDs(ctx context.Context) ([]string, error) {
	apiGroups, err := r.discovery.ServerGroups()
	if err != nil {
		return nil, err
	}
	var crds []string
	for _, g := range apiGroups.Groups {
		if g.Name == "apiextensions.k8s.io" {
			resources, err := r.discovery.ServerResourcesForGroupVersion("apiextensions.k8s.io/v1")
			if err != nil {
				continue
			}
			for _, res := range resources.APIResources {
				if res.Name == "customresourcedefinitions" {
					continue
				}
			}
		}
	}
	_ = crds
	_, err = r.discovery.ServerVersion()
	if err != nil {
		return nil, fmt.Errorf("discover cluster version: %w", err)
	}
	return []string{"inferencepools", "gateways", "httproutes"}, nil
}

// CheckCRDInstalled probes the API server for a specific group/version/plural.
func (r *Registry) CheckCRDInstalled(ctx context.Context, group, version, plural string) bool {
	gv := fmt.Sprintf("%s/%s", group, version)
	resources, err := r.discovery.ServerResourcesForGroupVersion(gv)
	if err != nil {
		return false
	}
	for _, res := range resources.APIResources {
		if res.Name == plural {
			return true
		}
	}
	return false
}

// HasLWS reports whether LeaderWorkerSet CRDs are registered on the cluster.
func (r *Registry) HasLWS(ctx context.Context) bool {
	_, err := r.discovery.ServerResourcesForGroupVersion("leaderworkerset.x-k8s.io/v1")
	return err == nil
}

// CRDCheck is one bootstrap preflight CRD probe result.
type CRDCheck struct {
	Name    string `json:"name"`
	Group   string `json:"group"`
	Version string `json:"version"`
	Plural  string `json:"plural"`
	Found   bool   `json:"found"`
}

// PreflightCRDs runs standard llm-d bootstrap CRD checks.
func (r *Registry) PreflightCRDs(ctx context.Context) []CRDCheck {
	checks := []CRDCheck{
		{Name: "Gateway API", Group: "gateway.networking.k8s.io", Version: "v1", Plural: "gateways"},
		{Name: "GAIE InferencePool", Group: "inference.networking.k8s.io", Version: "v1", Plural: "inferencepools"},
		{Name: "GAIE InferenceObjective", Group: "inference.networking.k8s.io", Version: "v1", Plural: "inferenceobjectives"},
		{Name: "LeaderWorkerSet", Group: "leaderworkerset.x-k8s.io", Version: "v1", Plural: "leaderworkersets"},
	}
	for i := range checks {
		checks[i].Found = r.CheckCRDInstalled(ctx, checks[i].Group, checks[i].Version, checks[i].Plural)
	}
	return checks
}

// ListNamespaces is a stub that returns allowed when provided (legacy helper).
func ListNamespaces(ctx context.Context, clientset interface {
	CoreV1() interface {
		Namespaces() interface {
			List(ctx context.Context, opts metav1.ListOptions) (interface{}, error)
		}
	}
}, allowed []string) ([]string, error) {
	_ = ctx
	_ = clientset
	_ = allowed
	return allowed, nil
}
