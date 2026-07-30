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
	err = ValidateDeploy(DeployRequest{
		PresetID: "cpu-sim", ReleaseName: "r", ModelName: "random",
		ModelURI: "hf://random",
	})
	if err != nil {
		t.Fatalf("sim model should not require HF secret: %v", err)
	}
}

func TestRenderCpuSimPreset(t *testing.T) {
	engine, err := NewEngine("../../presets/v1")
	if err != nil {
		t.Fatalf("new engine: %v", err)
	}
	b, err := engine.Get("cpu-sim")
	if err != nil {
		t.Fatal(err)
	}
	if b.Manifest.RequiresGPU {
		t.Fatal("cpu-sim must not require GPU")
	}
	values, err := engine.RenderValues(DeployRequest{
		PresetID: "cpu-sim", ReleaseName: "sim", ModelName: "random",
		ModelURI: "hf://random", DecodeReplicas: 1,
	})
	if err != nil {
		t.Fatal(err)
	}
	acc := values["accelerator"].(map[string]any)
	if acc["type"] != "cpu" {
		t.Fatalf("accelerator: %v", acc)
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
