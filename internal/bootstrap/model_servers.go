package bootstrap

import (
	"context"
	"fmt"
	"strings"

	appsv1 "k8s.io/api/apps/v1"
	corev1 "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/api/resource"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/util/intstr"
)

// provisionModelServers creates model-server endpoints for the InferencePool.
// Uses llm-d-inference-sim on CPU-only / cpu-sim profile; otherwise Jetson-style vLLM.
func (s *Service) provisionModelServers(ctx context.Context, req PlanRequest) (string, error) {
	hasGPU := false
	if gpu, err := s.k8s.HasGPUNodes(ctx); err == nil {
		hasGPU = gpu
	}
	mode := resolveModelServerMode(req, hasGPU)
	if mode == "sim" {
		return s.provisionSimModelServers(ctx, req)
	}
	if !hasGPU {
		return "", fmt.Errorf("vLLM model servers require GPUs — use valuesProfile=cpu-sim")
	}
	return s.provisionVLLMModelServers(ctx, req)
}

// provisionSimModelServers deploys a single llm-d-inference-sim Deployment (no GPU, no HF).
func (s *Service) provisionSimModelServers(ctx context.Context, req PlanRequest) (string, error) {
	ns := req.Namespace
	if ns == "" {
		ns = "llm-d"
	}
	model := strings.TrimSpace(req.ModelURI)
	if model == "" {
		model = s.versions.InferenceSimDefaultModel
	}
	if model == "" {
		model = "random"
	}
	image := strings.TrimSpace(req.ModelImage)
	if image == "" {
		image = s.versions.InferenceSimImage
	}
	if image == "" {
		image = "ghcr.io/llm-d/llm-d-inference-sim:v0.9.0"
	}
	guide := s.versions.InferenceSimGuideLabel
	if guide == "" {
		guide = "simulated-accelerators"
	}
	replicas := int32(s.versions.InferenceSimReplicas)
	if req.SimReplicas > 0 {
		replicas = int32(req.SimReplicas)
	}
	if replicas < 1 {
		replicas = 1
	}

	name := "inference-sim"
	deploy := buildSimDeployment(ns, name, image, model, guide, replicas)

	apps := s.k8s.Clientset.AppsV1().Deployments(ns)
	if existing, err := apps.Get(ctx, name, metav1.GetOptions{}); err == nil {
		deploy.ResourceVersion = existing.ResourceVersion
		if _, err := apps.Update(ctx, deploy, metav1.UpdateOptions{}); err != nil {
			return "", err
		}
	} else if _, err := apps.Create(ctx, deploy, metav1.CreateOptions{}); err != nil {
		return "", err
	}

	svc := &corev1.Service{
		ObjectMeta: metav1.ObjectMeta{
			Name:      name,
			Namespace: ns,
			Labels:    deploy.Labels,
		},
		Spec: corev1.ServiceSpec{
			Selector: map[string]string{"app": name},
			Ports: []corev1.ServicePort{{
				Name: "http", Port: 8000, TargetPort: intstr.FromInt(8000),
			}},
		},
	}
	core := s.k8s.Clientset.CoreV1().Services(ns)
	if existing, err := core.Get(ctx, name, metav1.GetOptions{}); err == nil {
		svc.ResourceVersion = existing.ResourceVersion
		svc.Spec.ClusterIP = existing.Spec.ClusterIP
		if _, err := core.Update(ctx, svc, metav1.UpdateOptions{}); err != nil {
			return "", err
		}
	} else if _, err := core.Create(ctx, svc, metav1.CreateOptions{}); err != nil {
		return "", err
	}

	return fmt.Sprintf("created/updated inference-sim replicas=%d model=%s", replicas, model), nil
}

