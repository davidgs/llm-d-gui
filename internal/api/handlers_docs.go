package api

import (
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

// DocEntry is one documentation file exposed to the GUI.
type DocEntry struct {
	Path    string `json:"path"`
	Title   string `json:"title"`
	Section string `json:"section"`
}

var preferredDocOrder = []string{
	"deploy-enterprise.md",
	"architecture.md",
	"observability.md",
	"testing.md",
	"lab-rebuild.md",
	"remote-host.md",
	"llm-d-gui-phased-architecture.md",
	"llm-d-gui-feasibility.md",
	"api/http.md",
	"api/openapi.yaml",
	"api/go/README.md",
}

var docTitles = map[string]string{
	"deploy-enterprise.md":               "Deploy (enterprise)",
	"architecture.md":                    "Architecture",
	"observability.md":                   "Observability",
	"testing.md":                         "Testing",
	"lab-rebuild.md":                     "Lab rebuild",
	"remote-host.md":                     "Remote host (lab)",
	"llm-d-gui-phased-architecture.md":   "Phased architecture",
	"llm-d-gui-feasibility.md":           "Feasibility",
	"api/http.md":                        "HTTP API reference",
	"api/openapi.yaml":                   "OpenAPI (YAML)",
	"api/go/README.md":                   "Go packages index",
}

func (s *Server) docsRoot() string {
	root := strings.TrimSpace(s.cfg.DocsDir)
	if root == "" {
		root = "docs"
	}
	if !filepath.IsAbs(root) {
		wd, _ := os.Getwd()
		root = filepath.Join(wd, root)
	}
	return filepath.Clean(root)
}

func (s *Server) resolveDocPath(rel string) (string, error) {
	rel = strings.TrimSpace(rel)
	rel = strings.TrimPrefix(rel, "/")
	if rel == "" || strings.Contains(rel, "\x00") || strings.Contains(rel, "..") {
		return "", os.ErrInvalid
	}
	root := s.docsRoot()
	abs := filepath.Clean(filepath.Join(root, filepath.FromSlash(rel)))
	relCheck, err := filepath.Rel(root, abs)
	if err != nil || strings.HasPrefix(relCheck, "..") || filepath.IsAbs(relCheck) {
		return "", os.ErrPermission
	}
	ext := strings.ToLower(filepath.Ext(abs))
	switch ext {
	case ".md", ".markdown", ".yaml", ".yml", ".txt":
	default:
		return "", os.ErrInvalid
	}
	return abs, nil
}

func titleForDoc(rel string) string {
	if t, ok := docTitles[rel]; ok {
		return t
	}
	base := filepath.Base(rel)
	base = strings.TrimSuffix(base, filepath.Ext(base))
	base = strings.ReplaceAll(base, "-", " ")
	base = strings.ReplaceAll(base, "_", " ")
	if base == "" {
		return rel
	}
	return strings.ToUpper(base[:1]) + base[1:]
}

func sectionForDoc(rel string) string {
	switch {
	case strings.HasPrefix(rel, "api/go/"):
		return "Go packages"
	case strings.HasPrefix(rel, "api/"):
		return "HTTP API"
	default:
		return "Guides"
	}
}

// handleListDocs serves GET /api/docs — catalog of markdown/YAML docs under DOCS_DIR.
func (s *Server) handleListDocs(w http.ResponseWriter, r *http.Request) {
	root := s.docsRoot()
	st, err := os.Stat(root)
	if err != nil || !st.IsDir() {
		writeJSON(w, http.StatusOK, map[string]any{"docs": []DocEntry{}, "root": root, "message": "docs directory not found"})
		return
	}

	seen := map[string]bool{}
	var entries []DocEntry
	_ = filepath.WalkDir(root, func(path string, d os.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return nil
		}
		ext := strings.ToLower(filepath.Ext(path))
		if ext != ".md" && ext != ".markdown" && ext != ".yaml" && ext != ".yml" && ext != ".txt" {
			return nil
		}
		// Skip TypeDoc / generated HTML trees if present as non-doc noise under api/web
		rel, err := filepath.Rel(root, path)
		if err != nil {
			return nil
		}
		rel = filepath.ToSlash(rel)
		if strings.HasPrefix(rel, "api/web/") {
			return nil
		}
		seen[rel] = true
		entries = append(entries, DocEntry{
			Path:    rel,
			Title:   titleForDoc(rel),
			Section: sectionForDoc(rel),
		})
		return nil
	})

	orderIndex := map[string]int{}
	for i, p := range preferredDocOrder {
		orderIndex[p] = i
	}
	sort.SliceStable(entries, func(i, j int) bool {
		ai, aok := orderIndex[entries[i].Path]
		bj, bok := orderIndex[entries[j].Path]
		if aok && bok {
			return ai < bj
		}
		if aok {
			return true
		}
		if bok {
			return false
		}
		if entries[i].Section != entries[j].Section {
			return entries[i].Section < entries[j].Section
		}
		return entries[i].Path < entries[j].Path
	})

	writeJSON(w, http.StatusOK, map[string]any{
		"docs":         entries,
		"defaultPath":  "deploy-enterprise.md",
		"typedocAvailable": dirExists(filepath.Join(root, "api", "web", "index.html")),
	})
}

func dirExists(path string) bool {
	st, err := os.Stat(path)
	return err == nil && !st.IsDir()
}

// handleGetDoc serves GET /api/docs/file?path= — raw documentation content.
func (s *Server) handleGetDoc(w http.ResponseWriter, r *http.Request) {
	rel := r.URL.Query().Get("path")
	abs, err := s.resolveDocPath(rel)
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid path"})
		return
	}
	data, err := os.ReadFile(abs)
	if err != nil {
		if os.IsNotExist(err) {
			writeJSON(w, http.StatusNotFound, map[string]string{"error": "not found"})
			return
		}
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	ext := strings.ToLower(filepath.Ext(abs))
	ct := "text/plain"
	switch ext {
	case ".md", ".markdown":
		ct = "text/markdown"
	case ".yaml", ".yml":
		ct = "application/yaml"
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"path":        filepath.ToSlash(rel),
		"title":       titleForDoc(filepath.ToSlash(rel)),
		"section":     sectionForDoc(filepath.ToSlash(rel)),
		"contentType": ct,
		"content":     string(data),
	})
}
