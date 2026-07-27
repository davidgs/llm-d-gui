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

func TestRenderValuesYAMLOverlay(t *testing.T) {
	engine, err := NewEngine("../../presets/v1")
	if err != nil {
		t.Fatalf("new engine: %v", err)
	}
	values, err := engine.RenderValues(DeployRequest{
		PresetID: "standalone-gpu", ReleaseName: "test", ModelName: "Qwen/Qwen3-32B",
		ModelURI: "hf://Qwen/Qwen3-32B", DecodeReplicas: 1,
		ValuesYAML: "decode:\n  replicas: 7\n",
	})
	if err != nil {
		t.Fatalf("render: %v", err)
	}
	decode := values["decode"].(map[string]any)
	switch v := decode["replicas"].(type) {
	case int:
		if v != 7 {
			t.Fatalf("got %v", v)
		}
	case int64:
		if v != 7 {
			t.Fatalf("got %v", v)
		}
	case float64:
		if v != 7 {
			t.Fatalf("got %v", v)
		}
	default:
		t.Fatalf("type %T", v)
	}
}
