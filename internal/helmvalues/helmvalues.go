// Package helmvalues loads, merges, and validates Helm values YAML from allowlisted directories.
package helmvalues

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"sigs.k8s.io/yaml"
)

// EnvValuesDirs is the environment variable listing allowlisted values roots (colon-separated paths).
const EnvValuesDirs = "HELM_VALUES_DIRS"

// DefaultDirs are used when HELM_VALUES_DIRS is unset.
var DefaultDirs = []string{"./helm-values", "/root", "/helm-values"}

// Dirs returns the allowlisted root directories for values files.
func Dirs() []string {
	raw := strings.TrimSpace(os.Getenv(EnvValuesDirs))
	if raw == "" {
		return append([]string{}, DefaultDirs...)
	}
	var out []string
	for _, p := range strings.Split(raw, ":") {
		p = strings.TrimSpace(p)
		if p != "" {
			out = append(out, p)
		}
	}
	if len(out) == 0 {
		return append([]string{}, DefaultDirs...)
	}
	return out
}

// ParseYAML unmarshals Helm values YAML into a map.
func ParseYAML(data []byte) (map[string]any, error) {
	if len(strings.TrimSpace(string(data))) == 0 {
		return map[string]any{}, nil
	}
	var out map[string]any
	if err := yaml.Unmarshal(data, &out); err != nil {
		return nil, fmt.Errorf("parse values yaml: %w", err)
	}
	if out == nil {
		out = map[string]any{}
	}
	return out, nil
}

// ResolvePath ensures path is absolute, cleaned, and under an allowlisted root.
func ResolvePath(path string) (string, error) {
	path = strings.TrimSpace(path)
	if path == "" {
		return "", fmt.Errorf("empty values path")
	}
	if strings.Contains(path, "\x00") {
		return "", fmt.Errorf("invalid values path")
	}
	abs, err := filepath.Abs(path)
	if err != nil {
		return "", fmt.Errorf("resolve path: %w", err)
	}
	abs = filepath.Clean(abs)
	for _, root := range Dirs() {
		rootAbs, err := filepath.Abs(root)
		if err != nil {
			continue
		}
		rootAbs = filepath.Clean(rootAbs)
		rel, err := filepath.Rel(rootAbs, abs)
		if err != nil {
			continue
		}
		if rel == "." || (!strings.HasPrefix(rel, "..") && !filepath.IsAbs(rel)) {
			return abs, nil
		}
	}
	return "", fmt.Errorf("values path %q is outside allowlisted HELM_VALUES_DIRS (%s)", path, strings.Join(Dirs(), ":"))
}

// LoadFile reads and parses a values file from an allowlisted path.
func LoadFile(path string) (map[string]any, error) {
	abs, err := ResolvePath(path)
	if err != nil {
		return nil, err
	}
	data, err := os.ReadFile(abs)
	if err != nil {
		return nil, fmt.Errorf("read values file: %w", err)
	}
	return ParseYAML(data)
}

// DeepMerge merges src into a copy of dst. Nested maps are merged recursively;
// other values (including slices) are replaced by src. Later keys win.
func DeepMerge(dst, src map[string]any) map[string]any {
	out := deepCopyMap(dst)
	if src == nil {
		return out
	}
	if out == nil {
		out = map[string]any{}
	}
	for k, sv := range src {
		if svMap, ok := asMap(sv); ok {
			if dvMap, ok := asMap(out[k]); ok {
				out[k] = DeepMerge(dvMap, svMap)
				continue
			}
			out[k] = deepCopyMap(svMap)
			continue
		}
		out[k] = sv
	}
	return out
}

// Resolve merges base ← each path file ← inline YAML (later wins).
func Resolve(base map[string]any, paths []string, inlineYAML string) (map[string]any, error) {
	out := deepCopyMap(base)
	if out == nil {
		out = map[string]any{}
	}
	for _, p := range paths {
		p = strings.TrimSpace(p)
		if p == "" {
			continue
		}
		m, err := LoadFile(p)
		if err != nil {
			return nil, err
		}
		out = DeepMerge(out, m)
	}
	if strings.TrimSpace(inlineYAML) != "" {
		m, err := ParseYAML([]byte(inlineYAML))
		if err != nil {
			return nil, err
		}
		out = DeepMerge(out, m)
	}
	return out, nil
}

// ListFiles returns relative paths (from each allowlisted root) of .yaml/.yml files.
// prefix filters by path substring (case-sensitive).
func ListFiles(prefix string) ([]FileInfo, error) {
	var out []FileInfo
	seen := map[string]bool{}
	for _, root := range Dirs() {
		rootAbs, err := filepath.Abs(root)
		if err != nil {
			continue
		}
		rootAbs = filepath.Clean(rootAbs)
		st, err := os.Stat(rootAbs)
		if err != nil || !st.IsDir() {
			continue
		}
		_ = filepath.WalkDir(rootAbs, func(path string, d os.DirEntry, err error) error {
			if err != nil || d.IsDir() {
				return nil
			}
			ext := strings.ToLower(filepath.Ext(path))
			if ext != ".yaml" && ext != ".yml" {
				return nil
			}
			if prefix != "" && !strings.Contains(path, prefix) {
				return nil
			}
			if seen[path] {
				return nil
			}
			seen[path] = true
			rel, _ := filepath.Rel(rootAbs, path)
			out = append(out, FileInfo{
				Path: path,
				Name: rel,
				Root: rootAbs,
			})
			return nil
		})
	}
	return out, nil
}

// FileInfo describes an allowlisted values file discovered under a configured root.
type FileInfo struct {
	// Path is the absolute filesystem path to the file.
	Path string `json:"path"`
	// Name is the path relative to the allowlisted root.
	Name string `json:"name"`
	// Root is the absolute allowlisted directory containing the file.
	Root string `json:"root"`
}

func asMap(v any) (map[string]any, bool) {
	if v == nil {
		return nil, false
	}
	if m, ok := v.(map[string]any); ok {
		return m, true
	}
	// YAML may decode as map[string]interface{} already; handle map[interface{}]interface{} rarely.
	if m, ok := v.(map[string]interface{}); ok {
		return m, true
	}
	return nil, false
}

func deepCopyMap(m map[string]any) map[string]any {
	if m == nil {
		return nil
	}
	out := make(map[string]any, len(m))
	for k, v := range m {
		if child, ok := asMap(v); ok {
			out[k] = deepCopyMap(child)
		} else {
			out[k] = v
		}
	}
	return out
}
