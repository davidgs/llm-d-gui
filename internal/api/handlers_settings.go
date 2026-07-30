package api

import (
	"context"
	"net/http"
	"os"
	"strings"

	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
)

const (
	observabilityConfigMap = "llm-d-gui-observability"
	defaultHFSecretName    = "llm-d-hf-token"
	defaultMonitoringNS    = "llm-d-monitoring"
)

func guiStatusNamespace() string {
	ns := os.Getenv("BOOTSTRAP_STATUS_NAMESPACE")
	if ns == "" {
		return "llm-d-gui"
	}
	return ns
}

func monitoringNamespace() string {
	ns := os.Getenv("MONITORING_NAMESPACE")
	if ns == "" {
		return defaultMonitoringNS
	}
	return ns
}

// handleGetSettings serves GET /api/settings.
func (s *Server) handleGetSettings(w http.ResponseWriter, r *http.Request) {
	ns := r.URL.Query().Get("namespace")
	if ns == "" {
		ns = "llm-d"
	}

	s.mu.RLock()
	grafUser := s.cfg.GrafanaUser
	passwordSet := s.cfg.GrafanaPassword != ""
	s.mu.RUnlock()
	if u := s.grafana.User(); u != "" {
		grafUser = u
	}

	hfPresent := false
	hfSecret := ""
	if name, _, err := s.k8s.ResolveHFTokenSecret(r.Context(), ns); err == nil {
		hfPresent = true
		hfSecret = name
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"namespace":           ns,
		"prometheusUrl":       s.prom.BaseURL(),
		"grafanaBaseUrl":      s.grafana.BaseURL(),
		"grafanaUser":         grafUser,
		"grafanaPasswordSet":  passwordSet || s.grafana.Enabled(),
		"hfTokenPresent":      hfPresent,
		"hfTokenSecretName":   hfSecret,
		"monitoringNamespace": monitoringNamespace(),
		"guiNamespace":        guiStatusNamespace(),
	})
}

type observabilitySettingsRequest struct {
	PrometheusURL   string `json:"prometheusUrl"`
	GrafanaBaseURL  string `json:"grafanaBaseUrl"`
	GrafanaUser     string `json:"grafanaUser"`
	GrafanaPassword string `json:"grafanaPassword"`
}

// handlePutObservabilitySettings serves PUT /api/settings/observability.
func (s *Server) handlePutObservabilitySettings(w http.ResponseWriter, r *http.Request) {
	if err := s.auth.EnsureAuthorized(r.Context(), r, "update", "", "v1", "configmaps", guiStatusNamespace(), observabilityConfigMap); err != nil {
		if err2 := s.auth.EnsureAuthorized(r.Context(), r, "create", "", "v1", "namespaces", "", ""); err2 != nil {
			writeJSON(w, http.StatusForbidden, map[string]string{"error": err.Error()})
			return
		}
	}

	var req observabilitySettingsRequest
	if err := readJSON(r, &req); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}

	promURL := strings.TrimSpace(req.PrometheusURL)
	grafURL := strings.TrimSpace(req.GrafanaBaseURL)
	grafUser := strings.TrimSpace(req.GrafanaUser)
	grafPass := req.GrafanaPassword

	s.mu.RLock()
	curUser := s.cfg.GrafanaUser
	curPass := s.cfg.GrafanaPassword
	s.mu.RUnlock()
	if grafUser == "" {
		grafUser = curUser
	}
	if grafPass == "" {
		grafPass = curPass
	}
	// Do not invent default credentials — leave empty when unset (anonymous / no API auth).

	guiNS := guiStatusNamespace()
	// Project-scoped installs cannot create Namespaces; the GUI NS already exists.
	if v := strings.TrimSpace(strings.ToLower(os.Getenv("BOOTSTRAP_SINGLE_NAMESPACE"))); v != "1" && v != "true" && v != "yes" {
		_ = s.k8s.EnsureNamespace(r.Context(), guiNS)
	}
	if err := s.writeObservabilityConfigMap(r.Context(), guiNS, promURL, grafURL, grafUser, grafPass); err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "persist ConfigMap: " + err.Error()})
		return
	}

	s.prom.Configure(promURL)
	s.grafana.Configure(grafURL, grafUser, grafPass)
	s.mu.Lock()
	s.cfg.PrometheusURL = promURL
	s.cfg.GrafanaBaseURL = grafURL
	s.cfg.GrafanaUser = grafUser
	s.cfg.GrafanaPassword = grafPass
	s.mu.Unlock()

	envPatch := map[string]string{
		"PROMETHEUS_URL":   promURL,
		"GRAFANA_BASE_URL": grafURL,
	}
	if grafUser != "" {
		envPatch["GRAFANA_USER"] = grafUser
	}
	if grafPass != "" {
		envPatch["GRAFANA_PASSWORD"] = grafPass
	}
	depMsg := ""
	if err := s.k8s.PatchDeploymentEnv(r.Context(), guiNS, "llm-d-gui", envPatch); err != nil {
		depMsg = "in-cluster Deployment not patched: " + err.Error()
	}

	out := map[string]any{
		"status":         "ok",
		"prometheusUrl":  promURL,
		"grafanaBaseUrl": grafURL,
		"grafanaUser":    grafUser,
		"liveApplied":    true,
	}
	if depMsg != "" {
		out["warning"] = depMsg
	}
	writeJSON(w, http.StatusOK, out)
}

