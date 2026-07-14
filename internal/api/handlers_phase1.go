package api

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"

	"github.com/llm-d/llm-d-gui/internal/auth"
	"github.com/llm-d/llm-d-gui/internal/benchmark"
	"github.com/llm-d/llm-d-gui/internal/bootstrap"
	"github.com/llm-d/llm-d-gui/internal/config"
	"github.com/llm-d/llm-d-gui/internal/drift"
	"github.com/llm-d/llm-d-gui/internal/fleet"
	"github.com/llm-d/llm-d-gui/internal/helm"
	"github.com/llm-d/llm-d-gui/internal/k8s"
	"github.com/llm-d/llm-d-gui/internal/presets"
	"github.com/llm-d/llm-d-gui/internal/prom"
	"github.com/llm-d/llm-d-gui/internal/watch"
)

type Server struct {
	cfg        config.Config
	k8s        *k8s.Client
	helm       *helm.Client
	presets    *presets.Engine
	auth       *auth.Authorizer
	watch      *watch.Hub
	bootstrap  *bootstrap.Service
	fleet      *fleet.Manager
	benchmark  *benchmark.Runner
	drift      *drift.Detector
	prom       *prom.Client
	staticFS   http.FileSystem
}

func New(
	cfg config.Config,
	k8sClient *k8s.Client,
	helmClient *helm.Client,
	presetEngine *presets.Engine,
	authorizer *auth.Authorizer,
	watchHub *watch.Hub,
	bootstrapSvc *bootstrap.Service,
	fleetMgr *fleet.Manager,
	benchRunner *benchmark.Runner,
	driftDetector *drift.Detector,
	promClient *prom.Client,
	staticFS http.FileSystem,
) *Server {
	return &Server{
		cfg: cfg, k8s: k8sClient, helm: helmClient, presets: presetEngine,
		auth: authorizer, watch: watchHub, bootstrap: bootstrapSvc,
		fleet: fleetMgr, benchmark: benchRunner, drift: driftDetector,
		prom: promClient, staticFS: staticFS,
	}
}

func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/config", s.handleConfig)
	mux.HandleFunc("GET /api/presets", s.handleListPresets)

	// Phase 1
	mux.HandleFunc("GET /api/namespaces/{namespace}/health", s.handleHealth)
	mux.HandleFunc("GET /api/namespaces/{namespace}/models", s.handleListModels)
	mux.HandleFunc("GET /api/namespaces/{namespace}/models/{name}", s.handleGetModel)
	mux.HandleFunc("POST /api/namespaces/{namespace}/models", s.handleDeployModel)
	mux.HandleFunc("DELETE /api/namespaces/{namespace}/models/{name}", s.handleDeleteModel)
	mux.HandleFunc("GET /api/namespaces/{namespace}/models/{name}/events", s.handleModelEvents)
	mux.HandleFunc("GET /api/namespaces/{namespace}/models/{name}/pods/{pod}/logs", s.handlePodLogs)
	mux.HandleFunc("GET /api/namespaces/{namespace}/pools", s.handleListPools)
	mux.HandleFunc("GET /api/namespaces/{namespace}/routing", s.handleListRouting)
	mux.HandleFunc("POST /api/namespaces/{namespace}/inference/test", s.handleInferenceTest)

	// SSE
	mux.HandleFunc("GET /api/sse/namespaces/{namespace}/models", s.handleSSEModels)
	mux.HandleFunc("GET /api/sse/namespaces/{namespace}/models/{name}", s.handleSSEModelDetail)

	// Phase 2 - Bootstrap
	mux.HandleFunc("POST /api/bootstrap/preflight", s.handleBootstrapPreflight)
	mux.HandleFunc("POST /api/bootstrap/install", s.handleBootstrapInstall)
	mux.HandleFunc("GET /api/bootstrap/status", s.handleBootstrapStatus)

	// Phase 2 - Routing
	mux.HandleFunc("GET /api/namespaces/{namespace}/objectives", s.handleListObjectives)
	mux.HandleFunc("POST /api/namespaces/{namespace}/objectives", s.handleCreateObjective)
	mux.HandleFunc("PUT /api/namespaces/{namespace}/objectives/{name}", s.handleUpdateObjective)
	mux.HandleFunc("DELETE /api/namespaces/{namespace}/objectives/{name}", s.handleDeleteObjective)
	mux.HandleFunc("GET /api/namespaces/{namespace}/rewrites", s.handleListRewrites)
	mux.HandleFunc("POST /api/namespaces/{namespace}/rewrites", s.handleCreateRewrite)
	mux.HandleFunc("PUT /api/namespaces/{namespace}/rewrites/{name}", s.handleUpdateRewrite)
	mux.HandleFunc("DELETE /api/namespaces/{namespace}/rewrites/{name}", s.handleDeleteRewrite)
	mux.HandleFunc("GET /api/namespaces/{namespace}/httproutes", s.handleListHTTPRoutes)
	mux.HandleFunc("PUT /api/namespaces/{namespace}/pools/{name}", s.handleUpdatePool)
	mux.HandleFunc("GET /api/namespaces/{namespace}/models/{name}/autoscaling", s.handleGetAutoscaling)
	mux.HandleFunc("PUT /api/namespaces/{namespace}/models/{name}/autoscaling", s.handlePutAutoscaling)
	mux.HandleFunc("GET /api/namespaces/{namespace}/epp/config", s.handleGetEPPConfig)
	mux.HandleFunc("PUT /api/namespaces/{namespace}/epp/config", s.handlePutEPPConfig)
	mux.HandleFunc("POST /api/namespaces/{namespace}/llm-d-resources", s.handleBatchResources)
	mux.HandleFunc("POST /api/namespaces/{namespace}/validate", s.handleValidate)

	// Phase 3 - Fleet
	mux.HandleFunc("GET /api/clusters", s.handleListClusters)
	mux.HandleFunc("POST /api/clusters", s.handleRegisterCluster)
	mux.HandleFunc("GET /api/clusters/{id}/namespaces/{namespace}/pool-imports", s.handlePoolImports)

	// Phase 3 - Benchmark
	mux.HandleFunc("POST /api/namespaces/{namespace}/benchmarks", s.handleStartBenchmark)
	mux.HandleFunc("GET /api/namespaces/{namespace}/benchmarks/{id}", s.handleGetBenchmark)
	mux.HandleFunc("GET /api/namespaces/{namespace}/benchmarks", s.handleListBenchmarks)

	// Phase 3 - Drift
	mux.HandleFunc("GET /api/namespaces/{namespace}/models/{name}/drift", s.handleDrift)

	// Static SPA
	mux.HandleFunc("/", s.handleStatic)

	return mux
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func readJSON(r *http.Request, v any) error {
	defer r.Body.Close()
	data, err := io.ReadAll(r.Body)
	if err != nil {
		return err
	}
	return json.Unmarshal(data, v)
}

