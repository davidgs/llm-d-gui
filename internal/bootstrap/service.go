// Package bootstrap implements cluster first-time install: preflight, planning,
// and multi-step Helm/YAML installation for llm-d infra and observability.
package bootstrap

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"strings"
	"sync"
	"time"

	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

	"github.com/llm-d/llm-d-gui/internal/helm"
	"github.com/llm-d/llm-d-gui/internal/helmvalues"
	"github.com/llm-d/llm-d-gui/internal/k8s"
)

// StepStatus is the outcome of a single bootstrap install step.
type StepStatus string

const (
	// StepPending means the step has not started.
	StepPending StepStatus = "pending"
	// StepRunning means the step is in progress.
	StepRunning StepStatus = "running"
	// StepSkipped means the step was not required and was skipped.
	StepSkipped StepStatus = "skipped"
	// StepOK means the step completed successfully.
	StepOK StepStatus = "ok"
	// StepFailed means the step failed.
	StepFailed StepStatus = "failed"
)

// StepName identifies a bootstrap pipeline stage.
type StepName string

const (
	// StepPreflight runs cluster readiness checks.
	StepPreflight StepName = "preflight"
	// StepGatewayCRDs installs Gateway API CRDs.
	StepGatewayCRDs StepName = "gateway-crds"
	// StepGAIECRDs installs GAIE CRDs.
	StepGAIECRDs StepName = "gaie-crds"
	// StepGPUPlugin installs the NVIDIA device plugin when needed.
	StepGPUPlugin StepName = "gpu-plugin"
	// StepInfra installs llm-d infra via Helm.
	StepInfra StepName = "llm-d-infra"
	// StepObservability installs kube-prometheus-stack when requested.
	StepObservability StepName = "observability"
	// StepHFSecret creates the Hugging Face token Secret.
	StepHFSecret StepName = "hf-secret"
	// StepModelServers provisions per-node model-server Deployments.
	StepModelServers StepName = "model-servers"
	// StepWireGUI patches the GUI Deployment with observability endpoints.
	StepWireGUI StepName = "wire-gui"
)

// StepResult is the status of one bootstrap step for API consumers.
type StepResult struct {
	Name    StepName   `json:"name"`
	Status  StepStatus `json:"status"`
	Message string     `json:"message,omitempty"`
}

// PreflightResult aggregates CRD, GPU, storage, and readiness checks before install.
type PreflightResult struct {
	CRDs              []k8s.CRDCheck `json:"crds"`
	HasGPU            bool           `json:"hasGpu"`
	HasAllocatableGPU bool           `json:"hasAllocatableGpu"`
	HasLWS            bool           `json:"hasLws"`
	StorageClasses    []string       `json:"storageClasses"`
	Errors            []string       `json:"errors,omitempty"`
	Warnings          []string       `json:"warnings,omitempty"`
	Ready             bool           `json:"ready"`
}

// PlanRequest describes desired bootstrap options from the install wizard.
type PlanRequest struct {
	Namespace                string `json:"namespace"`
	ReleaseName              string `json:"releaseName"`
	StorageClass             string `json:"storageClass"`
	HFToken                  string `json:"hfToken,omitempty"`
	HFTokenSecret            string `json:"hfTokenSecret,omitempty"`
	InstallObservability     bool   `json:"installObservability"`
	SkipGPUPlugin            bool   `json:"skipGpuPlugin"`
	SkipModelServers         bool   `json:"skipModelServers"`
	ModelURI                 string `json:"modelUri,omitempty"`
	ModelImage               string `json:"modelImage,omitempty"`
	ChartRepo                string `json:"chartRepo,omitempty"`
	ChartName                string `json:"chartName,omitempty"`
	ChartVersion             string `json:"chartVersion,omitempty"`
	ValuesProfile            string `json:"valuesProfile,omitempty"` // minimal | lab-jetson | cpu-sim | none
	ModelServerMode          string `json:"modelServerMode,omitempty"` // "" | vllm | sim
	SimReplicas              int    `json:"simReplicas,omitempty"`
	InfraValuesPath          string `json:"infraValuesPath,omitempty"`
	InfraValuesYAML          string `json:"infraValuesYaml,omitempty"`
	ObservabilityValuesPath  string `json:"observabilityValuesPath,omitempty"`
	ObservabilityValuesYAML  string `json:"observabilityValuesYaml,omitempty"`
}

// InstallRequest is accepted by the legacy install handler and the new wizard.
type InstallRequest = PlanRequest

// RunStatus tracks bootstrap plan/install progress exposed via GET /api/bootstrap/status.
type RunStatus struct {
	Status    string       `json:"status"` // idle|planning|installing|ready|failed
	Message   string       `json:"message,omitempty"`
	Namespace string       `json:"namespace,omitempty"`
	Steps     []StepResult `json:"steps,omitempty"`
	StartedAt time.Time    `json:"startedAt,omitempty"`
	EndedAt   time.Time    `json:"endedAt,omitempty"`
}

