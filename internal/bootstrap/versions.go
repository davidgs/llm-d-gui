package bootstrap

import (
	"os"

	"sigs.k8s.io/yaml"
)

// Versions holds pinned chart URLs, versions, and lab defaults for bootstrap.
type Versions struct {
	GatewayAPIVersion           string `yaml:"gateway_api_version"`
	GatewayAPIURL               string `yaml:"gateway_api_url"`
	GAIEVersion                 string `yaml:"gaie_version"`
	GAIEURL                     string `yaml:"gaie_url"`
	NVIDIADevicePluginChartRepo string `yaml:"nvidia_device_plugin_chart_repo"`
	NVIDIADevicePluginChart     string `yaml:"nvidia_device_plugin_chart"`
	NVIDIADevicePluginVersion   string `yaml:"nvidia_device_plugin_version"`
	NVIDIADevicePluginNamespace string `yaml:"nvidia_device_plugin_namespace"`
	KubePrometheusChartRepo     string `yaml:"kube_prometheus_chart_repo"`
	KubePrometheusChart         string `yaml:"kube_prometheus_chart"`
	KubePrometheusVersion       string `yaml:"kube_prometheus_version"`
	KubePrometheusRelease       string `yaml:"kube_prometheus_release"`
	KubePrometheusNamespace     string `yaml:"kube_prometheus_namespace"`
	LLMDInfraChartRepo          string `yaml:"llm_d_infra_chart_repo"`
	LLMDInfraChart              string `yaml:"llm_d_infra_chart"`
	LLMDInfraVersion            string `yaml:"llm_d_infra_version"`
	HFSecretName                string `yaml:"hf_secret_name"`
	StatusConfigMap             string `yaml:"status_configmap"`
	DefaultModelURI             string `yaml:"default_model_uri"`
	DefaultModelImage           string `yaml:"default_model_image"`
	ModelServerGuideLabel       string `yaml:"model_server_guide_label"`
	ModelGPUMemoryUtil          string `yaml:"model_gpu_memory_utilization"`
	ModelMaxModelLen            string `yaml:"model_max_model_len"`
	InferenceSimImage           string `yaml:"inference_sim_image"`
	InferenceSimGuideLabel      string `yaml:"inference_sim_guide_label"`
	InferenceSimDefaultModel    string `yaml:"inference_sim_default_model"`
	InferenceSimReplicas        int    `yaml:"inference_sim_replicas"`
}

func defaultVersions() Versions {
	return Versions{
		GatewayAPIVersion:           "v1.2.1",
		GatewayAPIURL:               "https://github.com/kubernetes-sigs/gateway-api/releases/download/v1.2.1/standard-install.yaml",
		GAIEVersion:                 "v1.0.0",
		GAIEURL:                     "https://github.com/kubernetes-sigs/gateway-api-inference-extension/releases/download/v1.0.0/manifests.yaml",
		NVIDIADevicePluginChartRepo: "https://nvidia.github.io/k8s-device-plugin",
		NVIDIADevicePluginChart:     "nvidia-device-plugin",
		NVIDIADevicePluginVersion:   "0.17.0",
		NVIDIADevicePluginNamespace: "nvidia-device-plugin",
		KubePrometheusChartRepo:     "https://prometheus-community.github.io/helm-charts",
		KubePrometheusChart:         "kube-prometheus-stack",
		KubePrometheusVersion:       "65.1.0",
		KubePrometheusRelease:       "llm-d",
		KubePrometheusNamespace:     "llm-d-monitoring",
		LLMDInfraChartRepo:          "oci://ghcr.io/llm-d/charts",
		LLMDInfraChart:              "llm-d-router-standalone",
		LLMDInfraVersion:            "v0.9.0",
		HFSecretName:                "llm-d-hf-token",
		StatusConfigMap:             "llm-d-gui-bootstrap-status",
		DefaultModelURI:             "Qwen/Qwen3-0.6B",
		DefaultModelImage:           "ghcr.io/nvidia-ai-iot/vllm:latest-jetson-orin",
		ModelServerGuideLabel:       "jetson-cluster",
		ModelGPUMemoryUtil:          "0.45",
		ModelMaxModelLen:            "1024",
		InferenceSimImage:           "ghcr.io/llm-d/llm-d-inference-sim:v0.9.0",
		InferenceSimGuideLabel:      "simulated-accelerators",
		InferenceSimDefaultModel:    "random",
		InferenceSimReplicas:        1,
	}
}

// LoadVersions reads bootstrap/versions.yaml or BOOTSTRAP_VERSIONS_FILE, merged over defaults.
func LoadVersions(path string) Versions {
	v := defaultVersions()
	if path == "" {
		path = os.Getenv("BOOTSTRAP_VERSIONS_FILE")
	}
	candidates := []string{path}
	if path == "" {
		candidates = []string{"bootstrap/versions.yaml", "/bootstrap/versions.yaml"}
	}
	for _, p := range candidates {
		if p == "" {
			continue
		}
		data, err := os.ReadFile(p)
		if err != nil {
			continue
		}
		_ = yaml.Unmarshal(data, &v)
		break
	}
	return v
}
