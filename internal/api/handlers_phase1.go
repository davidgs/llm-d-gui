// Package api implements the llm-d-gui HTTP server: JSON REST endpoints,
// Server-Sent Events for live updates, and static SPA assets.
package api

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/llm-d/llm-d-gui/internal/auth"
	"github.com/llm-d/llm-d-gui/internal/benchmark"
	"github.com/llm-d/llm-d-gui/internal/bootstrap"
	"github.com/llm-d/llm-d-gui/internal/config"
	"github.com/llm-d/llm-d-gui/internal/drift"
	"github.com/llm-d/llm-d-gui/internal/fleet"
	"github.com/llm-d/llm-d-gui/internal/grafana"
	"github.com/llm-d/llm-d-gui/internal/helm"
	"github.com/llm-d/llm-d-gui/internal/k8s"
	"github.com/llm-d/llm-d-gui/internal/presets"
	"github.com/llm-d/llm-d-gui/internal/prom"
	"github.com/llm-d/llm-d-gui/internal/topology"
	"github.com/llm-d/llm-d-gui/internal/watch"
)

// Server wires Kubernetes, Helm, presets, auth, and observability clients into HTTP handlers.
type Server struct {
	mu         sync.RWMutex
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
	grafana    *grafana.Client
	topology   *topology.Builder
	staticFS   http.FileSystem
}

// New constructs a Server with the given dependencies and static file system for the SPA.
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
	grafanaClient *grafana.Client,
	topoBuilder *topology.Builder,
	staticFS http.FileSystem,
) *Server {
	return &Server{
		cfg: cfg, k8s: k8sClient, helm: helmClient, presets: presetEngine,
		auth: authorizer, watch: watchHub, bootstrap: bootstrapSvc,
		fleet: fleetMgr, benchmark: benchRunner, drift: driftDetector,
		prom: promClient, grafana: grafanaClient, topology: topoBuilder, staticFS: staticFS,
	}
}

// Handler returns the root mux with all /api routes, CORS, and SPA fallback at /.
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
	mux.HandleFunc("PUT /api/namespaces/{namespace}/model-servers/{name}/model", s.handleChangeModelServer)
	mux.HandleFunc("GET /api/namespaces/{namespace}/model-servers/{name}/model", s.handleGetModelServerModel)
	mux.HandleFunc("GET /api/namespaces/{namespace}/hf/access", s.handleCheckHFModelAccess)
	mux.HandleFunc("GET /api/namespaces/{namespace}/models/{name}/events", s.handleModelEvents)
	mux.HandleFunc("GET /api/namespaces/{namespace}/models/{name}/pods/{pod}/logs", s.handlePodLogs)
	mux.HandleFunc("GET /api/namespaces/{namespace}/pods/{pod}/logs", s.handleNamespacePodLogs)
	mux.HandleFunc("GET /api/namespaces/{namespace}/pools", s.handleListPools)
	mux.HandleFunc("GET /api/namespaces/{namespace}/routing", s.handleListRouting)
	mux.HandleFunc("GET /api/namespaces/{namespace}/topology", s.handleTopology)
	mux.HandleFunc("GET /api/namespaces/{namespace}/metrics", s.handleNamespaceMetrics)
	mux.HandleFunc("GET /api/namespaces/{namespace}/inference/models", s.handleInferenceModels)
	mux.HandleFunc("POST /api/namespaces/{namespace}/inference/test", s.handleInferenceTest)

	// SSE
	mux.HandleFunc("GET /api/sse/namespaces/{namespace}/models", s.handleSSEModels)
	mux.HandleFunc("GET /api/sse/namespaces/{namespace}/models/{name}", s.handleSSEModelDetail)

	// Phase 2 - Bootstrap
	mux.HandleFunc("POST /api/bootstrap/preflight", s.handleBootstrapPreflight)
	mux.HandleFunc("POST /api/bootstrap/plan", s.handleBootstrapPlan)
	mux.HandleFunc("POST /api/bootstrap/install", s.handleBootstrapInstall)
	mux.HandleFunc("GET /api/bootstrap/status", s.handleBootstrapStatus)

	mux.HandleFunc("GET /api/helm-values/files", s.handleListHelmValuesFiles)

	// Day-2 settings
	mux.HandleFunc("GET /api/settings", s.handleGetSettings)
	mux.HandleFunc("PUT /api/settings/observability", s.handlePutObservabilitySettings)
	mux.HandleFunc("POST /api/settings/observability/discover", s.handleDiscoverObservability)
	mux.HandleFunc("PUT /api/namespaces/{namespace}/hf-token", s.handlePutHFToken)

	mux.HandleFunc("GET /api/docs", s.handleListDocs)
	mux.HandleFunc("GET /api/docs/file", s.handleGetDoc)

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

	return corsMiddleware(mux)
}