// provisionVLLMModelServers creates one vLLM Deployment+Service per model-server
// (or Jetson) node so InferencePool selectors have endpoints after Bootstrap.
func (s *Service) provisionVLLMModelServers(ctx context.Context, req PlanRequest) (string, error) {
	ns := req.Namespace
	if ns == "" {
		ns = "llm-d"
	}
	model := req.ModelURI
	if model == "" {
		model = s.versions.DefaultModelURI
	}
	if model == "" {
		model = "Qwen/Qwen3-0.6B"
	}
	image := req.ModelImage
	if image == "" {
		image = s.versions.DefaultModelImage
	}
	if image == "" {
		image = "ghcr.io/nvidia-ai-iot/vllm:latest-jetson-orin"
	}
	guide := s.versions.ModelServerGuideLabel
	if guide == "" {
		guide = "jetson-cluster"
	}
	secret := req.HFTokenSecret
	if secret == "" {
		secret = s.versions.HFSecretName
	}
	if secret == "" {
		secret = "llm-d-hf-token"
	}

	nodes, err := s.k8s.Clientset.CoreV1().Nodes().List(ctx, metav1.ListOptions{})
	if err != nil {
		return "", err
	}
	targets := selectModelServerNodes(nodes.Items)
	if len(targets) == 0 {
		return "", fmt.Errorf("no nodes labeled llm-d.ai/role=model-server (or accelerator=nvidia-jetson)")
	}

	hasRuntimeClass := false
	if rcs, err := s.k8s.Clientset.NodeV1().RuntimeClasses().List(ctx, metav1.ListOptions{}); err == nil {
		for _, rc := range rcs.Items {
			if rc.Name == "nvidia" {
				hasRuntimeClass = true
				break
			}
		}
	}

	modelShort := shortModelName(model)
	created := 0
	for i, node := range targets {
		name := fmt.Sprintf("vllm-%s", sanitizeName(node))
		if len(name) > 63 {
			name = fmt.Sprintf("vllm-ms-%d", i+1)
		}
		if err := s.applyModelServer(ctx, ns, name, node, model, modelShort, image, guide, secret, hasRuntimeClass); err != nil {
			return "", fmt.Errorf("%s: %w", name, err)
		}
		created++
	}
	return fmt.Sprintf("created/updated %d model server(s) model=%s", created, model), nil
}

func selectModelServerNodes(nodes []corev1.Node) []string {
	var out []string
	for _, n := range nodes {
		lbl := n.Labels
		if lbl == nil {
			continue
		}
		role := lbl["llm-d.ai/role"]
		acc := lbl["accelerator"]
		if role == "model-server" || role == "prefill" || role == "decode" ||
			acc == "nvidia-jetson" || strings.Contains(acc, "jetson") {
			out = append(out, n.Name)
		}
	}
	return out
}

func shortModelName(uri string) string {
	uri = strings.TrimPrefix(uri, "hf://")
	if i := strings.LastIndex(uri, "/"); i >= 0 && i+1 < len(uri) {
		return uri[i+1:]
	}
	return uri
}

func sanitizeName(s string) string {
	s = strings.ToLower(s)
	var b strings.Builder
	for _, r := range s {
		if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') || r == '-' {
			b.WriteRune(r)
		} else {
			b.WriteByte('-')
		}
	}
	out := strings.Trim(b.String(), "-")
	for strings.Contains(out, "--") {
		out = strings.ReplaceAll(out, "--", "-")
	}
	return out
}

// buildSimDeployment returns the Deployment used for llm-d-inference-sim (unit-tested).
func buildSimDeployment(ns, name, image, model, guide string, replicas int32) *appsv1.Deployment {
	modelShort := shortModelName(model)
	labels := map[string]string{
		"app":            name,
		"llm-d.ai/guide": guide,
		"llm-d.ai/model": modelShort,
		"llm-d.ai/role":  "model-server",
	}
	return &appsv1.Deployment{
		ObjectMeta: metav1.ObjectMeta{Name: name, Namespace: ns, Labels: labels},
		Spec: appsv1.DeploymentSpec{
			Replicas: &replicas,
			Selector: &metav1.LabelSelector{MatchLabels: map[string]string{"app": name}},
			Template: corev1.PodTemplateSpec{
				ObjectMeta: metav1.ObjectMeta{Labels: labels},
				Spec: corev1.PodSpec{
					Containers: []corev1.Container{{
						Name:  "inference-sim",
						Image: image,
						Args:  []string{"--model", model, "--port", "8000"},
						Ports: []corev1.ContainerPort{{ContainerPort: 8000, Name: "http"}},
						Resources: corev1.ResourceRequirements{
							Requests: corev1.ResourceList{
								corev1.ResourceCPU:    resource.MustParse("250m"),
								corev1.ResourceMemory: resource.MustParse("256Mi"),
							},
							Limits: corev1.ResourceList{
								corev1.ResourceMemory: resource.MustParse("1Gi"),
							},
						},
						ReadinessProbe: &corev1.Probe{
							ProbeHandler: corev1.ProbeHandler{
								HTTPGet: &corev1.HTTPGetAction{
									Path: "/v1/models",
									Port: intstr.FromInt(8000),
								},
							},
							InitialDelaySeconds: 5,
							PeriodSeconds:       5,
						},
						LivenessProbe: &corev1.Probe{
							ProbeHandler: corev1.ProbeHandler{
								HTTPGet: &corev1.HTTPGetAction{
									Path: "/health",
									Port: intstr.FromInt(8000),
								},
							},
							InitialDelaySeconds: 10,
							PeriodSeconds:       10,
						},
					}},
				},
			},
		},
	}
}