func (s *Server) handleConfig(w http.ResponseWriter, r *http.Request) {
	namespaces, _ := s.k8s.ListNamespaces(r.Context(), s.cfg.AllowedNamespaces)
	writeJSON(w, http.StatusOK, map[string]any{
		"namespaces":      namespaces,
		"grafanaBaseUrl":  s.cfg.GrafanaBaseURL,
		"gatewayEndpoint": s.cfg.GatewayEndpoint,
		"prometheusUrl":   s.cfg.PrometheusURL,
		"disableAuth":     s.cfg.DisableAuth,
		"grafanaDashboards": map[string]string{
			"vllmOverview":    s.cfg.GrafanaBaseURL + "/d/llm-d-vllm-overview",
			"kvCache":         s.cfg.GrafanaBaseURL + "/d/llm-d-performance-kv-cache",
			"pdCoordinator":   s.cfg.GrafanaBaseURL + "/d/llm-d-pd-coordinator-metrics",
		},
	})
}

func (s *Server) handleListPresets(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, s.presets.List())
}

func (s *Server) handleHealth(w http.ResponseWriter, r *http.Request) {
	ns := r.PathValue("namespace")
	report, err := s.k8s.CheckHealth(r.Context(), ns, s.cfg.InfraReleaseName)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, report)
}

func (s *Server) handleListModels(w http.ResponseWriter, r *http.Request) {
	ns := r.PathValue("namespace")
	releases, err := s.helm.ListReleases(r.Context(), ns)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	var models []k8s.ModelSummary
	for _, rel := range releases {
		pods, _ := s.k8s.ListPodsByLabel(r.Context(), ns, k8s.LabelSelectorForRelease(rel.Name))
		models = append(models, k8s.ModelSummary{
			Name: rel.Name, Namespace: ns, PresetID: rel.PresetID,
			ModelName: rel.ModelName, Status: k8s.DeriveModelStatus(pods),
			UpdatedAt: rel.Updated, Labels: rel.Labels,
		})
	}
	writeJSON(w, http.StatusOK, models)
}