// corsMiddleware lets the Vite dev server (e.g. :5173) call the API on :8080 directly.
func corsMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		origin := r.Header.Get("Origin")
		if origin != "" {
			w.Header().Set("Access-Control-Allow-Origin", origin)
			w.Header().Set("Vary", "Origin")
			w.Header().Set("Access-Control-Allow-Methods", "GET, POST, PUT, PATCH, DELETE, OPTIONS")
			w.Header().Set("Access-Control-Allow-Headers", "Content-Type, Authorization, X-Requested-With")
			w.Header().Set("Access-Control-Allow-Credentials", "true")
		}
		if r.Method == http.MethodOptions {
			w.WriteHeader(http.StatusNoContent)
			return
		}
		if strings.HasPrefix(r.URL.Path, "/api/") {
			w.Header().Set("Cache-Control", "no-store")
		}
		next.ServeHTTP(w, r)
	})
}

// writeJSON encodes v as JSON with the given HTTP status.
func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

// readJSON decodes the request body into v.
func readJSON(r *http.Request, v any) error {
	defer r.Body.Close()
	data, err := io.ReadAll(r.Body)
	if err != nil {
		return err
	}
	return json.Unmarshal(data, v)
}

// handleConfig serves GET /api/config (namespaces, gateway, observability URLs).
func (s *Server) handleConfig(w http.ResponseWriter, r *http.Request) {
	s.mu.RLock()
	allowed := s.cfg.AllowedNamespaces
	gateway := s.cfg.GatewayEndpoint
	disableAuth := s.cfg.DisableAuth
	s.mu.RUnlock()

	namespaces, _ := s.k8s.ListNamespaces(r.Context(), allowed)
	// Best-effort discovery for UI display when env is unset.
	if gateway == "" && len(namespaces) > 0 {
		ns := "llm-d"
		found := false
		for _, n := range namespaces {
			if n == "llm-d" {
				found = true
				break
			}
		}
		if !found {
			ns = namespaces[0]
		}
		if ep, err := s.k8s.DiscoverInferenceEndpoint(r.Context(), ns); err == nil {
			gateway = ep
		}
	}
	grafURL := s.grafana.BaseURL()
	promURL := s.prom.BaseURL()
	writeJSON(w, http.StatusOK, map[string]any{
		"namespaces":           namespaces,
		"grafanaBaseUrl":       grafURL,
		"gatewayEndpoint":      gateway,
		"prometheusUrl":        promURL,
		"prometheusEnabled":    s.prom.Enabled(),
		"observabilityEnabled": s.prom.Enabled() || grafURL != "",
		"disableAuth":          disableAuth,
		"grafanaDashboards":    s.grafana.DashboardLinks(r.Context(), ""),
	})
}

// handleListPresets serves GET /api/presets.
func (s *Server) handleListPresets(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, s.presets.List())
}

// handleHealth serves GET /api/namespaces/{namespace}/health.
func (s *Server) handleHealth(w http.ResponseWriter, r *http.Request) {
	ns := r.PathValue("namespace")
	report, err := s.k8s.CheckHealth(r.Context(), ns, s.cfg.InfraReleaseName)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, report)
}

// handleListModels serves GET /api/namespaces/{namespace}/models.
func (s *Server) handleListModels(w http.ResponseWriter, r *http.Request) {
	ns := r.PathValue("namespace")
	seen := map[string]bool{}
	var models []k8s.ModelSummary

	// 1. Helm releases that look like model services (skip router/infra)
	if releases, err := s.helm.ListReleases(r.Context(), ns); err == nil {
		for _, rel := range releases {
			n := rel.Name
			if strings.Contains(n, "router") || strings.Contains(n, "infra") || strings.Contains(n, "epp") {
				continue
			}
			if rel.Chart == "llm-d-router" || rel.Chart == "llm-d-router-standalone" || rel.Chart == "llm-d-infra" {
				continue
			}
			seen[n] = true
			pods, _ := s.k8s.ListPodsByLabel(r.Context(), ns, k8s.LabelSelectorForRelease(n))
			models = append(models, k8s.ModelSummary{
				Name: n, Namespace: ns, PresetID: rel.PresetID,
				ModelName: rel.ModelName, Status: k8s.DeriveModelStatus(pods),
				UpdatedAt: rel.Updated, Labels: rel.Labels,
			})
		}
	}

	// 2. Discover existing model-server deployments not installed via this GUI
	discovered, _ := s.k8s.DiscoverModelWorkloads(r.Context(), ns)
	for _, m := range discovered {
		if seen[m.Name] {
			continue
		}
		seen[m.Name] = true
		models = append(models, m)
	}

	writeJSON(w, http.StatusOK, models)
}

