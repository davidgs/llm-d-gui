package config

import (
	"os"
	"strings"
)

type Config struct {
	Port              string
	PresetsDir        string
	AllowedNamespaces []string
	DisableAuth       bool
	UserIDHeader      string
	GrafanaBaseURL    string
	GrafanaUser       string
	GrafanaPassword   string
	GatewayEndpoint   string
	PrometheusURL     string
	InfraReleaseName  string
	InfraChartRepo    string
	InfraChartName    string
	ModelChartRepo    string
	ModelChartName    string
	ClustersConfigDir string
}

func Load() Config {
	cfg := Config{
		Port:              envOr("PORT", "8080"),
		PresetsDir:        envOr("PRESETS_DIR", "presets/v1"),
		DisableAuth:       envOr("APP_DISABLE_AUTH", "true") == "true",
		UserIDHeader:      envOr("USERID_HEADER", "X-Forwarded-User"),
		GrafanaBaseURL:    envOr("GRAFANA_BASE_URL", ""),
		GrafanaUser:       envOr("GRAFANA_USER", "admin"),
		GrafanaPassword:   envOr("GRAFANA_PASSWORD", "admin"),
		GatewayEndpoint:   envOr("GATEWAY_ENDPOINT", ""),
		PrometheusURL:     envOr("PROMETHEUS_URL", ""),
		InfraReleaseName:  envOr("INFRA_RELEASE_NAME", "llm-d-infra"),
		InfraChartRepo:    envOr("INFRA_CHART_REPO", "https://llm-d.ai/charts"),
		InfraChartName:    envOr("INFRA_CHART_NAME", "llm-d-infra"),
		ModelChartRepo:    envOr("MODEL_CHART_REPO", "https://llm-d.ai/charts"),
		ModelChartName:    envOr("MODEL_CHART_NAME", "llm-d-modelservice"),
		ClustersConfigDir: envOr("CLUSTERS_CONFIG_DIR", "data/clusters"),
	}
	if ns := os.Getenv("ALLOWED_NAMESPACES"); ns != "" {
		cfg.AllowedNamespaces = strings.Split(ns, ",")
	}
	return cfg
}

func envOr(key, fallback string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return fallback
}
