// Package helm installs, upgrades, and lists Helm releases managed by llm-d-gui.
package helm

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"helm.sh/helm/v3/pkg/action"
	"helm.sh/helm/v3/pkg/chart/loader"
	"helm.sh/helm/v3/pkg/cli"
	"helm.sh/helm/v3/pkg/release"
	"helm.sh/helm/v3/pkg/storage/driver"
	"k8s.io/cli-runtime/pkg/genericclioptions"
)

// ManagedByAnnotation is the release label key marking GUI-managed installs.
const ManagedByAnnotation = "llm-d.ai/managed-by"
// ManagedByValue is the release label value for llm-d-gui-managed releases.
const ManagedByValue = "llm-d-gui"

// Client runs Helm 3 actions against the cluster using optional kubeconfig path.
type Client struct {
	settings   *cli.EnvSettings
	kubeConfig string
}

// NewClient returns a Helm client. kubeConfig may be empty to use default loading rules.
func NewClient(kubeConfig string) *Client {
	settings := cli.New()
	if kubeConfig != "" {
		settings.KubeConfig = kubeConfig
	}
	return &Client{settings: settings, kubeConfig: kubeConfig}
}

func (c *Client) actionConfig(namespace string) (*action.Configuration, error) {
	configFlags := genericclioptions.NewConfigFlags(true)
	if c.kubeConfig != "" {
		configFlags.KubeConfig = &c.kubeConfig
	}
	actionConfig := new(action.Configuration)
	if err := actionConfig.Init(configFlags, namespace, os.Getenv("HELM_DRIVER"), func(format string, v ...interface{}) {}); err != nil {
		return nil, err
	}
	return actionConfig, nil
}

// ReleaseSummary is a JSON-friendly view of a Helm release relevant to the GUI.
type ReleaseSummary struct {
	Name       string            `json:"name"`
	Namespace  string            `json:"namespace"`
	Status     string            `json:"status"`
	Chart      string            `json:"chart"`
	AppVersion string            `json:"appVersion"`
	Revision   int               `json:"revision"`
	Updated    time.Time         `json:"updated"`
	Labels     map[string]string `json:"labels,omitempty"`
	PresetID   string            `json:"presetId,omitempty"`
	ModelName  string            `json:"modelName,omitempty"`
}

// ListReleases returns GUI-managed releases in namespace.
func (c *Client) ListReleases(ctx context.Context, namespace string) ([]*ReleaseSummary, error) {
	cfg, err := c.actionConfig(namespace)
	if err != nil {
		return nil, err
	}
	list := action.NewList(cfg)
	list.All = true
	releases, err := list.Run()
	if err != nil {
		return nil, err
	}
	var summaries []*ReleaseSummary
	for _, rel := range releases {
		if !isManaged(rel) {
			continue
		}
		summaries = append(summaries, releaseToSummary(rel))
	}
	return summaries, nil
}

// GetRelease returns summary metadata for an installed release by name.
func (c *Client) GetRelease(ctx context.Context, namespace, name string) (*ReleaseSummary, error) {
	cfg, err := c.actionConfig(namespace)
	if err != nil {
		return nil, err
	}
	get := action.NewGet(cfg)
	rel, err := get.Run(name)
	if err != nil {
		return nil, err
	}
	return releaseToSummary(rel), nil
}

// GetReleaseValues returns the computed values map for an installed release.
func (c *Client) GetReleaseValues(ctx context.Context, namespace, name string) (map[string]any, error) {
	cfg, err := c.actionConfig(namespace)
	if err != nil {
		return nil, err
	}
	get := action.NewGetValues(cfg)
	return get.Run(name)
}

// InstallRequest describes a chart install or upgrade performed by the GUI.
type InstallRequest struct {
	ReleaseName string
	Namespace   string
	ChartPath   string
	ChartRepo   string
	ChartName   string
	ChartVer    string
	Values      map[string]any
	PresetID    string
}

// InstallOrUpgrade installs req or upgrades an existing release with the same name.
func (c *Client) InstallOrUpgrade(ctx context.Context, req InstallRequest) (*release.Release, error) {
	cfg, err := c.actionConfig(req.Namespace)
	if err != nil {
		return nil, err
	}

	chartPath := req.ChartPath
	if chartPath == "" && req.ChartRepo != "" {
		chartPath, err = c.pullChart(req.ChartRepo, req.ChartName, req.ChartVer)
		if err != nil {
			return nil, err
		}
	}
	if chartPath == "" {
		return nil, fmt.Errorf("chart path or repo required")
	}

	chart, err := loader.Load(chartPath)
	if err != nil {
		return nil, fmt.Errorf("load chart: %w", err)
	}

	install := action.NewInstall(cfg)
	install.ReleaseName = req.ReleaseName
	install.Namespace = req.Namespace
	install.CreateNamespace = false
	install.Labels = map[string]string{
		ManagedByAnnotation: ManagedByValue,
		"llm-d.ai/preset-id": req.PresetID,
	}

	upgrade := action.NewUpgrade(cfg)
	upgrade.Namespace = req.Namespace
	upgrade.Labels = install.Labels

	hist := action.NewHistory(cfg)
	hist.Max = 1
	_, histErr := hist.Run(req.ReleaseName)
	if histErr == driver.ErrReleaseNotFound {
		rel, err := install.Run(chart, req.Values)
		if err != nil && releaseAlreadyExists(err) {
			return upgrade.Run(req.ReleaseName, chart, req.Values)
		}
		return rel, err
	}
	if histErr != nil {
		return nil, histErr
	}
	return upgrade.Run(req.ReleaseName, chart, req.Values)
}