// Service orchestrates bootstrap preflight, planning, and installation.
type Service struct {
	k8s      *k8s.Client
	helm     *helm.Client
	versions Versions
	mu       sync.Mutex
	last     RunStatus
	installMu sync.Mutex // serializes Install; concurrent clicks must not race Helm
}

// New constructs a bootstrap Service with pinned versions from LoadVersions.
func New(k8sClient *k8s.Client, helmClient *helm.Client) *Service {
	return &Service{
		k8s:      k8sClient,
		helm:     helmClient,
		versions: LoadVersions(""),
		last:     RunStatus{Status: "idle", Steps: emptySteps()},
	}
}

// singleNamespaceMode is true when BOOTSTRAP_SINGLE_NAMESPACE is set (OpenShift
// project-admin installs). Bootstrap never creates Namespaces and keeps
// observability / status ConfigMaps in the target project.
func singleNamespaceMode() bool {
	v := strings.TrimSpace(strings.ToLower(os.Getenv("BOOTSTRAP_SINGLE_NAMESPACE")))
	return v == "1" || v == "true" || v == "yes"
}

// defaultBootstrapNamespace is used when the request omits namespace.
func defaultBootstrapNamespace() string {
	if ns := strings.TrimSpace(os.Getenv("BOOTSTRAP_STATUS_NAMESPACE")); ns != "" {
		return ns
	}
	if allowed := strings.TrimSpace(os.Getenv("ALLOWED_NAMESPACES")); allowed != "" {
		parts := strings.Split(allowed, ",")
		if len(parts) > 0 {
			if ns := strings.TrimSpace(parts[0]); ns != "" {
				return ns
			}
		}
	}
	return "llm-d"
}

// monitoringNamespace is where kube-prometheus-stack is installed.
func (s *Service) monitoringNamespace(req PlanRequest) string {
	if singleNamespaceMode() {
		return req.Namespace
	}
	ns := s.versions.KubePrometheusNamespace
	if ns == "" {
		return "llm-d-monitoring"
	}
	return ns
}

// ensureInstallNamespace creates the target namespace unless single-namespace
// mode is on (project already exists; Namespace create/get is often Forbidden).
func (s *Service) ensureInstallNamespace(ctx context.Context, name string) error {
	if singleNamespaceMode() {
		return nil
	}
	return s.k8s.EnsureNamespace(ctx, name)
}

func emptySteps() []StepResult {
	names := []StepName{
		StepPreflight, StepGatewayCRDs, StepGAIECRDs, StepGPUPlugin,
		StepInfra, StepObservability, StepHFSecret, StepModelServers, StepWireGUI,
	}
	out := make([]StepResult, len(names))
	for i, n := range names {
		out[i] = StepResult{Name: n, Status: StepPending}
	}
	return out
}

// Status returns the last bootstrap run state (idle until Plan or Install).
func (s *Service) Status() RunStatus {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.last
}

// Preflight checks CRDs, GPU, LWS, and storage classes for the target namespace.
func (s *Service) Preflight(ctx context.Context, namespace string) (*PreflightResult, error) {
	result := &PreflightResult{
		CRDs: s.k8s.Registry.PreflightCRDs(ctx),
	}
	for _, c := range result.CRDs {
		if !c.Found && (c.Plural == "gateways" || c.Plural == "inferencepools") {
			result.Warnings = append(result.Warnings, fmt.Sprintf("%s not installed (Bootstrap can install)", c.Name))
		}
	}
	if gpu, err := s.k8s.HasGPUNodes(ctx); err == nil {
		result.HasGPU = gpu
	}
	if alloc, err := s.k8s.HasAllocatableGPU(ctx); err == nil {
		result.HasAllocatableGPU = alloc
	}
	result.HasLWS = s.k8s.Registry.HasLWS(ctx)
	if !result.HasLWS {
		result.Warnings = append(result.Warnings, "LeaderWorkerSet CRD missing — wide-ep-lws preset unavailable")
	}
	if result.HasGPU && !result.HasAllocatableGPU {
		result.Warnings = append(result.Warnings, "GPU capacity present but not allocatable — device plugin likely missing")
	}
	if !result.HasGPU {
		result.Warnings = append(result.Warnings, "No GPU capacity on nodes — use cpu-sim preset or add GPU nodes")
	}
	if sc, err := s.k8s.ListStorageClasses(ctx); err == nil {
		result.StorageClasses = sc
	}
	// Soft-ready: missing CRDs are warnings for plan/install, not hard blockers.
	result.Ready = true
	_ = namespace
	return result, nil
}