// handleDiscoverObservability serves POST /api/settings/observability/discover.
func (s *Server) handleDiscoverObservability(w http.ResponseWriter, r *http.Request) {
	monNS := r.URL.Query().Get("monitoringNamespace")
	if monNS == "" {
		monNS = monitoringNamespace()
	}
	promURL, grafURL, err := s.k8s.DiscoverObservabilityURLs(r.Context(), monNS)
	if err != nil {
		writeJSON(w, http.StatusOK, map[string]any{
			"found":               false,
			"monitoringNamespace": monNS,
			"message":             err.Error(),
		})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"found":               true,
		"monitoringNamespace": monNS,
		"prometheusUrl":       promURL,
		"grafanaBaseUrl":      grafURL,
	})
}

// handlePutHFToken serves PUT /api/namespaces/{namespace}/hf-token.
func (s *Server) handlePutHFToken(w http.ResponseWriter, r *http.Request) {
	ns := r.PathValue("namespace")
	if err := s.auth.EnsureAuthorized(r.Context(), r, "create", "", "v1", "secrets", ns, ""); err != nil {
		writeJSON(w, http.StatusForbidden, map[string]string{"error": err.Error()})
		return
	}
	var req struct {
		Token      string `json:"token"`
		SecretName string `json:"secretName"`
	}
	if err := readJSON(r, &req); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}
	token := strings.TrimSpace(req.Token)
	if token == "" {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "token is required"})
		return
	}
	name := strings.TrimSpace(req.SecretName)
	if name == "" {
		name = defaultHFSecretName
	}
	if err := s.k8s.CreateOrUpdateOpaqueSecret(r.Context(), ns, name, map[string][]byte{
		"HF_TOKEN": []byte(token),
		"token":    []byte(token),
	}); err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"status":     "ok",
		"namespace":  ns,
		"secretName": name,
	})
}

// writeObservabilityConfigMap persists Prometheus and Grafana URLs in the GUI namespace ConfigMap.
func (s *Server) writeObservabilityConfigMap(ctx context.Context, guiNS, promURL, grafURL, user, password string) error {
	data := map[string]string{
		"PROMETHEUS_URL":   promURL,
		"GRAFANA_BASE_URL": grafURL,
	}
	if user != "" {
		data["GRAFANA_USER"] = user
	}
	if password != "" {
		data["GRAFANA_PASSWORD"] = password
	}
	_, err := s.k8s.CreateOrUpdateConfigMap(ctx, guiNS, &corev1.ConfigMap{
		ObjectMeta: metav1.ObjectMeta{
			Name:      observabilityConfigMap,
			Namespace: guiNS,
		},
		Data: data,
	})
	return err
}
