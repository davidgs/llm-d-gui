package bootstrap

import (
	"context"
	"fmt"
	"sync"
	"time"

	"github.com/llm-d/llm-d-gui/internal/helm"
	"github.com/llm-d/llm-d-gui/internal/k8s"
)

type Status string

const (
	StatusIdle       Status = "idle"
	StatusPreflight  Status = "preflight"
	StatusInstalling Status = "installing"
	StatusReady      Status = "ready"
	StatusFailed     Status = "failed"
)

type PreflightResult struct {
	CRDs           []k8s.CRDCheck `json:"crds"`
	HasGPU         bool           `json:"hasGpu"`
	StorageClasses []string       `json:"storageClasses"`
	Errors         []string       `json:"errors,omitempty"`
	Ready          bool           `json:"ready"`
}

type InstallRequest struct {
	Namespace    string `json:"namespace"`
	ReleaseName  string `json:"releaseName"`
	ChartRepo    string `json:"chartRepo"`
	ChartName    string `json:"chartName"`
	ChartVersion string `json:"chartVersion"`
	StorageClass string `json:"storageClass"`
	HFTokenSecret string `json:"hfTokenSecret"`
}

type InstallStatus struct {
	Status    Status    `json:"status"`
	Message   string    `json:"message,omitempty"`
	StartedAt time.Time `json:"startedAt,omitempty"`
	EndedAt   time.Time `json:"endedAt,omitempty"`
}

type Service struct {
	k8s  *k8s.Client
	helm *helm.Client
	mu   sync.Mutex
	last InstallStatus
}

func New(k8sClient *k8s.Client, helmClient *helm.Client) *Service {
	return &Service{k8s: k8sClient, helm: helmClient, last: InstallStatus{Status: StatusIdle}}
}

func (s *Service) Preflight(ctx context.Context, namespace string) (*PreflightResult, error) {
	result := &PreflightResult{
		CRDs: s.k8s.Registry.PreflightCRDs(ctx),
	}
	for _, c := range result.CRDs {
		if !c.Found && (c.Plural == "gateways" || c.Plural == "inferencepools") {
			result.Errors = append(result.Errors, fmt.Sprintf("%s not installed", c.Name))
		}
	}
	gpu, err := s.k8s.HasGPUNodes(ctx)
	if err == nil {
		result.HasGPU = gpu
	}
	sc, err := s.k8s.ListStorageClasses(ctx)
	if err == nil {
		result.StorageClasses = sc
	}
	result.Ready = len(result.Errors) == 0
	return result, nil
}

func (s *Service) Install(ctx context.Context, req InstallRequest) error {
	s.mu.Lock()
	s.last = InstallStatus{Status: StatusInstalling, StartedAt: time.Now().UTC(), Message: "Installing llm-d-infra"}
	s.mu.Unlock()

	values := map[string]any{}
	if req.StorageClass != "" {
		values["global"] = map[string]any{"storageClass": req.StorageClass}
	}

	_, err := s.helm.InstallOrUpgrade(ctx, helm.InstallRequest{
		ReleaseName: req.ReleaseName,
		Namespace:   req.Namespace,
		ChartRepo:   req.ChartRepo,
		ChartName:   req.ChartName,
		ChartVer:    req.ChartVersion,
		Values:      values,
		PresetID:    "infra",
	})

	s.mu.Lock()
	defer s.mu.Unlock()
	if err != nil {
		s.last = InstallStatus{Status: StatusFailed, Message: err.Error(), EndedAt: time.Now().UTC()}
		return err
	}
	s.last = InstallStatus{Status: StatusReady, Message: "llm-d-infra installed", EndedAt: time.Now().UTC()}
	return nil
}

func (s *Service) Status() InstallStatus {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.last
}