// Plan validates the request and records a step plan without mutating the cluster.
func (s *Service) Plan(ctx context.Context, req PlanRequest) (*RunStatus, error) {
	if req.Namespace == "" {
		req.Namespace = defaultBootstrapNamespace()
	}
	pf, err := s.Preflight(ctx, req.Namespace)
	if err != nil {
		return nil, err
	}
	steps := emptySteps()
	set := func(name StepName, st StepStatus, msg string) {
		for i := range steps {
			if steps[i].Name == name {
				steps[i].Status = st
				steps[i].Message = msg
			}
		}
	}
	preflightMsg := fmt.Sprintf("warnings=%d", len(pf.Warnings))
	if singleNamespaceMode() {
		preflightMsg += "; single-namespace mode (no Namespace create)"
	}
	set(StepPreflight, StepOK, preflightMsg)

	gwOK := false
	gaieOK := false
	for _, c := range pf.CRDs {
		if c.Plural == "gateways" && c.Found {
			gwOK = true
		}
		// Require stable GAIE (k8s.io/v1). Legacy x-k8s.io alone is not enough for llm-d ≥ 0.9.
		if c.Plural == "inferencepools" && c.Group == "inference.networking.k8s.io" && c.Found {
			gaieOK = true
		}
	}
	if gwOK {
		set(StepGatewayCRDs, StepSkipped, "Gateway API already present")
	} else if singleNamespaceMode() {
		set(StepGatewayCRDs, StepFailed, "Gateway API CRDs missing — ask a cluster admin to install them (project Bootstrap cannot create CRDs)")
		out := &RunStatus{
			Status: "failed", Message: "Gateway API CRDs missing — cluster admin required",
			Namespace: req.Namespace, Steps: steps,
		}
		s.mu.Lock()
		s.last = *out
		s.mu.Unlock()
		return out, fmt.Errorf("Gateway API CRDs missing — cluster admin required")
	} else {
		set(StepGatewayCRDs, StepPending, "Will apply "+s.versions.GatewayAPIVersion)
	}
	if gaieOK {
		set(StepGAIECRDs, StepSkipped, "InferencePool CRD already present")
	} else if singleNamespaceMode() {
		set(StepGAIECRDs, StepFailed, "InferencePool CRD missing — ask a cluster admin to install GAIE (project Bootstrap cannot create CRDs)")
		out := &RunStatus{
			Status: "failed", Message: "InferencePool CRD missing — cluster admin required",
			Namespace: req.Namespace, Steps: steps,
		}
		s.mu.Lock()
		s.last = *out
		s.mu.Unlock()
		return out, fmt.Errorf("InferencePool CRD missing — cluster admin required")
	} else {
		set(StepGAIECRDs, StepPending, "Will apply GAIE "+s.versions.GAIEVersion)
	}
	if req.SkipGPUPlugin || pf.HasAllocatableGPU || !pf.HasGPU || singleNamespaceMode() {
		msg := "skipped"
		if singleNamespaceMode() && pf.HasGPU && !pf.HasAllocatableGPU && !req.SkipGPUPlugin {
			msg = "single-namespace mode cannot install cluster device plugin"
		} else if pf.HasAllocatableGPU {
			msg = "GPU already allocatable"
		} else if !pf.HasGPU {
			msg = "no GPU capacity"
		}
		set(StepGPUPlugin, StepSkipped, msg)
	} else {
		set(StepGPUPlugin, StepPending, "Will install NVIDIA device plugin")
	}
	set(StepInfra, StepPending, "Will install/upgrade llm-d-infra")
	if msg, err := s.infraValuesSummary(req); err != nil {
		set(StepInfra, StepFailed, err.Error())
		out := &RunStatus{
			Status: "failed", Message: err.Error(), Namespace: req.Namespace, Steps: steps,
		}
		s.mu.Lock()
		s.last = *out
		s.mu.Unlock()
		return out, err
	} else {
		set(StepInfra, StepPending, msg)
	}
	if req.InstallObservability {
		if msg, err := s.obsValuesSummary(req); err != nil {
			set(StepObservability, StepFailed, err.Error())
			out := &RunStatus{
				Status: "failed", Message: err.Error(), Namespace: req.Namespace, Steps: steps,
			}
			s.mu.Lock()
			s.last = *out
			s.mu.Unlock()
			return out, err
		} else {
			if singleNamespaceMode() {
				msg = msg + " (into " + req.Namespace + ")"
			}
			set(StepObservability, StepPending, msg)
		}
	} else {
		set(StepObservability, StepSkipped, "observability disabled")
	}
	if req.HFToken != "" {
		set(StepHFSecret, StepPending, "Will create/update HF secret")
	} else {
		set(StepHFSecret, StepSkipped, "no HF token provided")
	}
	if req.SkipModelServers {
		set(StepModelServers, StepSkipped, "model servers disabled")
	} else {
		mode := resolveModelServerMode(req, pf.HasGPU)
		if mode == "sim" {
			model := req.ModelURI
			if model == "" {
				model = s.versions.InferenceSimDefaultModel
			}
			if model == "" {
				model = "random"
			}
			set(StepModelServers, StepPending, "Will deploy llm-d-inference-sim ("+model+")")
		} else if !pf.HasGPU {
			set(StepModelServers, StepFailed, "vLLM model servers require GPUs — use valuesProfile=cpu-sim")
			out := &RunStatus{
				Status: "failed", Message: "vLLM model servers require GPUs — use valuesProfile=cpu-sim",
				Namespace: req.Namespace, Steps: steps,
			}
			s.mu.Lock()
			s.last = *out
			s.mu.Unlock()
			return out, fmt.Errorf("vLLM model servers require GPUs — use valuesProfile=cpu-sim")
		} else {
			model := req.ModelURI
			if model == "" {
				model = s.versions.DefaultModelURI
			}
			set(StepModelServers, StepPending, "Will deploy "+model+" on model-server nodes")
		}
	}
	set(StepWireGUI, StepPending, "Will wire Prom/Grafana env when possible")

	out := &RunStatus{
		Status:    "planning",
		Message:   "Dry-run plan",
		Namespace: req.Namespace,
		Steps:     steps,
	}
	s.mu.Lock()
	s.last = *out
	s.mu.Unlock()
	return out, nil
}

