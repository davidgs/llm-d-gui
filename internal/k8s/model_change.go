package k8s

import (
	"context"
	"fmt"
	"path"
	"strings"
	"time"

	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
)

// ChangeModelRequest updates which Hugging Face / local model a model-server
// Deployment is serving (guide-style vLLM args + llm-d.ai/model label).
type ChangeModelRequest struct {
	// ModelURI is the vLLM serve argument, e.g. "Qwen/Qwen3-0.6B".
	ModelURI string `json:"modelUri"`
	// ModelLabel is the short identity stored in llm-d.ai/model (optional).
	ModelLabel string `json:"modelLabel,omitempty"`
	// GPUMemoryUtilization is vLLM --gpu-memory-utilization (0–1), e.g. 0.45.
	GPUMemoryUtilization *float64 `json:"gpuMemoryUtilization,omitempty"`
	// MaxModelLen is vLLM --max-model-len.
	MaxModelLen *int `json:"maxModelLen,omitempty"`
	// MaxNumSeqs is vLLM --max-num-seqs.
	MaxNumSeqs *int `json:"maxNumSeqs,omitempty"`
	// SkipHFCheck skips the Hugging Face gated-model preflight (not recommended).
	SkipHFCheck bool `json:"skipHfCheck,omitempty"`
	// Force applies even when HF preflight says access is denied.
	Force bool `json:"force,omitempty"`
}

// ModelServerSettings is the current serve configuration for a Deployment.
type ModelServerSettings struct {
	Deployment           string   `json:"deployment"`
	ModelURI             string   `json:"modelUri"`
	ModelLabel           string   `json:"modelLabel"`
	GPUMemoryUtilization *float64 `json:"gpuMemoryUtilization,omitempty"`
	MaxModelLen          *int     `json:"maxModelLen,omitempty"`
	MaxNumSeqs           *int     `json:"maxNumSeqs,omitempty"`
}

// ChangeModelResult is returned after a successful patch.
type ChangeModelResult struct {
	Deployment           string          `json:"deployment"`
	ModelURI             string          `json:"modelUri"`
	ModelLabel           string          `json:"modelLabel"`
	GPUMemoryUtilization *float64        `json:"gpuMemoryUtilization,omitempty"`
	MaxModelLen          *int            `json:"maxModelLen,omitempty"`
	MaxNumSeqs           *int            `json:"maxNumSeqs,omitempty"`
	HFSecret             string          `json:"hfSecret,omitempty"`
	HFAccess             *HFAccessResult `json:"hfAccess,omitempty"`
}

