package presets

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"sigs.k8s.io/yaml"
)

type Manifest struct {
	ID              string   `json:"id"`
	Label           string   `json:"label"`
	Description     string   `json:"description"`
	WellLitPath     string   `json:"wellLitPath"`
	Accelerator     string   `json:"accelerator"`
	RequiresGPU     bool     `json:"requiresGpu"`
	SupportsPD      bool     `json:"supportsPd"`
	RequiredSecrets []string `json:"requiredSecrets"`
	DefaultModel    string   `json:"defaultModel"`
}

type DeployRequest struct {
	PresetID       string `json:"presetId"`
	ReleaseName    string `json:"releaseName"`
	Namespace      string `json:"namespace"`
	ModelName      string `json:"modelName"`
	ModelURI       string `json:"modelUri"`
	AuthSecretName string `json:"authSecretName"`
	ModelSize      string `json:"modelSize"`
	DecodeReplicas int    `json:"decodeReplicas"`
	PrefillReplicas int   `json:"prefillReplicas"`
	EnablePrefill  bool   `json:"enablePrefill"`
	GatewayName    string `json:"gatewayName"`
	// Phase 2 fields
	TensorParallelism int               `json:"tensorParallelism,omitempty"`
	DataParallelism   int               `json:"dataParallelism,omitempty"`
	Multinode         bool              `json:"multinode,omitempty"`
	Autoscaling       *AutoscalingSpec  `json:"autoscaling,omitempty"`
	Overrides         map[string]any    `json:"overrides,omitempty"`
}

type AutoscalingSpec struct {
	Enabled   bool   `json:"enabled"`
	MinReplicas int  `json:"minReplicas"`
	MaxReplicas int  `json:"maxReplicas"`
	Metric    string `json:"metric"`
	Target    string `json:"target"`
	WVA       *WVASpec `json:"wva,omitempty"`
}

type WVASpec struct {
	Enabled bool    `json:"enabled"`
	TTFT    float64 `json:"ttft"`
	TPOT    float64 `json:"tpot"`
}

type Engine struct {
	dir      string
	versions map[string]string
	presets  map[string]*PresetBundle
}

type PresetBundle struct {
	Manifest Manifest
	Values   map[string]any
}

func NewEngine(dir string) (*Engine, error) {
	e := &Engine{dir: dir, presets: map[string]*PresetBundle{}}
	versionsPath := filepath.Join(dir, "versions.yaml")
	if data, err := os.ReadFile(versionsPath); err == nil {
		_ = yaml.Unmarshal(data, &e.versions)
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, fmt.Errorf("read presets dir: %w", err)
	}
	for _, entry := range entries {
		if !entry.IsDir() {
			continue
		}
		bundle, err := loadBundle(filepath.Join(dir, entry.Name()))
		if err != nil {
			continue
		}
		e.presets[bundle.Manifest.ID] = bundle
	}
	return e, nil
}

func loadBundle(dir string) (*PresetBundle, error) {
	manifestData, err := os.ReadFile(filepath.Join(dir, "manifest.json"))
	if err != nil {
		return nil, err
	}
	var manifest Manifest
	if err := json.Unmarshal(manifestData, &manifest); err != nil {
		return nil, err
	}
	valuesData, err := os.ReadFile(filepath.Join(dir, "values.yaml"))
	if err != nil {
		return nil, err
	}
	var values map[string]any
	if err := yaml.Unmarshal(valuesData, &values); err != nil {
		return nil, err
	}
	return &PresetBundle{Manifest: manifest, Values: values}, nil
}

func (e *Engine) List() []Manifest {
	var list []Manifest
	for _, b := range e.presets {
		list = append(list, b.Manifest)
	}
	return list
}

func (e *Engine) Get(id string) (*PresetBundle, error) {
	b, ok := e.presets[id]
	if !ok {
		return nil, fmt.Errorf("preset %q not found", id)
	}
	return b, nil
}

func (e *Engine) RenderValues(req DeployRequest) (map[string]any, error) {
	bundle, err := e.Get(req.PresetID)
	if err != nil {
		return nil, err
	}
	values := deepCopy(bundle.Values)

	setNested(values, []string{"modelArtifacts", "name"}, req.ModelName)
	setNested(values, []string{"modelArtifacts", "uri"}, req.ModelURI)
	if req.AuthSecretName != "" {
		setNested(values, []string{"modelArtifacts", "authSecretName"}, req.AuthSecretName)
	}
	if req.ModelSize != "" {
		setNested(values, []string{"modelArtifacts", "size"}, req.ModelSize)
	}
	setNested(values, []string{"decode", "replicas"}, req.DecodeReplicas)
	if req.EnablePrefill {
		setNested(values, []string{"prefill", "create"}, true)
		setNested(values, []string{"prefill", "replicas"}, req.PrefillReplicas)
	} else {
		setNested(values, []string{"prefill", "create"}, false)
	}
	if req.GatewayName != "" {
		setNested(values, []string{"routing", "parentRefs"}, []map[string]string{{"name": req.GatewayName}})
	}
	if req.TensorParallelism > 0 {
		setNested(values, []string{"decode", "parallelism", "tensor"}, req.TensorParallelism)
	}
	if req.DataParallelism > 0 {
		setNested(values, []string{"decode", "parallelism", "data"}, req.DataParallelism)
	}
	if req.Multinode {
		setNested(values, []string{"multinode"}, true)
	}
	if req.Autoscaling != nil && req.Autoscaling.Enabled {
		setNested(values, []string{"decode", "autoscaling", "enabled"}, true)
		setNested(values, []string{"decode", "autoscaling", "minReplicas"}, req.Autoscaling.MinReplicas)
		setNested(values, []string{"decode", "autoscaling", "maxReplicas"}, req.Autoscaling.MaxReplicas)
	}
	for k, v := range req.Overrides {
		values[k] = v
	}
	return values, nil
}

func (e *Engine) ChartVersion() string {
	if v, ok := e.versions["llm-d-modelservice"]; ok {
		return v
	}
	return ""
}

func (e *Engine) InfraChartVersion() string {
	if v, ok := e.versions["llm-d-infra"]; ok {
		return v
	}
	return ""
}

func setNested(m map[string]any, path []string, value any) {
	if len(path) == 0 {
		return
	}
	if len(path) == 1 {
		m[path[0]] = value
		return
	}
	key := path[0]
	child, ok := m[key].(map[string]any)
	if !ok {
		child = map[string]any{}
		m[key] = child
	}
	setNested(child, path[1:], value)
}

func deepCopy(src map[string]any) map[string]any {
	data, _ := json.Marshal(src)
	var dst map[string]any
	_ = json.Unmarshal(data, &dst)
	return dst
}

func ValidateDeploy(req DeployRequest) error {
	if req.PresetID == "" {
		return fmt.Errorf("presetId is required")
	}
	if req.ReleaseName == "" {
		return fmt.Errorf("releaseName is required")
	}
	if req.ModelName == "" {
		return fmt.Errorf("modelName is required")
	}
	if req.ModelURI == "" {
		return fmt.Errorf("modelUri is required")
	}
	if strings.HasPrefix(req.ModelURI, "hf://") && req.AuthSecretName == "" {
		return fmt.Errorf("authSecretName required for HuggingFace models")
	}
	if req.EnablePrefill && req.PrefillReplicas < 1 {
		return fmt.Errorf("prefillReplicas must be >= 1 when prefill is enabled")
	}
	return nil
}
