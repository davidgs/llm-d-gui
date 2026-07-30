// Package k8s wraps the Kubernetes client-go API for llm-d cluster operations,
// custom resources, model discovery, health checks, and bootstrap helpers.
package k8s

import (
	"context"
	"fmt"
	"io"
	"path/filepath"
	"strings"
	"time"

	appsv1 "k8s.io/api/apps/v1"
	corev1 "k8s.io/api/core/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/runtime/schema"
	"k8s.io/client-go/dynamic"
	"k8s.io/client-go/kubernetes"
	"k8s.io/client-go/rest"
	"k8s.io/client-go/tools/clientcmd"
	"k8s.io/client-go/util/homedir"
)

// ManagedByLabel is the label key marking resources created by llm-d-gui.
const ManagedByLabel = "llm-d.ai/managed-by"
// ManagedByValue is the label value for llm-d-gui-managed resources.
const ManagedByValue = "llm-d-gui"
// PresetLabel stores the preset ID on Helm-managed model releases.
const PresetLabel = "llm-d.ai/preset-id"

// Client provides typed and dynamic Kubernetes API access plus CRD discovery.
type Client struct {
	Clientset kubernetes.Interface
	Dynamic   dynamic.Interface
	Registry  *Registry
}

// NewClient builds a Client from kubeconfig path, ~/.kube/config, or in-cluster config.
func NewClient(kubeconfig string) (*Client, error) {
	var cfg *rest.Config
	var err error
	if kubeconfig != "" {
		cfg, err = clientcmd.BuildConfigFromFlags("", kubeconfig)
	} else if home := homedir.HomeDir(); home != "" {
		cfg, err = clientcmd.BuildConfigFromFlags("", filepath.Join(home, ".kube", "config"))
	} else {
		cfg, err = rest.InClusterConfig()
	}
	if err != nil {
		cfg, err = rest.InClusterConfig()
		if err != nil {
			return nil, fmt.Errorf("build kubeconfig: %w", err)
		}
	}
	cs, err := kubernetes.NewForConfig(cfg)
	if err != nil {
		return nil, err
	}
	dyn, err := dynamic.NewForConfig(cfg)
	if err != nil {
		return nil, err
	}
	reg := NewRegistry(cs.Discovery())
	_ = reg.Discover(context.Background())
	return &Client{Clientset: cs, Dynamic: dyn, Registry: reg}, nil
}

// ListNamespaces returns allowed namespaces when configured, otherwise all cluster namespaces.
func (c *Client) ListNamespaces(ctx context.Context, allowed []string) ([]string, error) {
	if len(allowed) > 0 {
		return allowed, nil
	}
	list, err := c.Clientset.CoreV1().Namespaces().List(ctx, metav1.ListOptions{})
	if err != nil {
		return nil, err
	}
	var ns []string
	for _, item := range list.Items {
		ns = append(ns, item.Name)
	}
	return ns, nil
}

// ListCustomResources lists unstructured objects for the given GVK in a namespace.
func (c *Client) ListCustomResources(ctx context.Context, gvk GVK, namespace string) (*unstructured.UnstructuredList, error) {
	gvr := schema.GroupVersionResource{Group: gvk.Group, Version: gvk.Version, Resource: gvk.Plural}
	return c.Dynamic.Resource(gvr).Namespace(namespace).List(ctx, metav1.ListOptions{})
}

// GetCustomResource fetches one unstructured object by name.
func (c *Client) GetCustomResource(ctx context.Context, gvk GVK, namespace, name string) (*unstructured.Unstructured, error) {
	gvr := schema.GroupVersionResource{Group: gvk.Group, Version: gvk.Version, Resource: gvk.Plural}
	return c.Dynamic.Resource(gvr).Namespace(namespace).Get(ctx, name, metav1.GetOptions{})
}

// CreateCustomResource creates an unstructured object in the namespace.
func (c *Client) CreateCustomResource(ctx context.Context, gvk GVK, namespace string, obj *unstructured.Unstructured) (*unstructured.Unstructured, error) {
	obj.SetNamespace(namespace)
	gvr := schema.GroupVersionResource{Group: gvk.Group, Version: gvk.Version, Resource: gvk.Plural}
	return c.Dynamic.Resource(gvr).Namespace(namespace).Create(ctx, obj, metav1.CreateOptions{})
}

