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
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/runtime/schema"
	"k8s.io/client-go/dynamic"
	"k8s.io/client-go/kubernetes"
	"k8s.io/client-go/rest"
	"k8s.io/client-go/tools/clientcmd"
	"k8s.io/client-go/util/homedir"
)

const ManagedByLabel = "llm-d.ai/managed-by"
const ManagedByValue = "llm-d-gui"
const PresetLabel = "llm-d.ai/preset-id"

type Client struct {
	Clientset kubernetes.Interface
	Dynamic   dynamic.Interface
	Registry  *Registry
}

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

func (c *Client) ListCustomResources(ctx context.Context, gvk GVK, namespace string) (*unstructured.UnstructuredList, error) {
	gvr := schema.GroupVersionResource{Group: gvk.Group, Version: gvk.Version, Resource: gvk.Plural}
	return c.Dynamic.Resource(gvr).Namespace(namespace).List(ctx, metav1.ListOptions{})
}

func (c *Client) GetCustomResource(ctx context.Context, gvk GVK, namespace, name string) (*unstructured.Unstructured, error) {
	gvr := schema.GroupVersionResource{Group: gvk.Group, Version: gvk.Version, Resource: gvk.Plural}
	return c.Dynamic.Resource(gvr).Namespace(namespace).Get(ctx, name, metav1.GetOptions{})
}

func (c *Client) CreateCustomResource(ctx context.Context, gvk GVK, namespace string, obj *unstructured.Unstructured) (*unstructured.Unstructured, error) {
	obj.SetNamespace(namespace)
	gvr := schema.GroupVersionResource{Group: gvk.Group, Version: gvk.Version, Resource: gvk.Plural}
	return c.Dynamic.Resource(gvr).Namespace(namespace).Create(ctx, obj, metav1.CreateOptions{})
}

func (c *Client) UpdateCustomResource(ctx context.Context, gvk GVK, namespace string, obj *unstructured.Unstructured) (*unstructured.Unstructured, error) {
	gvr := schema.GroupVersionResource{Group: gvk.Group, Version: gvk.Version, Resource: gvk.Plural}
	return c.Dynamic.Resource(gvr).Namespace(namespace).Update(ctx, obj, metav1.UpdateOptions{})
}

func (c *Client) DeleteCustomResource(ctx context.Context, gvk GVK, namespace, name string) error {
	gvr := schema.GroupVersionResource{Group: gvk.Group, Version: gvk.Version, Resource: gvk.Plural}
	return c.Dynamic.Resource(gvr).Namespace(namespace).Delete(ctx, name, metav1.DeleteOptions{})
}

func (c *Client) ListEvents(ctx context.Context, namespace, fieldSelector string) (*corev1.EventList, error) {
	return c.Clientset.CoreV1().Events(namespace).List(ctx, metav1.ListOptions{
		FieldSelector: fieldSelector,
	})
}

func (c *Client) GetPodLogs(ctx context.Context, namespace, pod, container string, tail int64) (string, error) {
	return c.GetPodLogsOpts(ctx, namespace, pod, container, tail, false)
}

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

func (c *Client) ListDeploymentsByLabel(ctx context.Context, namespace, labelSelector string) (*appsv1.DeploymentList, error) {
	return c.Clientset.AppsV1().Deployments(namespace).List(ctx, metav1.ListOptions{
		LabelSelector: labelSelector,
	})
}

func (c *Client) ListPodsByLabel(ctx context.Context, namespace, labelSelector string) (*corev1.PodList, error) {
	return c.Clientset.CoreV1().Pods(namespace).List(ctx, metav1.ListOptions{
		LabelSelector: labelSelector,
	})
}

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

func (c *Client) HasGPUNodes(ctx context.Context) (bool, error) {
	nodes, err := c.Clientset.CoreV1().Nodes().List(ctx, metav1.ListOptions{})
	if err != nil {
		return false, err
	}
	for _, node := range nodes.Items {
		if _, ok := node.Status.Capacity["nvidia.com/gpu"]; ok {
			return true, nil
		}
	}
	return false, nil
}

func (c *Client) GetConfigMap(ctx context.Context, namespace, name string) (*corev1.ConfigMap, error) {
	return c.Clientset.CoreV1().ConfigMaps(namespace).Get(ctx, name, metav1.GetOptions{})
}

func (c *Client) CreateOrUpdateConfigMap(ctx context.Context, namespace string, cm *corev1.ConfigMap) (*corev1.ConfigMap, error) {
	existing, err := c.Clientset.CoreV1().ConfigMaps(namespace).Get(ctx, cm.Name, metav1.GetOptions{})
	if err != nil {
		return c.Clientset.CoreV1().ConfigMaps(namespace).Create(ctx, cm, metav1.CreateOptions{})
	}
	existing.Data = cm.Data
	existing.BinaryData = cm.BinaryData
	return c.Clientset.CoreV1().ConfigMaps(namespace).Update(ctx, existing, metav1.UpdateOptions{})
}

func (c *Client) CreateJob(ctx context.Context, namespace string, job interface{}) error {
	_ = job
	_ = namespace
	_ = ctx
	return nil
}

type ModelStatus string

const (
	StatusInstalling  ModelStatus = "Installing"
	StatusDownloading ModelStatus = "Downloading"
	StatusStarting    ModelStatus = "Starting"
	StatusReady       ModelStatus = "Ready"
	StatusDegraded    ModelStatus = "Degraded"
	StatusUnknown     ModelStatus = "Unknown"
)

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

func LabelSelectorForRelease(name string) string {
	return fmt.Sprintf("app.kubernetes.io/instance=%s", name)
}