// handleGetModel serves GET /api/namespaces/{namespace}/models/{name}.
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

// handleDeployModel serves POST /api/namespaces/{namespace}/models (Helm install/upgrade).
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

// handleDeleteModel serves DELETE /api/namespaces/{namespace}/models/{name}.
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

// handleGetModelServerModel serves GET /api/namespaces/{namespace}/model-servers/{name}/model.
func (s *Server) handleGetModelServerModel(w http.ResponseWriter, r *http.Request) {
	ns, name := r.PathValue("namespace"), r.PathValue("name")
	depName, err := s.k8s.ResolveModelServerDeployment(r.Context(), ns, name)
	if err != nil {
		writeJSON(w, http.StatusNotFound, map[string]string{"error": err.Error()})
		return
	}
	settings, err := s.k8s.GetModelServerSettings(r.Context(), ns, depName)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, settings)
}

// handleChangeModelServer serves PUT /api/namespaces/{namespace}/model-servers/{name}/model.
func (s *Server) handleChangeModelServer(w http.ResponseWriter, r *http.Request) {
	ns, name := r.PathValue("namespace"), r.PathValue("name")
	if err := s.auth.EnsureAuthorized(r.Context(), r, "update", "apps", "v1", "deployments", ns, name); err != nil {
		writeJSON(w, http.StatusForbidden, map[string]string{"error": err.Error()})
		return
	}
	var req k8s.ChangeModelRequest
	if err := readJSON(r, &req); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}
	depName, err := s.k8s.ResolveModelServerDeployment(r.Context(), ns, name)
	if err != nil {
		writeJSON(w, http.StatusNotFound, map[string]string{"error": err.Error()})
		return
	}
	result, err := s.k8s.ChangeModelServerModel(r.Context(), ns, depName, req)
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"status":                 "updating",
		"deployment":             result.Deployment,
		"modelUri":               result.ModelURI,
		"modelLabel":             result.ModelLabel,
		"gpuMemoryUtilization":   result.GPUMemoryUtilization,
		"maxModelLen":            result.MaxModelLen,
		"maxNumSeqs":             result.MaxNumSeqs,
		"hfSecret":               result.HFSecret,
		"hfAccess":               result.HFAccess,
		"message":                "Deployment updated; pod will restart with new model/memory settings",
	})
}

// handleCheckHFModelAccess serves GET /api/namespaces/{namespace}/hf/access?modelUri=.
func (s *Server) handleCheckHFModelAccess(w http.ResponseWriter, r *http.Request) {
	ns := r.PathValue("namespace")
	uri := r.URL.Query().Get("modelUri")
	if uri == "" {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "modelUri query parameter is required"})
		return
	}
	res, err := s.k8s.CheckHFModelAccess(r.Context(), ns, uri)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, res)
}

// handleModelEvents serves GET /api/namespaces/{namespace}/models/{name}/events.
func (s *Server) handleModelEvents(w http.ResponseWriter, r *http.Request) {
	ns, name := r.PathValue("namespace"), r.PathValue("name")
	events, err := s.k8s.ListEvents(r.Context(), ns, "involvedObject.name="+name)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, events.Items)
}

// handlePodLogs serves GET /api/namespaces/{namespace}/models/{name}/pods/{pod}/logs.
func (s *Server) handlePodLogs(w http.ResponseWriter, r *http.Request) {
	ns, _, pod := r.PathValue("namespace"), r.PathValue("name"), r.PathValue("pod")
	s.writePodLogs(w, r, ns, pod)
}

// handleNamespacePodLogs serves GET /api/namespaces/{namespace}/pods/{pod}/logs.
func (s *Server) handleNamespacePodLogs(w http.ResponseWriter, r *http.Request) {
	ns, pod := r.PathValue("namespace"), r.PathValue("pod")
	s.writePodLogs(w, r, ns, pod)
}

// writePodLogs streams container logs for query params container, tail, and previous.
func (s *Server) writePodLogs(w http.ResponseWriter, r *http.Request, ns, pod string) {
	container := r.URL.Query().Get("container")
	previous := r.URL.Query().Get("previous") == "true" || r.URL.Query().Get("previous") == "1"
	tail := int64(500)
	if t := r.URL.Query().Get("tail"); t != "" {
		if n, err := strconv.ParseInt(t, 10, 64); err == nil && n > 0 {
			tail = n
		}
	}
	logs, err := s.k8s.GetPodLogsOpts(r.Context(), ns, pod, container, tail, previous)
	if err != nil {
		// CrashLoop pods often need previous=true; try once automatically.
		if !previous {
			if logs2, err2 := s.k8s.GetPodLogsOpts(r.Context(), ns, pod, container, tail, true); err2 == nil {
				writeJSON(w, http.StatusOK, map[string]any{
					"logs": logs2, "pod": pod, "previous": true,
					"note": "current logs unavailable; showing previous container instance",
				})
				return
			}
		}
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"logs": logs, "pod": pod, "previous": previous})
}