// UpdateCustomResource replaces an existing unstructured object.
func (c *Client) UpdateCustomResource(ctx context.Context, gvk GVK, namespace string, obj *unstructured.Unstructured) (*unstructured.Unstructured, error) {
	gvr := schema.GroupVersionResource{Group: gvk.Group, Version: gvk.Version, Resource: gvk.Plural}
	return c.Dynamic.Resource(gvr).Namespace(namespace).Update(ctx, obj, metav1.UpdateOptions{})
}

// DeleteCustomResource removes an unstructured object by name.
func (c *Client) DeleteCustomResource(ctx context.Context, gvk GVK, namespace, name string) error {
	gvr := schema.GroupVersionResource{Group: gvk.Group, Version: gvk.Version, Resource: gvk.Plural}
	return c.Dynamic.Resource(gvr).Namespace(namespace).Delete(ctx, name, metav1.DeleteOptions{})
}

// ListEvents returns namespace events matching fieldSelector.
func (c *Client) ListEvents(ctx context.Context, namespace, fieldSelector string) (*corev1.EventList, error) {
	return c.Clientset.CoreV1().Events(namespace).List(ctx, metav1.ListOptions{
		FieldSelector: fieldSelector,
	})
}

// GetPodLogs returns the tail of logs from the given pod container.
func (c *Client) GetPodLogs(ctx context.Context, namespace, pod, container string, tail int64) (string, error) {
	return c.GetPodLogsOpts(ctx, namespace, pod, container, tail, false)
}

// GetPodLogsOpts returns pod logs with optional previous-container and tail line count.
func (c *Client) GetPodLogsOpts(ctx context.Context, namespace, pod, container string, tail int64, previous bool) (string, error) {
	if container == "" {
		p, err := c.Clientset.CoreV1().Pods(namespace).Get(ctx, pod, metav1.GetOptions{})
		if err != nil {
			return "", err
		}
		if len(p.Spec.Containers) > 0 {
			container = p.Spec.Containers[0].Name
			for _, ctr := range p.Spec.Containers {
				n := strings.ToLower(ctr.Name)
				if strings.Contains(n, "vllm") || strings.Contains(n, "model") || strings.Contains(n, "server") {
					container = ctr.Name
					break
				}
			}
		}
	}
	opts := &corev1.PodLogOptions{Container: container, TailLines: &tail, Previous: previous}
	req := c.Clientset.CoreV1().Pods(namespace).GetLogs(pod, opts)
	stream, err := req.Stream(ctx)
	if err != nil {
		return "", err
	}
	defer stream.Close()
	data, err := io.ReadAll(stream)
	if err != nil {
		return "", err
	}
	return string(data), nil
}

// ListDeploymentsByLabel lists Deployments matching labelSelector in namespace.
func (c *Client) ListDeploymentsByLabel(ctx context.Context, namespace, labelSelector string) (*appsv1.DeploymentList, error) {
	return c.Clientset.AppsV1().Deployments(namespace).List(ctx, metav1.ListOptions{
		LabelSelector: labelSelector,
	})
}

// ListPodsByLabel lists Pods matching labelSelector in namespace.
func (c *Client) ListPodsByLabel(ctx context.Context, namespace, labelSelector string) (*corev1.PodList, error) {
	return c.Clientset.CoreV1().Pods(namespace).List(ctx, metav1.ListOptions{
		LabelSelector: labelSelector,
	})
}

// ListStorageClasses returns the names of cluster StorageClasses.
func (c *Client) ListStorageClasses(ctx context.Context) ([]string, error) {
	list, err := c.Clientset.StorageV1().StorageClasses().List(ctx, metav1.ListOptions{})
	if err != nil {
		return nil, err
	}
	var names []string
	for _, sc := range list.Items {
		names = append(names, sc.Name)
	}
	return names, nil
}

