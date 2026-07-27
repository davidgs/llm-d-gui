package k8s

import (
	"context"
	"fmt"
	"time"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
)

// ComponentHealth describes one row in a namespace health report.
type ComponentHealth struct {
	Name    string `json:"name"`
	Status  string `json:"status"`
	Message string `json:"message,omitempty"`
}

// HealthReport is the JSON payload for GET .../health.
type HealthReport struct {
	Overall    string            `json:"overall"`
	Namespace  string            `json:"namespace"`
	Components []ComponentHealth `json:"components"`
	CheckedAt  time.Time         `json:"checkedAt"`
}

// CheckHealth evaluates GAIE CRDs, pools, router/EPP, gateway, and HF token in a namespace.
func (c *Client) CheckHealth(ctx context.Context, namespace, infraRelease string) (*HealthReport, error) {
	report := &HealthReport{
		Namespace:  namespace,
		CheckedAt:  time.Now().UTC(),
		Components: []ComponentHealth{},
	}

	hasPool := false
	hasEPP := false
	hasGAIE := false

	// GAIE CRDs — required for llm-d routing primitives
	hasGAIE = c.Registry.CheckCRDInstalled(ctx, InferencePoolGVK.Group, InferencePoolGVK.Version, InferencePoolGVK.Plural)
	if hasGAIE {
		report.Components = append(report.Components, ComponentHealth{
			Name: "GAIE CRDs", Status: "ready",
		})
	} else {
		// Older alpha CRDs may still be present
		hasGAIE = c.Registry.CheckCRDInstalled(ctx, "inference.networking.x-k8s.io", "v1alpha2", "inferencepools")
		if hasGAIE {
			report.Components = append(report.Components, ComponentHealth{
				Name: "GAIE CRDs", Status: "ready", Message: "legacy inference.networking.x-k8s.io/v1alpha2",
			})
		} else {
			report.Components = append(report.Components, ComponentHealth{
				Name: "GAIE CRDs", Status: "missing", Message: "Gateway API Inference Extension CRDs not installed",
			})
		}
	}

	// InferencePool — strong signal that llm-d is deployed in this namespace
	pools, err := c.ListCustomResources(ctx, InferencePoolGVK, namespace)
	if err != nil || len(pools.Items) == 0 {
		// Try legacy API group
		legacyPools, lerr := c.ListCustomResources(ctx, GVK{
			Group: "inference.networking.x-k8s.io", Version: "v1alpha2", Kind: "InferencePool", Plural: "inferencepools",
		}, namespace)
		if lerr == nil && len(legacyPools.Items) > 0 {
			hasPool = true
			report.Components = append(report.Components, ComponentHealth{
				Name: "InferencePool", Status: "ready",
				Message: fmt.Sprintf("%d pool(s) found (legacy API)", len(legacyPools.Items)),
			})
		} else {
			report.Components = append(report.Components, ComponentHealth{
				Name: "InferencePool", Status: "missing", Message: "No InferencePool resources found in this namespace",
			})
		}
	} else {
		hasPool = true
		report.Components = append(report.Components, ComponentHealth{
			Name: "InferencePool", Status: "ready", Message: fmt.Sprintf("%d pool(s) found", len(pools.Items)),
		})
	}

	// Router / EPP deployments
	deployments, err := c.ListDeploymentsByLabel(ctx, namespace, "app.kubernetes.io/part-of=llm-d")
	if err != nil || deployments == nil || len(deployments.Items) == 0 {
		deployments, _ = c.ListDeploymentsByLabel(ctx, namespace, "")
	}
	if deployments != nil {
		for _, d := range deployments.Items {
			if contains(d.Name, "epp") || contains(d.Name, "router") {
				hasEPP = true
				status := "ready"
				if d.Status.Replicas > 0 && d.Status.ReadyReplicas < d.Status.Replicas {
					status = "degraded"
				}
				report.Components = append(report.Components, ComponentHealth{
					Name: d.Name, Status: status,
					Message: fmt.Sprintf("%d/%d replicas ready", d.Status.ReadyReplicas, d.Status.Replicas),
				})
			}
		}
	}
	if !hasEPP {
		report.Components = append(report.Components, ComponentHealth{
			Name: "Router/EPP", Status: "missing", Message: "No router or EPP deployment detected in this namespace",
		})
	}

	// Gateway API Gateway is optional — standalone llm-d router embeds a proxy
	gateways, err := c.ListCustomResources(ctx, GatewayGVK, namespace)
	if err != nil || len(gateways.Items) == 0 {
		status := "warning"
		msg := "No Gateway CR in this namespace (OK for standalone router/EPP mode)"
		if !hasEPP {
			status = "missing"
			msg = "No Gateway resources found"
		}
		report.Components = append(report.Components, ComponentHealth{
			Name: "Gateway", Status: status, Message: msg,
		})
	} else {
		report.Components = append(report.Components, ComponentHealth{
			Name: "Gateway", Status: "ready", Message: fmt.Sprintf("%d gateway(s) found", len(gateways.Items)),
		})
	}

	// HTTPRoute — useful signal when Gateway is present or shared
	routes, err := c.ListCustomResources(ctx, HTTPRouteGVK, namespace)
	if err == nil && len(routes.Items) > 0 {
		report.Components = append(report.Components, ComponentHealth{
			Name: "HTTPRoute", Status: "ready", Message: fmt.Sprintf("%d route(s) found", len(routes.Items)),
		})
	}

	// HF token — warning only; secret name varies by install
	_, err = c.Clientset.CoreV1().Secrets(namespace).Get(ctx, "llm-d-hf-token", metav1.GetOptions{})
	if err != nil {
		// Look for any secret with hf/huggingface in the name
		secrets, serr := c.Clientset.CoreV1().Secrets(namespace).List(ctx, metav1.ListOptions{})
		foundAlt := false
		if serr == nil {
			for _, s := range secrets.Items {
				n := s.Name
				if contains(n, "hf") || contains(n, "huggingface") || contains(n, "hugging-face") {
					foundAlt = true
					report.Components = append(report.Components, ComponentHealth{
						Name: "HF Token Secret", Status: "ready",
						Message: fmt.Sprintf("found %s (not llm-d-hf-token)", n),
					})
					break
				}
			}
		}
		if !foundAlt {
			report.Components = append(report.Components, ComponentHealth{
				Name: "HF Token Secret", Status: "warning",
				Message: "llm-d-hf-token secret not found (optional if models are already loaded)",
			})
		}
	} else {
		report.Components = append(report.Components, ComponentHealth{
			Name: "HF Token Secret", Status: "ready",
		})
	}

	// Overall: not_installed only when core llm-d pieces are absent
	// Core = GAIE CRDs AND (InferencePool OR EPP)
	report.Overall = "ready"
	if !hasGAIE && !hasPool && !hasEPP {
		report.Overall = "not_installed"
	} else if !hasGAIE || (!hasPool && !hasEPP) {
		report.Overall = "not_installed"
	} else {
		for _, comp := range report.Components {
			if comp.Status == "degraded" || comp.Status == "missing" {
				report.Overall = "degraded"
				break
			}
			// Optional Gateway warning (standalone router/EPP) should not fail the rollup.
			if comp.Status == "warning" && comp.Name != "Gateway" {
				report.Overall = "degraded"
				break
			}
		}
	}

	_ = infraRelease
	return report, nil
}

func contains(s, sub string) bool {
	return len(s) >= len(sub) && (s == sub || len(sub) == 0 ||
		(s != "" && sub != "" && findSubstring(s, sub)))
}

func findSubstring(s, sub string) bool {
	for i := 0; i <= len(s)-len(sub); i++ {
		if s[i:i+len(sub)] == sub {
			return true
		}
	}
	return false
}