func (s *Service) applyModelServer(
	ctx context.Context,
	ns, name, nodeName, modelURI, modelShort, image, guide, secret string,
	useRuntimeClass bool,
) error {
	replicas := int32(1)
	labels := map[string]string{
		"app":            name,
		"llm-d.ai/guide": guide,
		"llm-d.ai/model": modelShort,
		"llm-d.ai/role":  "model-server",
	}
	gpuUtil := s.versions.ModelGPUMemoryUtil
	if gpuUtil == "" {
		gpuUtil = "0.45"
	}
	maxLen := s.versions.ModelMaxModelLen
	if maxLen == "" {
		maxLen = "1024"
	}

	deploy := &appsv1.Deployment{
		ObjectMeta: metav1.ObjectMeta{
			Name:      name,
			Namespace: ns,
			Labels:    labels,
		},
		Spec: appsv1.DeploymentSpec{
			Replicas: &replicas,
			Strategy: appsv1.DeploymentStrategy{Type: appsv1.RecreateDeploymentStrategyType},
			Selector: &metav1.LabelSelector{MatchLabels: map[string]string{"app": name}},
			Template: corev1.PodTemplateSpec{
				ObjectMeta: metav1.ObjectMeta{Labels: labels},
				Spec: corev1.PodSpec{
					NodeSelector: map[string]string{
						"kubernetes.io/hostname": nodeName,
					},
					Containers: []corev1.Container{{
						Name:    "vllm",
						Image:   image,
						Command: []string{"vllm"},
						Args: []string{
							"serve", modelURI,
							"--host", "0.0.0.0",
							"--port", "8000",
							"--gpu-memory-utilization", gpuUtil,
							"--max-model-len", maxLen,
							"--max-num-seqs", "1",
						},
						Env: []corev1.EnvVar{
							optionalSecretEnv("HF_TOKEN", secret, "HF_TOKEN"),
							optionalSecretEnv("HUGGING_FACE_HUB_TOKEN", secret, "HF_TOKEN"),
						},
						Ports: []corev1.ContainerPort{{ContainerPort: 8000, Name: "http"}},
						Resources: corev1.ResourceRequirements{
							Limits: corev1.ResourceList{
								"nvidia.com/gpu": resource.MustParse("1"),
							},
							Requests: corev1.ResourceList{
								corev1.ResourceCPU:    resource.MustParse("2"),
								corev1.ResourceMemory: resource.MustParse("4Gi"),
							},
						},
						ReadinessProbe: &corev1.Probe{
							ProbeHandler: corev1.ProbeHandler{
								HTTPGet: &corev1.HTTPGetAction{
									Path: "/health",
									Port: intstr.FromInt(8000),
								},
							},
							InitialDelaySeconds: 30,
							PeriodSeconds:       10,
						},
					}},
				},
			},
		},
	}
	if useRuntimeClass {
		rc := "nvidia"
		deploy.Spec.Template.Spec.RuntimeClassName = &rc
	}

	apps := s.k8s.Clientset.AppsV1().Deployments(ns)
	if existing, err := apps.Get(ctx, name, metav1.GetOptions{}); err == nil {
		deploy.ResourceVersion = existing.ResourceVersion
		if _, err := apps.Update(ctx, deploy, metav1.UpdateOptions{}); err != nil {
			return err
		}
	} else if _, err := apps.Create(ctx, deploy, metav1.CreateOptions{}); err != nil {
		return err
	}

	svc := &corev1.Service{
		ObjectMeta: metav1.ObjectMeta{
			Name:      name,
			Namespace: ns,
			Labels:    labels,
		},
		Spec: corev1.ServiceSpec{
			Selector: map[string]string{"app": name},
			Ports: []corev1.ServicePort{{
				Name: "http", Port: 8000, TargetPort: intstr.FromInt(8000),
			}},
		},
	}
	core := s.k8s.Clientset.CoreV1().Services(ns)
	if existing, err := core.Get(ctx, name, metav1.GetOptions{}); err == nil {
		svc.ResourceVersion = existing.ResourceVersion
		svc.Spec.ClusterIP = existing.Spec.ClusterIP
		_, err = core.Update(ctx, svc, metav1.UpdateOptions{})
		return err
	}
	_, err := core.Create(ctx, svc, metav1.CreateOptions{})
	return err
}

func optionalSecretEnv(name, secret, key string) corev1.EnvVar {
	optional := true
	return corev1.EnvVar{
		Name: name,
		ValueFrom: &corev1.EnvVarSource{
			SecretKeyRef: &corev1.SecretKeySelector{
				LocalObjectReference: corev1.LocalObjectReference{Name: secret},
				Key:                  key,
				Optional:             &optional,
			},
		},
	}
}
