package api

import (
	"context"
	"net/http"

	corev1 "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"

	"github.com/llm-d/llm-d-gui/internal/bootstrap"
	"github.com/llm-d/llm-d-gui/internal/helm"
	"github.com/llm-d/llm-d-gui/internal/helmvalues"
	"github.com/llm-d/llm-d-gui/internal/k8s"
	"github.com/llm-d/llm-d-gui/internal/presets"
	"github.com/llm-d/llm-d-gui/internal/validator"
)

// handleBootstrapPreflight serves POST /api/bootstrap/preflight.
func (s *Server) handleBootstrapPreflight(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Namespace string `json:"namespace"`
	}
	if err := readJSON(r, &req); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}
	result, err := s.bootstrap.Preflight(r.Context(), req.Namespace)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, result)
}

// handleBootstrapPlan serves POST /api/bootstrap/plan.
func (s *Server) handleBootstrapPlan(w http.ResponseWriter, r *http.Request) {
	if err := s.auth.EnsureAuthorized(r.Context(), r, "create", "", "v1", "namespaces", "", ""); err != nil {
		writeJSON(w, http.StatusForbidden, map[string]string{"error": err.Error()})
		return
	}
	var req bootstrap.PlanRequest
	if err := readJSON(r, &req); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}
	plan, err := s.bootstrap.Plan(r.Context(), req)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, plan)
}

// handleBootstrapInstall serves POST /api/bootstrap/install (async install).
func (s *Server) handleBootstrapInstall(w http.ResponseWriter, r *http.Request) {
	if err := s.auth.EnsureAuthorized(r.Context(), r, "create", "", "v1", "namespaces", "", ""); err != nil {
		writeJSON(w, http.StatusForbidden, map[string]string{"error": err.Error()})
		return
	}
	var req bootstrap.InstallRequest
	if err := readJSON(r, &req); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}
	if req.ChartRepo == "" {
		req.ChartRepo = s.cfg.InfraChartRepo
	}
	if req.ChartName == "" {
		req.ChartName = s.cfg.InfraChartName
	}
	if req.ReleaseName == "" {
		req.ReleaseName = s.cfg.InfraReleaseName
	}
	if st := s.bootstrap.Status(); st.Status == "installing" {
		writeJSON(w, http.StatusConflict, map[string]string{"error": "bootstrap install already in progress"})
		return
	}
	go func(req bootstrap.InstallRequest) {
		_ = s.bootstrap.Install(context.Background(), req)
	}(req)
	writeJSON(w, http.StatusAccepted, map[string]string{"status": "installing"})
}

// handleBootstrapStatus serves GET /api/bootstrap/status.
func (s *Server) handleBootstrapStatus(w http.ResponseWriter, r *http.Request) {
	st := s.bootstrap.Status()
	if st.Status == "idle" {
		s.bootstrap.RestorePersistedStatus(r.Context())
		st = s.bootstrap.Status()
	}
	writeJSON(w, http.StatusOK, st)
}

// handleListHelmValuesFiles serves GET /api/helm-values/files.
func (s *Server) handleListHelmValuesFiles(w http.ResponseWriter, r *http.Request) {
	prefix := r.URL.Query().Get("prefix")
	files, err := helmvalues.ListFiles(prefix)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	if files == nil {
		files = []helmvalues.FileInfo{}
	}
	writeJSON(w, http.StatusOK, map[string]any{"files": files})
}

// handleListObjectives serves GET /api/namespaces/{namespace}/objectives.
func (s *Server) handleListObjectives(w http.ResponseWriter, r *http.Request) {
	ns := r.PathValue("namespace")
	gvk := s.k8s.Registry.RoutingGVK()
	list, err := s.k8s.ListCustomResources(r.Context(), gvk, ns)
	if err != nil {
		writeJSON(w, http.StatusOK, []any{})
		return
	}
	writeJSON(w, http.StatusOK, list.Items)
}

// handleCreateObjective serves POST /api/namespaces/{namespace}/objectives.
func (s *Server) handleCreateObjective(w http.ResponseWriter, r *http.Request) {
	ns := r.PathValue("namespace")
	var obj unstructured.Unstructured
	if err := readJSON(r, &obj); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}
	gvk := s.k8s.Registry.RoutingGVK()
	created, err := s.k8s.CreateCustomResource(r.Context(), gvk, ns, &obj)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusCreated, created)
}