// Install runs the full bootstrap pipeline asynchronously (updates Status as it progresses).
func (s *Service) Install(ctx context.Context, req PlanRequest) error {
	if !s.installMu.TryLock() {
		return fmt.Errorf("bootstrap install already in progress")
	}
	defer s.installMu.Unlock()

	if req.Namespace == "" {
		req.Namespace = defaultBootstrapNamespace()
	}
	if req.ReleaseName == "" {
		req.ReleaseName = "llm-d-infra"
	}
	plan, err := s.Plan(ctx, req)
	if err != nil {
		return err
	}
	s.setStatus(RunStatus{
		Status: "installing", Message: "Platform Bootstrap running",
		Namespace: req.Namespace, Steps: plan.Steps, StartedAt: time.Now().UTC(),
	})
	_ = s.persistStatus(ctx)

	run := func(name StepName, fn func() error) error {
		if stepStatus(s.Status().Steps, name) == StepSkipped {
			return nil
		}
		s.updateStep(name, StepRunning, "")
		if err := fn(); err != nil {
			s.updateStep(name, StepFailed, err.Error())
			s.fail(err.Error())
			_ = s.persistStatus(ctx)
			return err
		}
		s.updateStep(name, StepOK, "done")
		_ = s.persistStatus(ctx)
		return nil
	}

	if err := run(StepPreflight, func() error {
		_, err := s.Preflight(ctx, req.Namespace)
		return err
	}); err != nil {
		return err
	}
	if err := s.ensureInstallNamespace(ctx, req.Namespace); err != nil {
		s.fail(err.Error())
		return err
	}

	if stepStatus(s.Status().Steps, StepGatewayCRDs) != StepSkipped {
		if err := run(StepGatewayCRDs, func() error {
			return s.k8s.ApplyYAMLURL(ctx, s.versions.GatewayAPIURL)
		}); err != nil {
			return err
		}
	}
	if stepStatus(s.Status().Steps, StepGAIECRDs) != StepSkipped {
		if err := run(StepGAIECRDs, func() error {
			if err := s.k8s.ApplyYAMLURL(ctx, s.versions.GAIEURL); err != nil {
				return err
			}
			// llm-d-router-standalone renders InferencePool as inference.networking.k8s.io/v1.
			// Older GAIE pins (e.g. v0.3) only install x-k8s.io and must not count as success.
			if !s.k8s.Registry.CheckCRDInstalled(ctx, "inference.networking.k8s.io", "v1", "inferencepools") {
				return fmt.Errorf("GAIE %s applied but InferencePool CRD inference.networking.k8s.io/v1 is still missing — bump gaie_version (≥ v1.0.0)", s.versions.GAIEVersion)
			}
			return nil
		}); err != nil {
			return err
		}
	}
	if stepStatus(s.Status().Steps, StepGPUPlugin) != StepSkipped {
		if err := run(StepGPUPlugin, func() error {
			ns := s.versions.NVIDIADevicePluginNamespace
			if err := s.ensureInstallNamespace(ctx, ns); err != nil {
				return err
			}
			_, err := s.helm.InstallOrUpgrade(ctx, helm.InstallRequest{
				ReleaseName: "nvidia-device-plugin",
				Namespace:   ns,
				ChartRepo:   s.versions.NVIDIADevicePluginChartRepo,
				ChartName:   s.versions.NVIDIADevicePluginChart,
				ChartVer:    s.versions.NVIDIADevicePluginVersion,
				PresetID:    "bootstrap-gpu-plugin",
			})
			return err
		}); err != nil {
			return err
		}
	}
	if err := run(StepInfra, func() error {
		repo := req.ChartRepo
		if repo == "" {
			repo = s.versions.LLMDInfraChartRepo
		}
		chart := req.ChartName
		if chart == "" {
			chart = s.versions.LLMDInfraChart
		}
		ver := req.ChartVersion
		if ver == "" {
			ver = s.versions.LLMDInfraVersion
		}
		values, err := s.resolveInfraValues(req, chart)
		if err != nil {
			return err
		}
		if req.StorageClass != "" {
			if values["global"] == nil {
				values["global"] = map[string]any{}
			}
			if g, ok := values["global"].(map[string]any); ok {
				g["storageClass"] = req.StorageClass
			}
		}
		_, err = s.helm.InstallOrUpgrade(ctx, helm.InstallRequest{
			ReleaseName: req.ReleaseName,
			Namespace:   req.Namespace,
			ChartRepo:   repo,
			ChartName:   chart,
			ChartVer:    ver,
			Values:      values,
			PresetID:    "infra",
		})
		if err != nil {
			// Retry after a prior partial failure: release may already be healthy.
			if rel, gerr := s.helm.GetRelease(ctx, req.Namespace, req.ReleaseName); gerr == nil &&
				strings.EqualFold(rel.Status, "deployed") {
				err = nil
			} else {
				return err
			}
		}
		// Expose OpenAI HTTP port for out-of-cluster Playground / lab host.
		_ = s.k8s.EnsureServiceNodePort(ctx, req.Namespace, req.ReleaseName+"-epp")
		return nil
	}); err != nil {
		return err
	}
	if stepStatus(s.Status().Steps, StepObservability) != StepSkipped {
		if err := run(StepObservability, func() error {
			ns := s.monitoringNamespace(req)
			if err := s.ensureInstallNamespace(ctx, ns); err != nil {
				return err
			}
			values, err := s.resolveObservabilityValues(req)
			if err != nil {
				return err
			}
			_, err = s.helm.InstallOrUpgrade(ctx, helm.InstallRequest{
				ReleaseName: s.versions.KubePrometheusRelease,
				Namespace:   ns,
				ChartRepo:   s.versions.KubePrometheusChartRepo,
				ChartName:   s.versions.KubePrometheusChart,
				ChartVer:    s.versions.KubePrometheusVersion,
				Values:      values,
				PresetID:    "bootstrap-observability",
			})
			return err
		}); err != nil {
			return err
		}
	}
	if stepStatus(s.Status().Steps, StepHFSecret) != StepSkipped {
		if err := run(StepHFSecret, func() error {
			name := req.HFTokenSecret
			if name == "" {
				name = s.versions.HFSecretName
			}
			return s.k8s.CreateOrUpdateOpaqueSecret(ctx, req.Namespace, name, map[string][]byte{
				"HF_TOKEN": []byte(req.HFToken),
				"token":    []byte(req.HFToken),
			})
		}); err != nil {
			return err
		}
	}
	if stepStatus(s.Status().Steps, StepModelServers) != StepSkipped {
		var msMsg string
		if err := run(StepModelServers, func() error {
			var err error
			msMsg, err = s.provisionModelServers(ctx, req)
			return err
		}); err != nil {
			return err
		}
		if msMsg != "" {
			s.updateStep(StepModelServers, StepOK, msMsg)
			_ = s.persistStatus(ctx)
		}
	}
	_ = run(StepWireGUI, func() error {
		if !req.InstallObservability {
			s.updateStep(StepWireGUI, StepSkipped, "observability not installed")
			return nil
		}
		monNS := s.monitoringNamespace(req)
		promURL, grafURL, err := s.k8s.DiscoverObservabilityURLs(ctx, monNS)
		if err != nil {
			s.updateStep(StepWireGUI, StepSkipped, "observability endpoints: "+err.Error())
			return nil
		}
		guiNS := os.Getenv("BOOTSTRAP_STATUS_NAMESPACE")
		if guiNS == "" {
			guiNS = "llm-d-gui"
		}
		if err := s.ensureInstallNamespace(ctx, guiNS); err != nil {
			s.updateStep(StepWireGUI, StepSkipped, "gui namespace: "+err.Error())
			return nil
		}
		if err := s.writeObservabilityConfig(ctx, guiNS, promURL, grafURL); err != nil {
			s.updateStep(StepWireGUI, StepSkipped, "observability ConfigMap: "+err.Error())
			return nil
		}
		err = s.k8s.PatchDeploymentEnv(ctx, guiNS, "llm-d-gui", observabilityEnv(promURL, grafURL))
		if err != nil {
			s.updateStep(StepWireGUI, StepOK, "ConfigMap written; in-cluster GUI not patched: "+err.Error())
			return nil
		}
		return nil
	})

	s.mu.Lock()
	s.last.Status = "ready"
	s.last.Message = "Platform Bootstrap complete"
	s.last.EndedAt = time.Now().UTC()
	s.mu.Unlock()
	_ = s.persistStatus(ctx)
	return nil
}