// HasGPUNodes reports whether any node advertises GPU capacity in its status.
func (c *Client) HasGPUNodes(ctx context.Context) (bool, error) {
	nodes, err := c.Clientset.CoreV1().Nodes().List(ctx, metav1.ListOptions{})
	if err != nil {
		return false, err
	}
	for _, node := range nodes.Items {
		if _, ok := node.Status.Capacity["nvidia.com/gpu"]; ok {
			return true, nil
		}
		if _, ok := node.Status.Capacity["gpu.nvidia.com/gpu"]; ok {
			return true, nil
		}
	}
	return false, nil
}

// HasAllocatableGPU reports whether any node exposes allocatable nvidia.com/gpu > 0
// (device plugin healthy). Capacity may exist while allocatable is zero.
func (c *Client) HasAllocatableGPU(ctx context.Context) (bool, error) {
	nodes, err := c.Clientset.CoreV1().Nodes().List(ctx, metav1.ListOptions{})
	if err != nil {
		return false, err
	}
	for _, node := range nodes.Items {
		if q, ok := node.Status.Allocatable["nvidia.com/gpu"]; ok && !q.IsZero() {
			return true, nil
		}
	}
	return false, nil
}

// EnsureNamespace creates the namespace if it does not exist.
// If the namespace already exists, this is a no-op. Non-NotFound errors from Get
// (e.g. Forbidden) are returned as-is — we never attempt Create in that case.
func (c *Client) EnsureNamespace(ctx context.Context, name string) error {
	_, err := c.Clientset.CoreV1().Namespaces().Get(ctx, name, metav1.GetOptions{})
	if err == nil {
		return nil
	}
	if !apierrors.IsNotFound(err) {
		return err
	}
	_, err = c.Clientset.CoreV1().Namespaces().Create(ctx, &corev1.Namespace{
		ObjectMeta: metav1.ObjectMeta{Name: name},
	}, metav1.CreateOptions{})
	return err
}

// CreateOrUpdateOpaqueSecret creates or updates an Opaque Secret with the given data keys.
func (c *Client) CreateOrUpdateOpaqueSecret(ctx context.Context, namespace, name string, data map[string][]byte) error {
	sec := &corev1.Secret{
		ObjectMeta: metav1.ObjectMeta{Name: name, Namespace: namespace},
		Type:       corev1.SecretTypeOpaque,
		Data:       data,
	}
	_, err := c.Clientset.CoreV1().Secrets(namespace).Get(ctx, name, metav1.GetOptions{})
	if err != nil {
		_, err = c.Clientset.CoreV1().Secrets(namespace).Create(ctx, sec, metav1.CreateOptions{})
		return err
	}
	_, err = c.Clientset.CoreV1().Secrets(namespace).Update(ctx, sec, metav1.UpdateOptions{})
	return err
}

// EnsureServiceNodePort sets a Service to NodePort so lab hosts / browsers can
// reach it without cluster DNS. No-op if the Service is missing.
func (c *Client) EnsureServiceNodePort(ctx context.Context, namespace, name string) error {
	svc, err := c.Clientset.CoreV1().Services(namespace).Get(ctx, name, metav1.GetOptions{})
	if err != nil {
		return err
	}
	if svc.Spec.Type == corev1.ServiceTypeNodePort || svc.Spec.Type == corev1.ServiceTypeLoadBalancer {
		return nil
	}
	svc.Spec.Type = corev1.ServiceTypeNodePort
	_, err = c.Clientset.CoreV1().Services(namespace).Update(ctx, svc, metav1.UpdateOptions{})
	return err
}

// PatchDeploymentEnv merges env vars into the first container of a Deployment.
func (c *Client) PatchDeploymentEnv(ctx context.Context, namespace, name string, env map[string]string) error {
	dep, err := c.Clientset.AppsV1().Deployments(namespace).Get(ctx, name, metav1.GetOptions{})
	if err != nil {
		return err
	}
	if len(dep.Spec.Template.Spec.Containers) == 0 {
		return fmt.Errorf("deployment %s/%s has no containers", namespace, name)
	}
	ctr := &dep.Spec.Template.Spec.Containers[0]
	for k, v := range env {
		found := false
		for i := range ctr.Env {
			if ctr.Env[i].Name == k {
				ctr.Env[i].Value = v
				found = true
				break
			}
		}
		if !found {
			ctr.Env = append(ctr.Env, corev1.EnvVar{Name: k, Value: v})
		}
	}
	_, err = c.Clientset.AppsV1().Deployments(namespace).Update(ctx, dep, metav1.UpdateOptions{})
	return err
}