// handleUpdateObjective serves PUT /api/namespaces/{namespace}/objectives/{name}.
func (s *Server) handleUpdateObjective(w http.ResponseWriter, r *http.Request) {
	ns, name := r.PathValue("namespace"), r.PathValue("name")
	var obj unstructured.Unstructured
	if err := readJSON(r, &obj); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}
	obj.SetName(name)
	gvk := s.k8s.Registry.RoutingGVK()
	updated, err := s.k8s.UpdateCustomResource(r.Context(), gvk, ns, &obj)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, updated)
}

// handleDeleteObjective serves DELETE /api/namespaces/{namespace}/objectives/{name}.
func (s *Server) handleDeleteObjective(w http.ResponseWriter, r *http.Request) {
	ns, name := r.PathValue("namespace"), r.PathValue("name")
	gvk := s.k8s.Registry.RoutingGVK()
	if err := s.k8s.DeleteCustomResource(r.Context(), gvk, ns, name); err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"status": "deleted"})
}

// handleListRewrites serves GET /api/namespaces/{namespace}/rewrites.
func (s *Server) handleListRewrites(w http.ResponseWriter, r *http.Request) {
	ns := r.PathValue("namespace")
	list, err := s.k8s.ListCustomResources(r.Context(), k8s.InferenceModelRewriteGVK, ns)
	if err != nil {
		writeJSON(w, http.StatusOK, []any{})
		return
	}
	writeJSON(w, http.StatusOK, list.Items)
}

// handleCreateRewrite serves POST /api/namespaces/{namespace}/rewrites.
func (s *Server) handleCreateRewrite(w http.ResponseWriter, r *http.Request) {
	ns := r.PathValue("namespace")
	var body struct {
		Object unstructured.Unstructured `json:"object"`
		Rules  []validator.RewriteRule   `json:"rules"`
	}
	if err := readJSON(r, &body); err != nil {
		var obj unstructured.Unstructured
		if err2 := readJSON(r, &obj); err2 != nil {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
			return
		}
		body.Object = obj
	}
	if errs := validator.ValidateRewriteRules(body.Rules); len(errs) > 0 {
		writeJSON(w, http.StatusBadRequest, map[string]any{"errors": errs})
		return
	}
	created, err := s.k8s.CreateCustomResource(r.Context(), k8s.InferenceModelRewriteGVK, ns, &body.Object)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusCreated, created)
}

// handleUpdateRewrite serves PUT /api/namespaces/{namespace}/rewrites/{name}.
func (s *Server) handleUpdateRewrite(w http.ResponseWriter, r *http.Request) {
	ns, name := r.PathValue("namespace"), r.PathValue("name")
	var obj unstructured.Unstructured
	if err := readJSON(r, &obj); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}
	obj.SetName(name)
	updated, err := s.k8s.UpdateCustomResource(r.Context(), k8s.InferenceModelRewriteGVK, ns, &obj)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, updated)
}

// handleDeleteRewrite serves DELETE /api/namespaces/{namespace}/rewrites/{name}.
func (s *Server) handleDeleteRewrite(w http.ResponseWriter, r *http.Request) {
	ns, name := r.PathValue("namespace"), r.PathValue("name")
	if err := s.k8s.DeleteCustomResource(r.Context(), k8s.InferenceModelRewriteGVK, ns, name); err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"status": "deleted"})
}

// handleListHTTPRoutes serves GET /api/namespaces/{namespace}/httproutes.
func (s *Server) handleListHTTPRoutes(w http.ResponseWriter, r *http.Request) {
	ns := r.PathValue("namespace")
	list, err := s.k8s.ListCustomResources(r.Context(), k8s.HTTPRouteGVK, ns)
	if err != nil {
		writeJSON(w, http.StatusOK, []any{})
		return
	}
	writeJSON(w, http.StatusOK, list.Items)
}

// handleUpdatePool serves PUT /api/namespaces/{namespace}/pools/{name}.
func (s *Server) handleUpdatePool(w http.ResponseWriter, r *http.Request) {
	ns, name := r.PathValue("namespace"), r.PathValue("name")
	var obj unstructured.Unstructured
	if err := readJSON(r, &obj); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}
	obj.SetName(name)
	updated, err := s.k8s.UpdateCustomResource(r.Context(), k8s.InferencePoolGVK, ns, &obj)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, updated)
}

