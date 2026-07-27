package api

import (
	"net/http"
	"strings"
)

// handleNamespaceMetrics serves GET /api/namespaces/{namespace}/metrics.
func (s *Server) handleNamespaceMetrics(w http.ResponseWriter, r *http.Request) {
	ns := r.PathValue("namespace")
	var pods []string
	if raw := r.URL.Query().Get("pods"); raw != "" {
		for _, p := range strings.Split(raw, ",") {
			p = strings.TrimSpace(p)
			if p != "" {
				pods = append(pods, p)
			}
		}
	}
	metrics, err := s.prom.NamespaceMetrics(r.Context(), ns, pods)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"metrics":           metrics,
		"grafanaDashboards": s.grafana.DashboardLinks(r.Context(), ns),
		"grafanaBaseUrl":    s.cfg.GrafanaBaseURL,
		"prometheusUrl":     s.cfg.PrometheusURL,
	})
}