// ChangeModelServerModel patches a Deployment so the next pod run serves modelURI.
func (c *Client) ChangeModelServerModel(ctx context.Context, namespace, deploymentName string, req ChangeModelRequest) (*ChangeModelResult, error) {
	uri := strings.TrimSpace(req.ModelURI)
	if uri == "" {
		return nil, fmt.Errorf("modelUri is required")
	}
	label := strings.TrimSpace(req.ModelLabel)
	if label == "" {
		label = shortModelLabel(uri)
	}
	if req.GPUMemoryUtilization != nil {
		v := *req.GPUMemoryUtilization
		if v <= 0 || v > 1 {
			return nil, fmt.Errorf("gpuMemoryUtilization must be between 0 and 1 (got %v)", v)
		}
	}
	if req.MaxModelLen != nil && *req.MaxModelLen < 1 {
		return nil, fmt.Errorf("maxModelLen must be >= 1")
	}
	if req.MaxNumSeqs != nil && *req.MaxNumSeqs < 1 {
		return nil, fmt.Errorf("maxNumSeqs must be >= 1")
	}

	var hfAccess *HFAccessResult
	if !req.SkipHFCheck && normalizeHFRepo(uri) != "" {
		access, err := c.CheckHFModelAccess(ctx, namespace, uri)
		if err != nil {
			return nil, err
		}
		hfAccess = access
		if access != nil && !access.Skipped && !access.Allowed && !req.Force {
			return nil, fmt.Errorf("%s", access.Message)
		}
	}

	dep, err := c.Clientset.AppsV1().Deployments(namespace).Get(ctx, deploymentName, metav1.GetOptions{})
	if err != nil {
		return nil, fmt.Errorf("get deployment %s: %w", deploymentName, err)
	}

	role := dep.Spec.Template.Labels["llm-d.ai/role"]
	if role != "" && role != "model-server" && role != "decode" && role != "prefill" {
		return nil, fmt.Errorf("deployment %s is not a model-server (role=%s)", deploymentName, role)
	}
	if role == "" && !looksLikeModelServerName(dep.Name) && !hasModelContainer(dep.Spec.Template.Spec.Containers) {
		return nil, fmt.Errorf("deployment %s does not look like a model-server", deploymentName)
	}

	if dep.Spec.Template.Labels == nil {
		dep.Spec.Template.Labels = map[string]string{}
	}
	dep.Spec.Template.Labels["llm-d.ai/model"] = label
	dep.Spec.Template.Labels["llm-d.ai/role"] = "model-server"

	if dep.Labels == nil {
		dep.Labels = map[string]string{}
	}
	dep.Labels["llm-d.ai/model"] = label

	secretName, err := c.EnsureHFTokenEnv(ctx, namespace, dep.Spec.Template.Spec.Containers)
	if err != nil {
		return nil, fmt.Errorf("configure HF token for gated models: %w", err)
	}

	updatedArgs := false
	var finalArgs []string
	for i := range dep.Spec.Template.Spec.Containers {
		ctr := &dep.Spec.Template.Spec.Containers[i]
		if !isModelContainer(ctr.Name, ctr.Image, ctr.Command) {
			continue
		}
		args := append([]string{}, ctr.Args...)
		if !setServeModelArg(args, uri) {
			if len(args) == 0 {
				args = []string{"serve", uri}
			} else {
				return nil, fmt.Errorf("could not find a vLLM/model container with a serve argument on %s", deploymentName)
			}
		}
		if req.GPUMemoryUtilization != nil {
			args = setFlagArg(args, "--gpu-memory-utilization", fmt.Sprintf("%g", *req.GPUMemoryUtilization))
		}
		if req.MaxModelLen != nil {
			args = setFlagArg(args, "--max-model-len", fmt.Sprintf("%d", *req.MaxModelLen))
		}
		if req.MaxNumSeqs != nil {
			args = setFlagArg(args, "--max-num-seqs", fmt.Sprintf("%d", *req.MaxNumSeqs))
		}
		ctr.Args = args
		finalArgs = args
		updatedArgs = true
		break
	}
	if !updatedArgs {
		return nil, fmt.Errorf("could not find a vLLM/model container with a serve argument on %s", deploymentName)
	}

	if dep.Spec.Template.Annotations == nil {
		dep.Spec.Template.Annotations = map[string]string{}
	}
	dep.Spec.Template.Annotations["kubectl.kubernetes.io/restartedAt"] = time.Now().UTC().Format(time.RFC3339)
	dep.Spec.Template.Annotations["llm-d.ai/model-uri"] = uri
	dep.Spec.Template.Annotations["llm-d.ai/hf-secret"] = secretName

	_, err = c.Clientset.AppsV1().Deployments(namespace).Update(ctx, dep, metav1.UpdateOptions{})
	if err != nil {
		return nil, fmt.Errorf("update deployment: %w", err)
	}
	settings := parseServeSettings(finalArgs)
	return &ChangeModelResult{
		Deployment:           deploymentName,
		ModelURI:             uri,
		ModelLabel:           label,
		GPUMemoryUtilization: settings.GPUMemoryUtilization,
		MaxModelLen:          settings.MaxModelLen,
		MaxNumSeqs:           settings.MaxNumSeqs,
		HFSecret:             secretName,
		HFAccess:             hfAccess,
	}, nil
}

// ResolveModelServerDeployment finds the Deployment name for a host/workload
// (used when the UI selects a topology host card).
func (c *Client) ResolveModelServerDeployment(ctx context.Context, namespace, workloadOrHost string) (string, error) {
	name := strings.TrimSpace(workloadOrHost)
	if name == "" {
		return "", fmt.Errorf("workload name is required")
	}
	if _, err := c.Clientset.AppsV1().Deployments(namespace).Get(ctx, name, metav1.GetOptions{}); err == nil {
		return name, nil
	}
	candidates := []string{name, "vllm-" + name}
	list, err := c.Clientset.AppsV1().Deployments(namespace).List(ctx, metav1.ListOptions{})
	if err != nil {
		return "", err
	}
	for _, d := range list.Items {
		for _, cand := range candidates {
			if d.Name == cand {
				return d.Name, nil
			}
		}
		if d.Spec.Template.Spec.NodeSelector != nil {
			if d.Spec.Template.Spec.NodeSelector["kubernetes.io/hostname"] == name {
				return d.Name, nil
			}
		}
	}
	return "", fmt.Errorf("no model-server deployment found for %q", workloadOrHost)
}