// handleGetAutoscaling serves GET /api/namespaces/{namespace}/models/{name}/autoscaling.
func (s *Server) handleGetAutoscaling(w http.ResponseWriter, r *http.Request) {
	ns, name := r.PathValue("namespace"), r.PathValue("name")
	values, err := s.helm.GetReleaseValues(r.Context(), ns, name)
	if err != nil {
		writeJSON(w, http.StatusNotFound, map[string]string{"error": err.Error()})
		return
	}
	autoscaling := map[string]any{}
	if decode, ok := values["decode"].(map[string]any); ok {
		if as, ok := decode["autoscaling"]; ok {
			autoscaling["decode"] = as
		}
	}
	if prefill, ok := values["prefill"].(map[string]any); ok {
		if as, ok := prefill["autoscaling"]; ok {
			autoscaling["prefill"] = as
		}
	}
	writeJSON(w, http.StatusOK, autoscaling)
}

// handlePutAutoscaling serves PUT /api/namespaces/{namespace}/models/{name}/autoscaling.
func (s *Server) handlePutAutoscaling(w http.ResponseWriter, r *http.Request) {
	ns, name := r.PathValue("namespace"), r.PathValue("name")
	var spec presets.AutoscalingSpec
	if err := readJSON(r, &spec); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}
	values, err := s.helm.GetReleaseValues(r.Context(), ns, name)
	if err != nil {
		writeJSON(w, http.StatusNotFound, map[string]string{"error": err.Error()})
		return
	}
	decode, _ := values["decode"].(map[string]any)
	if decode == nil {
		decode = map[string]any{}
	}
	decode["autoscaling"] = map[string]any{
		"enabled": spec.Enabled, "minReplicas": spec.MinReplicas, "maxReplicas": spec.MaxReplicas,
	}
	values["decode"] = decode
	_, err = s.helm.InstallOrUpgrade(r.Context(), helm.InstallRequest{
		ReleaseName: name, Namespace: ns,
		ChartRepo: s.cfg.ModelChartRepo, ChartName: s.cfg.ModelChartName,
		Values: values,
	})
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, spec)
}

// handleGetEPPConfig serves GET /api/namespaces/{namespace}/epp/config.
func (s *Server) handleGetEPPConfig(w http.ResponseWriter, r *http.Request) {
	ns := r.PathValue("namespace")
	name := r.URL.Query().Get("name")
	if name == "" {
		name = "llm-d-epp-config"
	}
	cm, err := s.k8s.GetConfigMap(r.Context(), ns, name)
	if err != nil {
		writeJSON(w, http.StatusNotFound, map[string]string{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, cm)
}

// handlePutEPPConfig serves PUT /api/namespaces/{namespace}/epp/config.
func (s *Server) handlePutEPPConfig(w http.ResponseWriter, r *http.Request) {
	ns := r.PathValue("namespace")
	var cm corev1.ConfigMap
	if err := readJSON(r, &cm); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}
	cm.Namespace = ns
	updated, err := s.k8s.CreateOrUpdateConfigMap(r.Context(), ns, &cm)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, updated)
}

// handleBatchResources serves POST /api/namespaces/{namespace}/llm-d-resources.
func (s *Server) handleBatchResources(w http.ResponseWriter, r *http.Request) {
	ns := r.PathValue("namespace")
	var docs []unstructured.Unstructured
	if err := readJSON(r, &docs); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}
	var created []any
	for _, doc := range docs {
		gvk := doc.GroupVersionKind()
		gvkEntry := k8s.GVK{Group: gvk.Group, Version: gvk.Version, Kind: gvk.Kind}
		switch gvk.Kind {
		case "InferencePool":
			gvkEntry.Plural = "inferencepools"
		case "InferenceObjective", "InferenceModel":
			gvkEntry = s.k8s.Registry.RoutingGVK()
		case "InferenceModelRewrite":
			gvkEntry = k8s.InferenceModelRewriteGVK
		case "HTTPRoute":
			gvkEntry = k8s.HTTPRouteGVK
		default:
			continue
		}
		obj, err := s.k8s.CreateCustomResource(r.Context(), gvkEntry, ns, &doc)
		if err != nil {
			writeJSON(w, http.StatusInternalServerError, map[string]any{"error": err.Error(), "created": created})
			return
		}
		created = append(created, obj)
	}
	writeJSON(w, http.StatusCreated, created)
}

// handleValidate serves POST /api/namespaces/{namespace}/validate (port alignment checks).
func (s *Server) handleValidate(w http.ResponseWriter, r *http.Request) {
	var body struct {
		ServicePort    int  `json:"servicePort"`
		TargetPort     int  `json:"targetPort"`
		VLLMPort       int  `json:"vllmPort"`
		PrefillEnabled bool `json:"prefillEnabled"`
	}
	if err := readJSON(r, &body); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}
	errs := validator.ValidatePortAlignment(validator.PortAlignmentInput(body))
	writeJSON(w, http.StatusOK, map[string]any{"valid": len(errs) == 0, "errors": errs})
}