func stepStatus(steps []StepResult, name StepName) StepStatus {
	for _, s := range steps {
		if s.Name == name {
			return s.Status
		}
	}
	return StepPending
}

func (s *Service) setStatus(st RunStatus) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.last = st
}

func (s *Service) updateStep(name StepName, st StepStatus, msg string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for i := range s.last.Steps {
		if s.last.Steps[i].Name == name {
			s.last.Steps[i].Status = st
			if msg != "" {
				s.last.Steps[i].Message = msg
			}
		}
	}
}

func (s *Service) fail(msg string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.last.Status = "failed"
	s.last.Message = msg
	s.last.EndedAt = time.Now().UTC()
}

func (s *Service) writeObservabilityConfig(ctx context.Context, guiNS, promURL, grafURL string) error {
	data := observabilityEnv(promURL, grafURL)
	_, err := s.k8s.CreateOrUpdateConfigMap(ctx, guiNS, &corev1.ConfigMap{
		ObjectMeta: metav1.ObjectMeta{
			Name:      "llm-d-gui-observability",
			Namespace: guiNS,
		},
		Data: data,
	})
	return err
}

// observabilityEnv builds Prom/Grafana wiring for ConfigMap / Deployment env.
// Credentials come only from GRAFANA_USER / GRAFANA_PASSWORD (never hardcoded).
func observabilityEnv(promURL, grafURL string) map[string]string {
	data := map[string]string{
		"PROMETHEUS_URL":   promURL,
		"GRAFANA_BASE_URL": grafURL,
	}
	if u := strings.TrimSpace(os.Getenv("GRAFANA_USER")); u != "" {
		data["GRAFANA_USER"] = u
	}
	if p := os.Getenv("GRAFANA_PASSWORD"); p != "" {
		data["GRAFANA_PASSWORD"] = p
	}
	return data
}