// handleListPools serves GET /api/namespaces/{namespace}/pools.
func (s *Server) handleListPools(w http.ResponseWriter, r *http.Request) {
	ns := r.PathValue("namespace")
	list, err := s.k8s.ListCustomResources(r.Context(), k8s.InferencePoolGVK, ns)
	if err != nil {
		writeJSON(w, http.StatusOK, []any{})
		return
	}
	writeJSON(w, http.StatusOK, list.Items)
}

// handleListRouting serves GET /api/namespaces/{namespace}/routing.
func (s *Server) handleListRouting(w http.ResponseWriter, r *http.Request) {
	ns := r.PathValue("namespace")
	resources, err := s.k8s.ListRoutingResources(r.Context(), ns)
	if err != nil {
		writeJSON(w, http.StatusOK, []any{})
		return
	}
	writeJSON(w, http.StatusOK, resources)
}

// resolveInferenceEndpoint returns the OpenAI-compatible gateway base URL for a namespace.
func (s *Server) resolveInferenceEndpoint(r *http.Request, namespace string) (string, error) {
	if s.cfg.GatewayEndpoint != "" {
		return strings.TrimRight(s.cfg.GatewayEndpoint, "/"), nil
	}
	ep, err := s.k8s.DiscoverInferenceEndpoint(r.Context(), namespace)
	if err != nil {
		return "", err
	}
	return strings.TrimRight(ep, "/"), nil
}

// handleInferenceTest serves POST /api/namespaces/{namespace}/inference/test (proxies chat/completions).
func (s *Server) handleInferenceTest(w http.ResponseWriter, r *http.Request) {
	ns := r.PathValue("namespace")
	endpoint, err := s.resolveInferenceEndpoint(r, ns)
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{
			"error": "gateway endpoint not configured: " + err.Error() +
				" (set GATEWAY_ENDPOINT or expose a router/epp HTTP Service)",
		})
		return
	}
	body, _ := io.ReadAll(r.Body)
	req, err := http.NewRequestWithContext(r.Context(), http.MethodPost, endpoint+"/v1/chat/completions", bytes.NewReader(body))
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	req.Header.Set("Content-Type", "application/json")
	client := &http.Client{Timeout: 120 * time.Second}
	resp, err := client.Do(req)
	if err != nil {
		writeJSON(w, http.StatusBadGateway, map[string]string{"error": err.Error(), "endpoint": endpoint})
		return
	}
	defer resp.Body.Close()
	data, _ := io.ReadAll(resp.Body)
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("X-Inference-Endpoint", endpoint)
	w.WriteHeader(resp.StatusCode)
	w.Write(data)
}

// handleInferenceModels serves GET /api/namespaces/{namespace}/inference/models (proxies /v1/models).
func (s *Server) handleInferenceModels(w http.ResponseWriter, r *http.Request) {
	ns := r.PathValue("namespace")
	endpoint, err := s.resolveInferenceEndpoint(r, ns)
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}
	req, err := http.NewRequestWithContext(r.Context(), http.MethodGet, endpoint+"/v1/models", nil)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	client := &http.Client{Timeout: 15 * time.Second}
	resp, err := client.Do(req)
	if err != nil {
		writeJSON(w, http.StatusBadGateway, map[string]string{"error": err.Error(), "endpoint": endpoint})
		return
	}
	defer resp.Body.Close()
	data, _ := io.ReadAll(resp.Body)
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("X-Inference-Endpoint", endpoint)
	w.WriteHeader(resp.StatusCode)
	w.Write(data)
}

// handleSSEModels serves GET /api/sse/namespaces/{namespace}/models.
func (s *Server) handleSSEModels(w http.ResponseWriter, r *http.Request) {
	s.watch.ServeModels(w, r, r.PathValue("namespace"))
}

// handleSSEModelDetail serves GET /api/sse/namespaces/{namespace}/models/{name}.
func (s *Server) handleSSEModelDetail(w http.ResponseWriter, r *http.Request) {
	s.watch.ServePodWatch(w, r, r.PathValue("namespace"), r.PathValue("name"))
}

// handleTopology serves GET /api/namespaces/{namespace}/topology.
func (s *Server) handleTopology(w http.ResponseWriter, r *http.Request) {
	ns := r.PathValue("namespace")
	if s.topology == nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "topology builder not configured"})
		return
	}
	graph, err := s.topology.Build(r.Context(), ns)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, graph)
}
