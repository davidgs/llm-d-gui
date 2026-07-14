package k8s

import (
	"context"
	"fmt"
	"time"

	appsv1 "k8s.io/api/apps/v1"
	corev1 "k8s.io/api/core/v1"
)

type ModelDetail struct {
	Summary     ModelSummary       `json:"summary"`
	Deployments []DeploymentInfo   `json:"deployments"`
	Pods        []PodInfo          `json:"pods"`
	Events      []corev1.Event     `json:"events"`
	Values      map[string]any     `json:"values,omitempty"`
}

type DeploymentInfo struct {
	Name         string `json:"name"`
	Replicas     int32  `json:"replicas"`
	Ready        int32  `json:"ready"`
	Available    int32  `json:"available"`
}

type PodInfo struct {
	Name      string            `json:"name"`
	Phase     string            `json:"phase"`
	Ready     bool              `json:"ready"`
	Restarts  int32             `json:"restarts"`
	Node      string            `json:"node,omitempty"`
	StartedAt *time.Time        `json:"startedAt,omitempty"`
	Labels    map[string]string `json:"labels,omitempty"`
}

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