// GetConfigMap returns a ConfigMap by name.
func (c *Client) GetConfigMap(ctx context.Context, namespace, name string) (*corev1.ConfigMap, error) {
	return c.Clientset.CoreV1().ConfigMaps(namespace).Get(ctx, name, metav1.GetOptions{})
}

// CreateOrUpdateConfigMap creates or updates a ConfigMap's data.
func (c *Client) CreateOrUpdateConfigMap(ctx context.Context, namespace string, cm *corev1.ConfigMap) (*corev1.ConfigMap, error) {
	existing, err := c.Clientset.CoreV1().ConfigMaps(namespace).Get(ctx, cm.Name, metav1.GetOptions{})
	if err != nil {
		return c.Clientset.CoreV1().ConfigMaps(namespace).Create(ctx, cm, metav1.CreateOptions{})
	}
	existing.Data = cm.Data
	existing.BinaryData = cm.BinaryData
	return c.Clientset.CoreV1().ConfigMaps(namespace).Update(ctx, existing, metav1.UpdateOptions{})
}

// CreateJob is a placeholder for future benchmark Job creation.
func (c *Client) CreateJob(ctx context.Context, namespace string, job interface{}) error {
	_ = job
	_ = namespace
	_ = ctx
	return nil
}

// ModelStatus is the rollout health of a model workload derived from its Pods.
type ModelStatus string

const (
	// StatusInstalling indicates no Pods exist yet for the release.
	StatusInstalling ModelStatus = "Installing"
	// StatusDownloading indicates Pods are pending or pulling images.
	StatusDownloading ModelStatus = "Downloading"
	// StatusStarting indicates Pods exist but are not all ready.
	StatusStarting ModelStatus = "Starting"
	// StatusReady indicates all Pods are running and ready.
	StatusReady ModelStatus = "Ready"
	// StatusDegraded indicates some but not all Pods are ready.
	StatusDegraded ModelStatus = "Degraded"
	// StatusUnknown is used when status cannot be determined.
	StatusUnknown ModelStatus = "Unknown"
)

// ModelSummary is a list-view description of a model Helm release or discovered workload.
type ModelSummary struct {
	Name        string            `json:"name"`
	Namespace   string            `json:"namespace"`
	PresetID    string            `json:"presetId"`
	ModelName   string            `json:"modelName"`
	Status      ModelStatus       `json:"status"`
	Replicas    int32             `json:"replicas"`
	Ready       int32             `json:"ready"`
	UpdatedAt   time.Time         `json:"updatedAt"`
	Labels      map[string]string `json:"labels,omitempty"`
	Annotations map[string]string `json:"annotations,omitempty"`
}

// DeriveModelStatus maps a Pod list to a coarse ModelStatus for the UI.
func DeriveModelStatus(pods *corev1.PodList) ModelStatus {
	if pods == nil || len(pods.Items) == 0 {
		return StatusInstalling
	}
	ready, pending, init := 0, 0, 0
	for _, pod := range pods.Items {
		switch pod.Status.Phase {
		case corev1.PodRunning:
			allReady := true
			for _, cs := range pod.Status.ContainerStatuses {
				if !cs.Ready {
					allReady = false
				}
			}
			if allReady {
				ready++
			}
		case corev1.PodPending:
			pending++
			for _, cs := range pod.Status.InitContainerStatuses {
				if cs.State.Waiting != nil && strings.Contains(cs.State.Waiting.Reason, "ContainerCreating") {
					init++
				}
			}
		}
	}
	if ready > 0 && ready == len(pods.Items) {
		return StatusReady
	}
	if init > 0 || pending > 0 {
		return StatusDownloading
	}
	if ready > 0 {
		return StatusDegraded
	}
	return StatusStarting
}

// LabelSelectorForRelease returns the standard Helm instance label selector for a release name.
func LabelSelectorForRelease(name string) string {
	return fmt.Sprintf("app.kubernetes.io/instance=%s", name)
}
