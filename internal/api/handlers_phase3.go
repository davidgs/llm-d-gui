package api

import (
	"net/http"
	"strings"

	"github.com/llm-d/llm-d-gui/internal/benchmark"
	"github.com/llm-d/llm-d-gui/internal/fleet"
)

// handleListClusters serves GET /api/clusters.
func (s *Server) handleListClusters(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, s.fleet.List())
}

// handleRegisterCluster serves POST /api/clusters.
func (s *Server) handleRegisterCluster(w http.ResponseWriter, r *http.Request) {
	var req struct {
		fleet.ClusterConfig
		Kubeconfig string `json:"kubeconfig"`
	}
	if err := readJSON(r, &req); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}
	if err := s.fleet.Register(req.ClusterConfig, req.Kubeconfig); err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusCreated, req.ClusterConfig)
}

// handlePoolImports serves GET /api/clusters/{id}/namespaces/{namespace}/pool-imports.
func (s *Server) handlePoolImports(w http.ResponseWriter, r *http.Request) {
	id, ns := r.PathValue("id"), r.PathValue("namespace")
	client, err := s.fleet.Client(r.Context(), id)
	if err != nil {
		writeJSON(w, http.StatusNotFound, map[string]string{"error": err.Error()})
		return
	}
	imports, err := client.ListPoolImports(r.Context(), ns)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, imports)
}

// handleStartBenchmark serves POST /api/namespaces/{namespace}/benchmarks.
func (s *Server) handleStartBenchmark(w http.ResponseWriter, r *http.Request) {
	ns := r.PathValue("namespace")
	var req benchmark.RunRequest
	if err := readJSON(r, &req); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}
	req.Namespace = ns
	status, err := s.benchmark.Start(r.Context(), req)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusCreated, status)
}

// handleGetBenchmark serves GET /api/namespaces/{namespace}/benchmarks/{id}.
func (s *Server) handleGetBenchmark(w http.ResponseWriter, r *http.Request) {
	ns, id := r.PathValue("namespace"), r.PathValue("id")
	status, err := s.benchmark.Refresh(r.Context(), ns, id)
	if err != nil {
		if s, ok := s.benchmark.Get(id); ok {
			writeJSON(w, http.StatusOK, s)
			return
		}
		writeJSON(w, http.StatusNotFound, map[string]string{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, status)
}

// handleListBenchmarks serves GET /api/namespaces/{namespace}/benchmarks.
func (s *Server) handleListBenchmarks(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, s.benchmark.List())
}

// handleDrift serves GET /api/namespaces/{namespace}/models/{name}/drift.
func (s *Server) handleDrift(w http.ResponseWriter, r *http.Request) {
	ns, name := r.PathValue("namespace"), r.PathValue("name")
	presetID := r.URL.Query().Get("presetId")
	if presetID == "" {
		rel, err := s.helm.GetRelease(r.Context(), ns, name)
		if err == nil {
			presetID = rel.PresetID
		}
	}
	report, err := s.drift.Detect(r.Context(), ns, name, presetID)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, report)
}

// handleStatic serves GET / and SPA assets with index.html fallback.
func (s *Server) handleStatic(w http.ResponseWriter, r *http.Request) {
	// Never SPA-fallback API routes — return JSON 404 instead of index.html.
	if strings.HasPrefix(r.URL.Path, "/api/") || r.URL.Path == "/api" {
		writeJSON(w, http.StatusNotFound, map[string]string{
			"error": "api route not found: " + r.URL.Path,
		})
		return
	}
	if s.staticFS == nil {
		http.NotFound(w, r)
		return
	}
	path := r.URL.Path
	if path == "/" || path == "" {
		path = "/index.html"
	}
	f, err := s.staticFS.Open(path)
	if err != nil {
		f, err = s.staticFS.Open("/index.html")
		if err != nil {
			http.NotFound(w, r)
			return
		}
	}
	defer f.Close()
	stat, _ := f.Stat()
	if stat.IsDir() {
		http.NotFound(w, r)
		return
	}
	if path == "/index.html" || path[len(path)-5:] == ".html" {
		w.Header().Set("Content-Type", "text/html")
	} else if len(path) > 3 && path[len(path)-3:] == ".js" {
		w.Header().Set("Content-Type", "application/javascript")
	} else if len(path) > 4 && path[len(path)-4:] == ".css" {
		w.Header().Set("Content-Type", "text/css")
	}
	http.ServeContent(w, r, path, stat.ModTime(), f.(interface {
		Read([]byte) (int, error)
		Seek(int64, int) (int64, error)
	}))
}