func (s *Service) persistStatus(ctx context.Context) error {
	ns := os.Getenv("BOOTSTRAP_STATUS_NAMESPACE")
	if ns == "" {
		ns = "llm-d-gui"
	}
	name := s.versions.StatusConfigMap
	if name == "" {
		name = "llm-d-gui-bootstrap-status"
	}
	s.mu.Lock()
	raw, _ := json.Marshal(s.last)
	s.mu.Unlock()
	_ = s.ensureInstallNamespace(ctx, ns)
	_, err := s.k8s.CreateOrUpdateConfigMap(ctx, ns, &corev1.ConfigMap{
		ObjectMeta: metav1.ObjectMeta{Name: name, Namespace: ns},
		Data:       map[string]string{"status.json": string(raw)},
	})
	return err
}

// RestorePersistedStatus loads the last bootstrap run from the status ConfigMap
// (so the UI survives GUI pod restarts).
func (s *Service) RestorePersistedStatus(ctx context.Context) {
	ns := os.Getenv("BOOTSTRAP_STATUS_NAMESPACE")
	if ns == "" {
		ns = "llm-d-gui"
	}
	name := s.versions.StatusConfigMap
	if name == "" {
		name = "llm-d-gui-bootstrap-status"
	}
	cm, err := s.k8s.GetConfigMap(ctx, ns, name)
	if err != nil || cm == nil || cm.Data["status.json"] == "" {
		return
	}
	var st RunStatus
	if err := json.Unmarshal([]byte(cm.Data["status.json"]), &st); err != nil {
		return
	}
	// Never resume a mid-flight install after restart — mark interrupted runs failed.
	if st.Status == "installing" || st.Status == "planning" {
		st.Status = "failed"
		st.Message = "bootstrap interrupted (GUI restarted); re-run Install Platform"
		st.EndedAt = time.Now().UTC()
	}
	s.mu.Lock()
	s.last = st
	s.mu.Unlock()
}

func normalizeValuesProfile(p string) string {
	p = strings.TrimSpace(strings.ToLower(p))
	switch p {
	case "", "minimal":
		return "minimal"
	case "lab-jetson", "jetson", "lab":
		return "lab-jetson"
	case "cpu-sim", "cpusim", "sim", "kind":
		return "cpu-sim"
	case "none":
		return "none"
	default:
		return p
	}
}

// resolveModelServerMode returns "sim" or "vllm".
// cpu-sim profile, explicit ModelServerMode=sim, or no GPU → sim.
// lab-jetson and explicit vllm stay on the GPU vLLM path.
func resolveModelServerMode(req PlanRequest, hasGPU bool) string {
	mode := strings.TrimSpace(strings.ToLower(req.ModelServerMode))
	profile := normalizeValuesProfile(req.ValuesProfile)
	switch mode {
	case "sim", "inference-sim", "cpu-sim":
		return "sim"
	case "vllm":
		return "vllm"
	}
	if profile == "cpu-sim" {
		return "sim"
	}
	if profile == "lab-jetson" {
		return "vllm"
	}
	if !hasGPU {
		return "sim"
	}
	return "vllm"
}

