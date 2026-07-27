package k8s

import (
	"context"
	"fmt"
	"time"

	appsv1 "k8s.io/api/apps/v1"
	corev1 "k8s.io/api/core/v1"
)

// ModelDetail aggregates pods, deployments, events, and Helm values for one model.
type ModelDetail struct {
	Summary     ModelSummary       `json:"summary"`
	Deployments []DeploymentInfo   `json:"deployments"`
	Pods        []PodInfo          `json:"pods"`
	Events      []corev1.Event     `json:"events"`
	Values      map[string]any     `json:"values,omitempty"`
}

// DeploymentInfo summarizes replica readiness for a model Deployment.
type DeploymentInfo struct {
	Name         string `json:"name"`
	Replicas     int32  `json:"replicas"`
	Ready        int32  `json:"ready"`
	Available    int32  `json:"available"`
}

// PodInfo summarizes one Pod backing a model release.
type PodInfo struct {
	Name      string            `json:"name"`
	Phase     string            `json:"phase"`
	Ready     bool              `json:"ready"`
	Restarts  int32             `json:"restarts"`
	Node      string            `json:"node,omitempty"`
	StartedAt *time.Time        `json:"startedAt,omitempty"`
	Labels    map[string]string `json:"labels,omitempty"`
}

// DiscoverModelWorkloads finds vLLM / model-server Deployments that were not
// necessarily installed by llm-d-gui (e.g. guide-based or helm installs).
func (c *Client) DiscoverModelWorkloads(ctx context.Context, namespace string) ([]ModelSummary, error) {
	deployments, err := c.ListDeploymentsByLabel(ctx, namespace, "")
	if err != nil || deployments == nil {
		return nil, err
	}
	var out []ModelSummary
	for _, d := range deployments.Items {
		name := d.Name
		role := d.Labels["llm-d.ai/role"]
		// Skip control-plane pieces
		if role == "router" || role == "epp" || contains(name, "epp") || contains(name, "router") ||
			contains(name, "redis") || contains(name, "grafana") || contains(name, "prometheus") ||
			contains(name, "benchmark") {
			continue
		}
		looksLikeModel := role == "model-server" || role == "decode" || role == "prefill" ||
			contains(name, "vllm") || contains(name, "decode") ||
			contains(name, "prefill") || contains(name, "model") ||
			contains(name, "sglang") || labelHas(d.Labels, "llm-d.ai") ||
			(labelHas(d.Labels, "app.kubernetes.io/component") &&
				(d.Labels["app.kubernetes.io/component"] == "model-server" ||
					d.Labels["app.kubernetes.io/component"] == "decode" ||
					d.Labels["app.kubernetes.io/component"] == "prefill"))
		if !looksLikeModel {
			for _, ctr := range d.Spec.Template.Spec.Containers {
				if contains(ctr.Name, "vllm") || contains(ctr.Image, "vllm") || contains(ctr.Image, "sglang") {
					looksLikeModel = true
					break
				}
			}
		}
		if !looksLikeModel {
			continue
		}
		selector := LabelSelectorForRelease(name)
		if d.Spec.Selector != nil && len(d.Spec.Selector.MatchLabels) > 0 {
			parts := make([]string, 0, len(d.Spec.Selector.MatchLabels))
			for k, v := range d.Spec.Selector.MatchLabels {
				parts = append(parts, fmt.Sprintf("%s=%s", k, v))
			}
			if len(parts) > 0 {
				selector = parts[0]
				for i := 1; i < len(parts); i++ {
					selector += "," + parts[i]
				}
			}
		}
		pods, _ := c.ListPodsByLabel(ctx, namespace, selector)
		modelName := name
		if m, ok := d.Labels["llm-d.ai/model"]; ok {
			modelName = m
		} else if m, ok := d.Labels["model"]; ok {
			modelName = m
		} else if pods != nil {
			for _, p := range pods.Items {
				if m, ok := p.Labels["llm-d.ai/model"]; ok {
					modelName = m
					break
				}
			}
		}
		out = append(out, ModelSummary{
			Name:      name,
			Namespace: namespace,
			PresetID:  "discovered",
			ModelName: modelName,
			Status:    DeriveModelStatus(pods),
			Replicas:  d.Status.Replicas,
			Ready:     d.Status.ReadyReplicas,
			UpdatedAt: d.CreationTimestamp.Time,
			Labels:    d.Labels,
		})
	}
	return out, nil
}

