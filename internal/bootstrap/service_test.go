package bootstrap

import (
	"testing"

	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
)

func TestLoadVersionsDefaults(t *testing.T) {
	v := LoadVersions("/nonexistent/path.yaml")
	if v.GatewayAPIURL == "" || v.LLMDInfraChart == "" {
		t.Fatalf("expected defaults: %+v", v)
	}
	if v.HFSecretName != "llm-d-hf-token" {
		t.Fatalf("hf secret: %q", v.HFSecretName)
	}
}

func TestEmptySteps(t *testing.T) {
	steps := emptySteps()
	if len(steps) < 8 {
		t.Fatalf("expected steps including model-servers, got %d", len(steps))
	}
	found := false
	for _, st := range steps {
		if st.Name == StepModelServers {
			found = true
		}
	}
	if !found {
		t.Fatal("missing model-servers step")
	}
	if steps[0].Name != StepPreflight || steps[0].Status != StepPending {
		t.Fatalf("first step: %+v", steps[0])
	}
}

func TestStepStatusHelper(t *testing.T) {
	steps := emptySteps()
	steps[0].Status = StepSkipped
	if stepStatus(steps, StepPreflight) != StepSkipped {
		t.Fatal("expected skipped")
	}
}

func TestSelectModelServerNodes(t *testing.T) {
	nodes := []corev1.Node{
		{ObjectMeta: metav1.ObjectMeta{Name: "host", Labels: map[string]string{"llm-d.ai/role": "router"}}},
		{ObjectMeta: metav1.ObjectMeta{Name: "j1", Labels: map[string]string{"llm-d.ai/role": "model-server"}}},
		{ObjectMeta: metav1.ObjectMeta{Name: "j2", Labels: map[string]string{"accelerator": "nvidia-jetson"}}},
	}
	got := selectModelServerNodes(nodes)
	if len(got) != 2 || got[0] != "j1" || got[1] != "j2" {
		t.Fatalf("got %v", got)
	}
}

func TestSanitizeName(t *testing.T) {
	if sanitizeName("llm-d-1") != "llm-d-1" {
		t.Fatal(sanitizeName("llm-d-1"))
	}
	if shortModelName("Qwen/Qwen3-0.6B") != "Qwen3-0.6B" {
		t.Fatal(shortModelName("Qwen/Qwen3-0.6B"))
	}
}

func TestResolveInfraValuesInlineYAML(t *testing.T) {
	s := &Service{versions: LoadVersions("")}
	values, err := s.resolveInfraValues(PlanRequest{
		ValuesProfile:   "minimal",
		InfraValuesYAML: "router:\n  epp:\n    replicas: 9\n",
	}, "llm-d-router-standalone")
	if err != nil {
		t.Fatalf("resolve: %v", err)
	}
	router, ok := values["router"].(map[string]any)
	if !ok {
		t.Fatalf("missing router: %v", values)
	}
	epp, ok := router["epp"].(map[string]any)
	if !ok {
		t.Fatalf("missing epp: %v", router)
	}
	switch v := epp["replicas"].(type) {
	case int:
		if v != 9 {
			t.Fatalf("got %v", v)
		}
	case int64:
		if v != 9 {
			t.Fatalf("got %v", v)
		}
	case float64:
		if v != 9 {
			t.Fatalf("got %v", v)
		}
	default:
		t.Fatalf("type %T value %v", v, v)
	}
}

func TestNormalizeValuesProfile(t *testing.T) {
	if normalizeValuesProfile("") != "minimal" {
		t.Fatal("empty should be minimal")
	}
	if normalizeValuesProfile("lab-jetson") != "lab-jetson" {
		t.Fatal("lab-jetson")
	}
	if normalizeValuesProfile("cpu-sim") != "cpu-sim" {
		t.Fatal("cpu-sim")
	}
	if normalizeValuesProfile("kind") != "cpu-sim" {
		t.Fatal("kind alias")
	}
	if normalizeValuesProfile("none") != "none" {
		t.Fatal("none")
	}
}

