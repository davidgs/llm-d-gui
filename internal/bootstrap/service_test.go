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
	if normalizeValuesProfile("none") != "none" {
		t.Fatal("none")
	}
}