func (s *Service) resolveInfraValues(req PlanRequest, chart string) (map[string]any, error) {
	profile := normalizeValuesProfile(req.ValuesProfile)
	var base map[string]any
	switch profile {
	case "none":
		base = map[string]any{}
	case "lab-jetson":
		base = labJetsonInfraValues(chart)
	case "cpu-sim":
		base = cpuSimInfraValues(chart, s.versions.InferenceSimGuideLabel)
	default:
		if profile != "minimal" {
			return nil, fmt.Errorf("unknown valuesProfile %q (use minimal, lab-jetson, cpu-sim, or none)", req.ValuesProfile)
		}
		base = minimalInfraValues(chart)
	}
	var paths []string
	if strings.TrimSpace(req.InfraValuesPath) != "" {
		paths = append(paths, req.InfraValuesPath)
	}
	return helmvalues.Resolve(base, paths, req.InfraValuesYAML)
}

func (s *Service) resolveObservabilityValues(req PlanRequest) (map[string]any, error) {
	profile := normalizeValuesProfile(req.ValuesProfile)
	var base map[string]any
	switch profile {
	case "none":
		base = map[string]any{}
	case "lab-jetson":
		base = labJetsonObservabilityValues()
	case "cpu-sim":
		base = cpuSimObservabilityValues()
	default:
		if profile != "minimal" {
			return nil, fmt.Errorf("unknown valuesProfile %q (use minimal, lab-jetson, cpu-sim, or none)", req.ValuesProfile)
		}
		base = minimalObservabilityValues()
	}
	var paths []string
	if strings.TrimSpace(req.ObservabilityValuesPath) != "" {
		paths = append(paths, req.ObservabilityValuesPath)
	}
	return helmvalues.Resolve(base, paths, req.ObservabilityValuesYAML)
}

func (s *Service) infraValuesSummary(req PlanRequest) (string, error) {
	chart := req.ChartName
	if chart == "" {
		chart = s.versions.LLMDInfraChart
	}
	profile := normalizeValuesProfile(req.ValuesProfile)
	_, err := s.resolveInfraValues(req, chart)
	if err != nil {
		return "", err
	}
	parts := []string{fmt.Sprintf("profile=%s", profile)}
	if req.InfraValuesPath != "" {
		parts = append(parts, "path="+req.InfraValuesPath)
	}
	if strings.TrimSpace(req.InfraValuesYAML) != "" {
		parts = append(parts, "inline-yaml")
	}
	return "Will install/upgrade llm-d-infra (" + strings.Join(parts, ", ") + ")", nil
}

func (s *Service) obsValuesSummary(req PlanRequest) (string, error) {
	profile := normalizeValuesProfile(req.ValuesProfile)
	_, err := s.resolveObservabilityValues(req)
	if err != nil {
		return "", err
	}
	parts := []string{fmt.Sprintf("profile=%s", profile)}
	if req.ObservabilityValuesPath != "" {
		parts = append(parts, "path="+req.ObservabilityValuesPath)
	}
	if strings.TrimSpace(req.ObservabilityValuesYAML) != "" {
		parts = append(parts, "inline-yaml")
	}
	return "Will install kube-prometheus-stack (" + strings.Join(parts, ", ") + ")", nil
}

// minimalInfraValues supplies chart-required keys without Jetson-specific scheduling.
func minimalInfraValues(chart string) map[string]any {
	if chart != "llm-d-router-standalone" && chart != "llm-d-infra" {
		return map[string]any{}
	}
	return map[string]any{
		"router": map[string]any{
			"modelServers": map[string]any{
				"protocol": "http",
				"targetPorts": []any{
					map[string]any{"number": 8000},
				},
			},
			"inferencePool": map[string]any{
				"failureMode": "FailOpen",
			},
			"epp": map[string]any{
				"replicas": 1,
			},
			"proxy": map[string]any{
				"enabled": true,
			},
		},
	}
}

// cpuSimInfraValues is the Kind / CPU-only profile using llm-d-inference-sim labels.
// Chart defaults request 8 CPU (epp) + 4 CPU (envoy) — unschedulable on typical Kind nodes.
func cpuSimInfraValues(chart, guideLabel string) map[string]any {
	base := minimalInfraValues(chart)
	if len(base) == 0 {
		return base
	}
	if guideLabel == "" {
		guideLabel = "simulated-accelerators"
	}
	smallRes := map[string]any{
		"requests": map[string]any{"cpu": "50m", "memory": "128Mi"},
		"limits":   map[string]any{"cpu": "500m", "memory": "512Mi"},
	}
	router := base["router"].(map[string]any)
	ms := router["modelServers"].(map[string]any)
	ms["matchLabels"] = map[string]any{
		"llm-d.ai/guide": guideLabel,
	}
	epp := router["epp"].(map[string]any)
	epp["resources"] = smallRes
	proxy := router["proxy"].(map[string]any)
	proxy["resources"] = smallRes
	return base
}