func labelHas(labels map[string]string, prefixOrKey string) bool {
	if labels == nil {
		return false
	}
	if _, ok := labels[prefixOrKey]; ok {
		return true
	}
	for k := range labels {
		if len(k) >= len(prefixOrKey) && k[:len(prefixOrKey)] == prefixOrKey {
			return true
		}
	}
	return false
}

// EnrichModel loads deployments, pods, and events for a ModelSummary.
func (c *Client) EnrichModel(ctx context.Context, namespace, name string, summary ModelSummary) (*ModelDetail, error) {
	detail := &ModelDetail{Summary: summary}
	selector := LabelSelectorForRelease(name)

	deployments, err := c.ListDeploymentsByLabel(ctx, namespace, selector)
	if err == nil && deployments != nil {
		for _, d := range deployments.Items {
			detail.Deployments = append(detail.Deployments, deploymentToInfo(d))
		}
	}

	pods, err := c.ListPodsByLabel(ctx, namespace, selector)
	if err == nil && pods != nil {
		for _, p := range pods.Items {
			detail.Pods = append(detail.Pods, podToInfo(p))
		}
		detail.Summary.Status = DeriveModelStatus(pods)
		detail.Summary.Ready = countReadyPods(pods)
	}

	events, err := c.ListEvents(ctx, namespace, fmt.Sprintf("involvedObject.name=%s", name))
	if err == nil && events != nil {
		detail.Events = events.Items
	}

	return detail, nil
}

func deploymentToInfo(d appsv1.Deployment) DeploymentInfo {
	return DeploymentInfo{
		Name:      d.Name,
		Replicas:  d.Status.Replicas,
		Ready:     d.Status.ReadyReplicas,
		Available: d.Status.AvailableReplicas,
	}
}

func podToInfo(p corev1.Pod) PodInfo {
	ready := false
	restarts := int32(0)
	for _, cs := range p.Status.ContainerStatuses {
		if cs.Ready {
			ready = true
		}
		restarts += cs.RestartCount
	}
	info := PodInfo{
		Name:     p.Name,
		Phase:    string(p.Status.Phase),
		Ready:    ready,
		Restarts: restarts,
		Node:     p.Spec.NodeName,
		Labels:   p.Labels,
	}
	if p.Status.StartTime != nil {
		t := p.Status.StartTime.Time
		info.StartedAt = &t
	}
	return info
}

func countReadyPods(pods *corev1.PodList) int32 {
	var ready int32
	for _, p := range pods.Items {
		allReady := true
		for _, cs := range p.Status.ContainerStatuses {
			if !cs.Ready {
				allReady = false
			}
		}
		if allReady && p.Status.Phase == corev1.PodRunning {
			ready++
		}
	}
	return ready
}

// ListRoutingResources lists routing CRs (objectives or models) as generic maps.
func (c *Client) ListRoutingResources(ctx context.Context, namespace string) ([]map[string]any, error) {
	gvk := c.Registry.RoutingGVK()
	list, err := c.ListCustomResources(ctx, gvk, namespace)
	if err != nil {
		return nil, err
	}
	var result []map[string]any
	for _, item := range list.Items {
		result = append(result, item.Object)
	}
	return result, nil
}

// ListPoolImports lists InferencePoolImport CRs in the namespace.
func (c *Client) ListPoolImports(ctx context.Context, namespace string) ([]map[string]any, error) {
	list, err := c.ListCustomResources(ctx, InferencePoolImportGVK, namespace)
	if err != nil {
		return []map[string]any{}, nil
	}
	var result []map[string]any
	for _, item := range list.Items {
		result = append(result, item.Object)
	}
	return result, nil
}
