// Command server is the llm-d-gui HTTP API and single-page application entrypoint.
package main

import (
	"context"
	"io/fs"
	"log"
	"net/http"
	"os"
	"path/filepath"

	"github.com/llm-d/llm-d-gui/internal/api"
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

// main wires configuration, Kubernetes/Helm clients, and the HTTP API + SPA server.
func main() {
	cfg := config.Load()

	kubeconfig := os.Getenv("KUBECONFIG")
	k8sClient, err := k8s.NewClient(kubeconfig)
	if err != nil {
		log.Fatalf("kubernetes client: %v", err)
	}

	helmClient := helm.NewClient(kubeconfig)

	presetDir := cfg.PresetsDir
	if !filepath.IsAbs(presetDir) {
		wd, _ := os.Getwd()
		presetDir = filepath.Join(wd, presetDir)
	}
	presetEngine, err := presets.NewEngine(presetDir)
	if err != nil {
		log.Fatalf("preset engine: %v", err)
	}

	authorizer := auth.New(k8sClient.Clientset, cfg.DisableAuth, cfg.UserIDHeader)
	watchHub := watch.NewHub(helmClient, k8sClient.Clientset)
	bootstrapSvc := bootstrap.New(k8sClient, helmClient)
	bootstrapSvc.RestorePersistedStatus(context.Background())

	fleetMgr, err := fleet.NewManager(cfg.ClustersConfigDir)
	if err != nil {
		log.Fatalf("fleet manager: %v", err)
	}

	benchRunner := benchmark.New(k8sClient)
	driftDetector := drift.New(helmClient, presetEngine)
	promClient := prom.New(cfg.PrometheusURL)
	grafanaClient := grafana.New(cfg.GrafanaBaseURL, cfg.GrafanaUser, cfg.GrafanaPassword)
	topoBuilder := topology.NewBuilder(k8sClient)

	webDir := os.Getenv("WEB_DIST_DIR")
	if webDir == "" {
		webDir = "web/dist"
	}
	var staticFS http.FileSystem
	if st, err := os.Stat(filepath.Join(webDir, "index.html")); err == nil && !st.IsDir() {
		staticFS = http.Dir(webDir)
		log.Printf("serving SPA from %s", webDir)
	} else if sub, err := fs.Sub(os.DirFS(webDir), "."); err == nil {
		// DirFS always constructs; Open will 404 if empty — warn clearly.
		staticFS = http.FS(sub)
		log.Printf("warning: %s/index.html missing — UI will 404 until you build the frontend (cd web && npm ci && npm run build)", webDir)
	}

	server := api.New(
		cfg, k8sClient, helmClient, presetEngine, authorizer, watchHub,
		bootstrapSvc, fleetMgr, benchRunner, driftDetector, promClient, grafanaClient, topoBuilder, staticFS,
	)

	addr := ":" + cfg.Port
	log.Printf("llm-d-gui listening on %s", addr)
	if err := http.ListenAndServe(addr, server.Handler()); err != nil {
		log.Fatal(err)
	}
}