// labJetsonInfraValues is the Pi/Jetson lab profile (small resources + guide label).
func labJetsonInfraValues(chart string) map[string]any {
	if chart != "llm-d-router-standalone" && chart != "llm-d-infra" {
		return map[string]any{}
	}
	routerAffinity := map[string]any{
		"nodeAffinity": map[string]any{
			"preferredDuringSchedulingIgnoredDuringExecution": []any{
				map[string]any{
					"weight": 100,
					"preference": map[string]any{
						"matchExpressions": []any{
							map[string]any{
								"key":      "llm-d.ai/role",
								"operator": "In",
								"values":   []any{"router"},
							},
						},
					},
				},
				map[string]any{
					"weight": 80,
					"preference": map[string]any{
						"matchExpressions": []any{
							map[string]any{
								"key":      "node-role.kubernetes.io/control-plane",
								"operator": "Exists",
							},
						},
					},
				},
			},
		},
	}
	smallRes := map[string]any{
		"requests": map[string]any{"cpu": "250m", "memory": "512Mi"},
		"limits":   map[string]any{"memory": "2Gi"},
	}
	return map[string]any{
		"router": map[string]any{
			"modelServers": map[string]any{
				"protocol": "http",
				"matchLabels": map[string]any{
					"llm-d.ai/guide": "jetson-cluster",
				},
				"targetPorts": []any{
					map[string]any{"number": 8000},
				},
			},
			"inferencePool": map[string]any{
				"failureMode": "FailOpen",
			},
			"epp": map[string]any{
				"replicas":  1,
				"resources": smallRes,
				"affinity":  routerAffinity,
			},
			"proxy": map[string]any{
				"enabled":   true,
				"resources": smallRes,
			},
		},
	}
}

func minimalObservabilityValues() map[string]any {
	// Do not embed Grafana admin passwords in source; set via custom values / Settings.
	return map[string]any{}
}

// cpuSimObservabilityValues is a Kind-friendly kube-prometheus-stack profile:
// small requests, no Alertmanager, emptyDir TSDB (no PVC).
func cpuSimObservabilityValues() map[string]any {
	small := map[string]any{
		"requests": map[string]any{"cpu": "50m", "memory": "256Mi"},
		"limits":   map[string]any{"cpu": "500m", "memory": "1Gi"},
	}
	out := map[string]any{
		"alertmanager": map[string]any{
			"enabled": false,
		},
		"prometheus": map[string]any{
			"prometheusSpec": map[string]any{
				"replicas":  1,
				"resources": small,
				// Avoid PVC binding issues on Kind / Docker Desktop.
				"storageSpec": map[string]any{},
			},
		},
		"prometheusOperator": map[string]any{
			"resources": small,
		},
		"grafana": map[string]any{
			"resources": small,
		},
		"kube-state-metrics": map[string]any{
			"resources": small,
		},
	}
	if p := os.Getenv("GRAFANA_PASSWORD"); p != "" {
		out["grafana"].(map[string]any)["adminPassword"] = p
	}
	return out
}

// labJetsonObservabilityValues keeps Prometheus/Grafana off GPU / model-server nodes.
func labJetsonObservabilityValues() map[string]any {
	preferRouter := map[string]any{
		"nodeAffinity": map[string]any{
			"preferredDuringSchedulingIgnoredDuringExecution": []any{
				map[string]any{
					"weight": 100,
					"preference": map[string]any{
						"matchExpressions": []any{
							map[string]any{
								"key":      "llm-d.ai/role",
								"operator": "In",
								"values":   []any{"router"},
							},
						},
					},
				},
				map[string]any{
					"weight": 90,
					"preference": map[string]any{
						"matchExpressions": []any{
							map[string]any{
								"key":      "node-role.kubernetes.io/control-plane",
								"operator": "Exists",
							},
						},
					},
				},
			},
			"requiredDuringSchedulingIgnoredDuringExecution": map[string]any{
				"nodeSelectorTerms": []any{
					map[string]any{
						"matchExpressions": []any{
							map[string]any{
								"key":      "llm-d.ai/role",
								"operator": "NotIn",
								"values":   []any{"model-server", "prefill", "decode"},
							},
						},
					},
				},
			},
		},
	}
	out := map[string]any{
		"grafana": map[string]any{
			"affinity": preferRouter,
		},
		"prometheus": map[string]any{
			"prometheusSpec": map[string]any{
				"affinity": preferRouter,
				"resources": map[string]any{
					"requests": map[string]any{"cpu": "100m", "memory": "512Mi"},
					"limits":   map[string]any{"memory": "2Gi"},
				},
			},
		},
		"alertmanager": map[string]any{
			"alertmanagerSpec": map[string]any{
				"affinity": preferRouter,
			},
		},
		"prometheusOperator": map[string]any{
			"affinity": preferRouter,
		},
		"kube-state-metrics": map[string]any{
			"affinity": preferRouter,
		},
	}
	// Optional: operator-supplied password via env (not committed defaults).
	if p := os.Getenv("GRAFANA_PASSWORD"); p != "" {
		out["grafana"].(map[string]any)["adminPassword"] = p
	}
	return out
}