func releaseAlreadyExists(err error) bool {
	msg := strings.ToLower(err.Error())
	return strings.Contains(msg, "already exists") ||
		strings.Contains(msg, "cannot re-use a name")
}

// Uninstall removes the named release from namespace.
func (c *Client) Uninstall(ctx context.Context, namespace, name string) error {
	cfg, err := c.actionConfig(namespace)
	if err != nil {
		return err
	}
	uninstall := action.NewUninstall(cfg)
	_, err = uninstall.Run(name)
	return err
}

// TemplateDryRun renders the manifest that would be installed without applying it.
func (c *Client) TemplateDryRun(ctx context.Context, req InstallRequest) (string, error) {
	cfg, err := c.actionConfig(req.Namespace)
	if err != nil {
		return "", err
	}
	chartPath := req.ChartPath
	if chartPath == "" {
		chartPath, err = c.pullChart(req.ChartRepo, req.ChartName, req.ChartVer)
		if err != nil {
			return "", err
		}
	}
	chart, err := loader.Load(chartPath)
	if err != nil {
		return "", err
	}
	install := action.NewInstall(cfg)
	install.DryRun = true
	install.ReleaseName = req.ReleaseName
	install.Namespace = req.Namespace
	rel, err := install.Run(chart, req.Values)
	if err != nil {
		return "", err
	}
	return rel.Manifest, nil
}

func (c *Client) pullChart(repo, name, version string) (string, error) {
	pull := action.NewPullWithOpts(action.WithConfig(&action.Configuration{}))
	pull.Settings = c.settings
	pull.Version = version
	dir, err := os.MkdirTemp("", "llm-d-gui-chart-*")
	if err != nil {
		return "", err
	}
	pull.DestDir = dir

	var chartRef string
	if strings.HasPrefix(repo, "oci://") {
		chartRef = strings.TrimRight(repo, "/") + "/" + name
	} else {
		pull.RepoURL = repo
		chartRef = name
	}
	_, err = pull.Run(chartRef)
	if err != nil {
		return "", err
	}
	matches, _ := filepath.Glob(filepath.Join(dir, name+"-*.tgz"))
	if len(matches) == 0 {
		matches, _ = filepath.Glob(filepath.Join(dir, "*.tgz"))
	}
	if len(matches) == 0 {
		return "", fmt.Errorf("chart not found after pull")
	}
	return matches[0], nil
}

func isManaged(rel *release.Release) bool {
	if rel.Labels != nil && rel.Labels[ManagedByAnnotation] == ManagedByValue {
		return true
	}
	if rel.Chart != nil && rel.Chart.Metadata != nil {
		name := rel.Chart.Metadata.Name
		switch name {
		case "llm-d-modelservice", "llm-d-infra", "llm-d", "llm-d-router", "llm-d-router-standalone", "inferencepool":
			return true
		}
	}
	// Include any release that looks llm-d related by name
	n := rel.Name
	if containsName(n, "llm-d") || containsName(n, "vllm") || containsName(n, "modelservice") {
		return true
	}
	return false
}

func containsName(s, sub string) bool {
	for i := 0; i+len(sub) <= len(s); i++ {
		if s[i:i+len(sub)] == sub {
			return true
		}
	}
	return false
}

func releaseToSummary(rel *release.Release) *ReleaseSummary {
	s := &ReleaseSummary{
		Name:       rel.Name,
		Namespace:  rel.Namespace,
		Status:     string(rel.Info.Status),
		Revision:   rel.Version,
		Updated:    rel.Info.LastDeployed.Time,
		Labels:     rel.Labels,
	}
	if rel.Chart != nil && rel.Chart.Metadata != nil {
		s.Chart = rel.Chart.Metadata.Name
		s.AppVersion = rel.Chart.Metadata.AppVersion
	}
	if rel.Labels != nil {
		s.PresetID = rel.Labels["llm-d.ai/preset-id"]
	}
	if rel.Config != nil {
		if ma, ok := rel.Config["modelArtifacts"].(map[string]any); ok {
			if name, ok := ma["name"].(string); ok {
				s.ModelName = name
			}
		}
	}
	return s
}

// GetInfraStatus returns release summary for the infrastructure/router Helm release.
func (c *Client) GetInfraStatus(ctx context.Context, namespace, releaseName string) (*ReleaseSummary, error) {
	cfg, err := c.actionConfig(namespace)
	if err != nil {
		return nil, err
	}
	get := action.NewGet(cfg)
	rel, err := get.Run(releaseName)
	if err != nil {
		return nil, err
	}
	return releaseToSummary(rel), nil
}