// GetModelServerServeURI returns the current vLLM serve / --model argument if present.
func (c *Client) GetModelServerServeURI(ctx context.Context, namespace, deploymentName string) (string, string, error) {
	s, err := c.GetModelServerSettings(ctx, namespace, deploymentName)
	if err != nil {
		return "", "", err
	}
	return s.ModelURI, s.ModelLabel, nil
}

// GetModelServerSettings returns model URI plus vLLM memory-related flags.
func (c *Client) GetModelServerSettings(ctx context.Context, namespace, deploymentName string) (*ModelServerSettings, error) {
	dep, err := c.Clientset.AppsV1().Deployments(namespace).Get(ctx, deploymentName, metav1.GetOptions{})
	if err != nil {
		return nil, err
	}
	out := &ModelServerSettings{
		Deployment: deploymentName,
		ModelLabel: dep.Spec.Template.Labels["llm-d.ai/model"],
	}
	for _, ctr := range dep.Spec.Template.Spec.Containers {
		if !isModelContainer(ctr.Name, ctr.Image, ctr.Command) {
			continue
		}
		if uri := readServeModelArg(ctr.Args); uri != "" {
			out.ModelURI = uri
		}
		parsed := parseServeSettings(ctr.Args)
		out.GPUMemoryUtilization = parsed.GPUMemoryUtilization
		out.MaxModelLen = parsed.MaxModelLen
		out.MaxNumSeqs = parsed.MaxNumSeqs
		break
	}
	if out.ModelURI == "" {
		if ann := dep.Spec.Template.Annotations["llm-d.ai/model-uri"]; ann != "" {
			out.ModelURI = ann
		}
	}
	return out, nil
}

func parseServeSettings(args []string) ModelServerSettings {
	out := ModelServerSettings{}
	if v := getFlagArg(args, "--gpu-memory-utilization"); v != "" {
		var f float64
		if _, err := fmt.Sscanf(v, "%f", &f); err == nil {
			out.GPUMemoryUtilization = &f
		}
	}
	if v := getFlagArg(args, "--max-model-len"); v != "" {
		var n int
		if _, err := fmt.Sscanf(v, "%d", &n); err == nil {
			out.MaxModelLen = &n
		}
	}
	if v := getFlagArg(args, "--max-num-seqs"); v != "" {
		var n int
		if _, err := fmt.Sscanf(v, "%d", &n); err == nil {
			out.MaxNumSeqs = &n
		}
	}
	return out
}

func setFlagArg(args []string, flag, value string) []string {
	for i, a := range args {
		if a == flag && i+1 < len(args) {
			args[i+1] = value
			return args
		}
	}
	return append(args, flag, value)
}

func getFlagArg(args []string, flag string) string {
	for i, a := range args {
		if a == flag && i+1 < len(args) {
			return args[i+1]
		}
	}
	return ""
}

func shortModelLabel(uri string) string {
	uri = strings.TrimPrefix(uri, "hf://")
	base := path.Base(uri)
	if base == "" || base == "." || base == "/" {
		return uri
	}
	return base
}

func looksLikeModelServerName(name string) bool {
	return contains(name, "vllm") || contains(name, "sglang") || contains(name, "model")
}

func hasModelContainer(containers []corev1.Container) bool {
	for _, ctr := range containers {
		if isModelContainer(ctr.Name, ctr.Image, ctr.Command) {
			return true
		}
	}
	return false
}

func isModelContainer(name, image string, command []string) bool {
	n := strings.ToLower(name)
	img := strings.ToLower(image)
	if strings.Contains(n, "vllm") || strings.Contains(img, "vllm") ||
		strings.Contains(n, "sglang") || strings.Contains(img, "sglang") {
		return true
	}
	for _, c := range command {
		if strings.Contains(strings.ToLower(c), "vllm") {
			return true
		}
	}
	return n == "server" || n == "model"
}

func setServeModelArg(args []string, uri string) bool {
	for i, a := range args {
		if a == "serve" && i+1 < len(args) {
			args[i+1] = uri
			return true
		}
	}
	for i, a := range args {
		if (a == "--model" || a == "-m") && i+1 < len(args) {
			args[i+1] = uri
			return true
		}
	}
	return false
}

func readServeModelArg(args []string) string {
	for i, a := range args {
		if a == "serve" && i+1 < len(args) {
			return args[i+1]
		}
		if (a == "--model" || a == "-m") && i+1 < len(args) {
			return args[i+1]
		}
	}
	return ""
}
