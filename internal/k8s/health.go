package k8s

import (
	"context"
	"fmt"
	"time"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
)

type ComponentHealth struct {
	Name    string `json:"name"`
	Status  string `json:"status"`
	Message string `json:"message,omitempty"`
}

type HealthReport struct {
	Overall    string            `json:"overall"`
	Namespace  string            `json:"namespace"`
	Components []ComponentHealth `json:"components"`
	CheckedAt  time.Time         `json:"checkedAt"`
}

func (c *Client) CheckHealth(ctx context.Context, namespace, infraRelease string) (*HealthReport, error) {
	report := &HealthReport{
		Namespace:  namespace,
		CheckedAt:  time.Now().UTC(),
		Components: []ComponentHealth{},
	}

	gateways, err := c.ListCustomResources(ctx, GatewayGVK, namespace)
	if err != nil || len(gateways.Items) == 0 {
		report.Components = append(report.Components, ComponentHealth{
			Name: "Gateway", Status: "missing", Message: "No Gateway resources found",
		})
	} else {
		report.Components = append(report.Components, ComponentHealth{
			Name: "Gateway", Status: "ready", Message: fmt.Sprintf("%d gateway(s) found", len(gateways.Items)),
		})
	}

	pools, err := c.ListCustomResources(ctx, InferencePoolGVK, namespace)
	if err != nil || len(pools.Items) == 0 {
		report.Components = append(report.Components, ComponentHealth{
			Name: "InferencePool", Status: "missing", Message: "No InferencePool resources found",
		})
	} else {
		report.Components = append(report.Components, ComponentHealth{
			Name: "InferencePool", Status: "ready", Message: fmt.Sprintf("%d pool(s) found", len(pools.Items)),
		})
	}

	deployments, err := c.ListDeploymentsByLabel(ctx, namespace, "app.kubernetes.io/part-of=llm-d")
	if err != nil || deployments == nil || len(deployments.Items) == 0 {
		deployments, _ = c.ListDeploymentsByLabel(ctx, namespace, "")
	}
	eppFound := false
	if deployments != nil {
		for _, d := range deployments.Items {
			if contains(d.Name, "epp") || contains(d.Name, "router") {
				eppFound = true
				status := "ready"
				if d.Status.ReadyReplicas < d.Status.Replicas {
					status = "degraded"
				}
				report.Components = append(report.Components, ComponentHealth{
					Name: d.Name, Status: status,
					Message: fmt.Sprintf("%d/%d replicas ready", d.Status.ReadyReplicas, d.Status.Replicas),
				})
			}
		}
	}
	if !eppFound {
		report.Components = append(report.Components, ComponentHealth{
			Name: "Router/EPP", Status: "missing", Message: "No router or EPP deployment detected",
		})
	}

	_, err = c.Clientset.CoreV1().Secrets(namespace).Get(ctx, "llm-d-hf-token", metav1.GetOptions{})
	if err != nil {
		report.Components = append(report.Components, ComponentHealth{
			Name: "HF Token Secret", Status: "warning", Message: "llm-d-hf-token secret not found",
		})
	} else {
		report.Components = append(report.Components, ComponentHealth{
			Name: "HF Token Secret", Status: "ready",
		})
	}

	gaieInstalled := c.Registry.CheckCRDInstalled(ctx, InferencePoolGVK.Group, InferencePoolGVK.Version, InferencePoolGVK.Plural)
	if gaieInstalled {
		report.Components = append(report.Components, ComponentHealth{
			Name: "GAIE CRDs", Status: "ready",
		})
	} else {
		report.Components = append(report.Components, ComponentHealth{
			Name: "GAIE CRDs", Status: "missing", Message: "Gateway API Inference Extension CRDs not installed",
		})
	}

	report.Overall = "ready"
	for _, comp := range report.Components {
		if comp.Status == "missing" {
			report.Overall = "not_installed"
			break
		}
		if comp.Status == "degraded" || comp.Status == "warning" {
			if report.Overall == "ready" {
				report.Overall = "degraded"
			}
		}
	}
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