func TestResolveModelServerMode(t *testing.T) {
	if resolveModelServerMode(PlanRequest{ValuesProfile: "cpu-sim"}, false) != "sim" {
		t.Fatal("cpu-sim → sim")
	}
	if resolveModelServerMode(PlanRequest{ValuesProfile: "minimal"}, false) != "sim" {
		t.Fatal("no GPU → sim")
	}
	if resolveModelServerMode(PlanRequest{ValuesProfile: "lab-jetson"}, true) != "vllm" {
		t.Fatal("lab-jetson → vllm")
	}
	if resolveModelServerMode(PlanRequest{ValuesProfile: "minimal", ModelServerMode: "sim"}, true) != "sim" {
		t.Fatal("explicit sim")
	}
	if resolveModelServerMode(PlanRequest{ValuesProfile: "cpu-sim", ModelServerMode: "vllm"}, false) != "vllm" {
		t.Fatal("explicit vllm wins")
	}
}

func TestCpuSimInfraValues(t *testing.T) {
	v := cpuSimInfraValues("llm-d-router-standalone", "simulated-accelerators")
	router := v["router"].(map[string]any)
	ms := router["modelServers"].(map[string]any)
	labels := ms["matchLabels"].(map[string]any)
	if labels["llm-d.ai/guide"] != "simulated-accelerators" {
		t.Fatalf("guide label: %v", labels)
	}
	epp := router["epp"].(map[string]any)
	res := epp["resources"].(map[string]any)
	req := res["requests"].(map[string]any)
	if req["cpu"] != "50m" {
		t.Fatalf("cpu-sim must shrink EPP requests for Kind, got %v", req)
	}
	proxy := router["proxy"].(map[string]any)
	pres := proxy["resources"].(map[string]any)["requests"].(map[string]any)
	if pres["cpu"] != "50m" {
		t.Fatalf("cpu-sim must shrink proxy requests for Kind, got %v", pres)
	}
}

func TestBuildSimDeployment(t *testing.T) {
	d := buildSimDeployment("llm-d", "inference-sim", "ghcr.io/llm-d/llm-d-inference-sim:v0.9.0", "random", "simulated-accelerators", 1)
	if d.Name != "inference-sim" {
		t.Fatal(d.Name)
	}
	ctr := d.Spec.Template.Spec.Containers[0]
	if ctr.Image != "ghcr.io/llm-d/llm-d-inference-sim:v0.9.0" {
		t.Fatal(ctr.Image)
	}
	if _, ok := ctr.Resources.Limits["nvidia.com/gpu"]; ok {
		t.Fatal("sim must not request GPU")
	}
	if d.Labels["llm-d.ai/guide"] != "simulated-accelerators" {
		t.Fatal(d.Labels)
	}
}

func TestLoadVersionsInferenceSim(t *testing.T) {
	v := LoadVersions("/nonexistent/path.yaml")
	if v.InferenceSimImage == "" || v.InferenceSimGuideLabel != "simulated-accelerators" {
		t.Fatalf("%+v", v)
	}
}

func TestSingleNamespaceMode(t *testing.T) {
	t.Setenv("BOOTSTRAP_SINGLE_NAMESPACE", "")
	if singleNamespaceMode() {
		t.Fatal("expected false")
	}
	t.Setenv("BOOTSTRAP_SINGLE_NAMESPACE", "true")
	if !singleNamespaceMode() {
		t.Fatal("expected true")
	}
}

func TestDefaultBootstrapNamespace(t *testing.T) {
	t.Setenv("BOOTSTRAP_STATUS_NAMESPACE", "test-davidgs-llmd")
	t.Setenv("ALLOWED_NAMESPACES", "other")
	if got := defaultBootstrapNamespace(); got != "test-davidgs-llmd" {
		t.Fatalf("got %q", got)
	}
	t.Setenv("BOOTSTRAP_STATUS_NAMESPACE", "")
	t.Setenv("ALLOWED_NAMESPACES", "proj-a,proj-b")
	if got := defaultBootstrapNamespace(); got != "proj-a" {
		t.Fatalf("got %q", got)
	}
}

func TestMonitoringNamespaceSingleMode(t *testing.T) {
	s := &Service{versions: LoadVersions("")}
	t.Setenv("BOOTSTRAP_SINGLE_NAMESPACE", "true")
	if got := s.monitoringNamespace(PlanRequest{Namespace: "proj"}); got != "proj" {
		t.Fatalf("got %q", got)
	}
	t.Setenv("BOOTSTRAP_SINGLE_NAMESPACE", "")
	if got := s.monitoringNamespace(PlanRequest{Namespace: "proj"}); got != s.versions.KubePrometheusNamespace {
		t.Fatalf("got %q", got)
	}
}

