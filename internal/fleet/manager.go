// Package fleet registers additional kubeconfigs and resolves per-cluster k8s clients.
package fleet

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sync"

	"github.com/llm-d/llm-d-gui/internal/k8s"
)

// ClusterConfig describes a registered fleet cluster (kubeconfig stored on disk).
type ClusterConfig struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	Description string `json:"description"`
	Kubeconfig  string `json:"-"`
}

// Manager persists cluster registrations and caches Kubernetes clients.
type Manager struct {
	dir      string
	mu       sync.RWMutex
	clusters map[string]*ClusterConfig
	clients  map[string]*k8s.Client
}

// NewManager loads existing cluster JSON files from dir and creates the directory if needed.
func NewManager(dir string) (*Manager, error) {
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return nil, err
	}
	m := &Manager{dir: dir, clusters: map[string]*ClusterConfig{}, clients: map[string]*k8s.Client{}}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return m, nil
	}
	for _, e := range entries {
		if e.IsDir() {
			continue
		}
		data, err := os.ReadFile(filepath.Join(dir, e.Name()))
		if err != nil {
			continue
		}
		var cfg ClusterConfig
		if err := json.Unmarshal(data, &cfg); err != nil {
			continue
		}
		m.clusters[cfg.ID] = &cfg
	}
	return m, nil
}

// List returns registered clusters without kubeconfig paths.
func (m *Manager) List() []ClusterConfig {
	m.mu.RLock()
	defer m.mu.RUnlock()
	var list []ClusterConfig
	for _, c := range m.clusters {
		list = append(list, ClusterConfig{ID: c.ID, Name: c.Name, Description: c.Description})
	}
	return list
}

// Register saves cluster metadata and kubeconfig, then connects a Kubernetes client.
func (m *Manager) Register(cfg ClusterConfig, kubeconfigContent string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	path := filepath.Join(m.dir, cfg.ID+".json")
	kcPath := filepath.Join(m.dir, cfg.ID+".kubeconfig")
	if err := os.WriteFile(kcPath, []byte(kubeconfigContent), 0o600); err != nil {
		return err
	}
	cfg.Kubeconfig = kcPath
	data, _ := json.Marshal(cfg)
	if err := os.WriteFile(path, data, 0o644); err != nil {
		return err
	}
	m.clusters[cfg.ID] = &cfg
	client, err := k8s.NewClient(kcPath)
	if err != nil {
		return err
	}
	m.clients[cfg.ID] = client
	return nil
}

// Client returns a connected k8s.Client for the given cluster ID.
func (m *Manager) Client(ctx context.Context, id string) (*k8s.Client, error) {
	m.mu.RLock()
	client, ok := m.clients[id]
	cfg := m.clusters[id]
	m.mu.RUnlock()
	if ok {
		return client, nil
	}
	if cfg == nil {
		return nil, fmt.Errorf("cluster %q not found", id)
	}
	client, err := k8s.NewClient(cfg.Kubeconfig)
	if err != nil {
		return nil, err
	}
	m.mu.Lock()
	m.clients[id] = client
	m.mu.Unlock()
	return client, nil
}