func (s *Server) handleGetModel(w http.ResponseWriter, r *http.Request) {
	ns, name := r.PathValue("namespace"), r.PathValue("name")
	rel, err := s.helm.GetRelease(r.Context(), ns, name)
	if err != nil {
		writeJSON(w, http.StatusNotFound, map[string]string{"error": err.Error()})
		return
	}
	summary := k8s.ModelSummary{Name: name, Namespace: ns, PresetID: rel.PresetID, ModelName: rel.ModelName}
	detail, err := s.k8s.EnrichModel(r.Context(), ns, name, summary)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	values, _ := s.helm.GetReleaseValues(r.Context(), ns, name)
	detail.Values = values
	writeJSON(w, http.StatusOK, detail)
}

func (s *Server) handleDeployModel(w http.ResponseWriter, r *http.Request) {
	ns := r.PathValue("namespace")
	if err := s.auth.EnsureAuthorized(r.Context(), r, "create", "apps", "v1", "deployments", ns, ""); err != nil {
		writeJSON(w, http.StatusForbidden, map[string]string{"error": err.Error()})
		return
	}
	var req presets.DeployRequest
	if err := readJSON(r, &req); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}
	req.Namespace = ns
	if err := presets.ValidateDeploy(req); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}
	values, err := s.presets.RenderValues(req)
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}
	rel, err := s.helm.InstallOrUpgrade(r.Context(), helm.InstallRequest{
		ReleaseName: req.ReleaseName,
		Namespace:   ns,
		ChartRepo:   s.cfg.ModelChartRepo,
		ChartName:   s.cfg.ModelChartName,
		ChartVer:    s.presets.ChartVersion(),
		Values:      values,
		PresetID:    req.PresetID,
	})
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusCreated, map[string]any{"release": rel.Name, "status": rel.Info.Status})
}

func (s *Server) handleDeleteModel(w http.ResponseWriter, r *http.Request) {
	ns, name := r.PathValue("namespace"), r.PathValue("name")
	if err := s.auth.EnsureAuthorized(r.Context(), r, "delete", "apps", "v1", "deployments", ns, name); err != nil {
		writeJSON(w, http.StatusForbidden, map[string]string{"error": err.Error()})
		return
	}
	if err := s.helm.Uninstall(r.Context(), ns, name); err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"status": "deleted"})
}

func (s *Server) handleModelEvents(w http.ResponseWriter, r *http.Request) {
	ns, name := r.PathValue("namespace"), r.PathValue("name")
	events, err := s.k8s.ListEvents(r.Context(), ns, "involvedObject.name="+name)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, events.Items)
}

func (s *Server) handlePodLogs(w http.ResponseWriter, r *http.Request) {
	ns, _, pod := r.PathValue("namespace"), r.PathValue("name"), r.PathValue("pod")
	container := r.URL.Query().Get("container")
	if container == "" {
		container = "vllm"
	}
	logs, err := s.k8s.GetPodLogs(r.Context(), ns, pod, container, 500)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"logs": logs})
}

func (s *Server) handleListPools(w http.ResponseWriter, r *http.Request) {
	ns := r.PathValue("namespace")
	list, err := s.k8s.ListCustomResources(r.Context(), k8s.InferencePoolGVK, ns)
	if err != nil {
		writeJSON(w, http.StatusOK, []any{})
		return
	}
	writeJSON(w, http.StatusOK, list.Items)
}

func (s *Server) handleListRouting(w http.ResponseWriter, r *http.Request) {
	ns := r.PathValue("namespace")
	resources, err := s.k8s.ListRoutingResources(r.Context(), ns)
	if err != nil {
		writeJSON(w, http.StatusOK, []any{})
		return
	}
	writeJSON(w, http.StatusOK, resources)
}

func (s *Server) handleInferenceTest(w http.ResponseWriter, r *http.Request) {
	if s.cfg.GatewayEndpoint == "" {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "gateway endpoint not configured"})
		return
	}
	body, _ := io.ReadAll(r.Body)
	req, err := http.NewRequestWithContext(r.Context(), http.MethodPost, s.cfg.GatewayEndpoint+"/v1/chat/completions", bytes.NewReader(body))
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		writeJSON(w, http.StatusBadGateway, map[string]string{"error": err.Error()})
		return
	}
	defer resp.Body.Close()
	data, _ := io.ReadAll(resp.Body)
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(resp.StatusCode)
	w.Write(data)
}

func (s *Server) handleSSEModels(w http.ResponseWriter, r *http.Request) {
	s.watch.ServeModels(w, r, r.PathValue("namespace"))
}

func (s *Server) handleSSEModelDetail(w http.ResponseWriter, r *http.Request) {
	s.watch.ServePodWatch(w, r, r.PathValue("namespace"), r.PathValue("name"))
}
