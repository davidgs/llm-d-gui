package presets

import "testing"

func TestValidateDeploy(t *testing.T) {
	err := ValidateDeploy(DeployRequest{
		PresetID: "x", ReleaseName: "r", ModelName: "m",
		ModelURI: "hf://m", AuthSecretName: "llm-d-hf-token",
	})
	if err != nil {
		t.Fatalf("expected no error: %v", err)
	}
	err = ValidateDeploy(DeployRequest{})
	if err == nil {
		t.Fatal("expected error for empty request")
	}
}

func TestRenderValues(t *testing.T) {
	engine, err := NewEngine("../../presets/v1")
	if err != nil {
		t.Fatalf("new engine: %v", err)
	}
	values, err := engine.RenderValues(DeployRequest{
		PresetID: "standalone-gpu", ReleaseName: "test", ModelName: "Qwen/Qwen3-32B",
		ModelURI: "hf://Qwen/Qwen3-32B", DecodeReplicas: 3,
	})
	if err != nil {
		t.Fatalf("render: %v", err)
	}
	decode, ok := values["decode"].(map[string]any)
	if !ok || decode["replicas"] != 3 {
		t.Fatalf("expected decode replicas 3, got %v", values)
	}
}
