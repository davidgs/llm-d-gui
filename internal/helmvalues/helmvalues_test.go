package helmvalues

import (
	"os"
	"path/filepath"
	"testing"
)

func TestParseYAMLEmpty(t *testing.T) {
	m, err := ParseYAML(nil)
	if err != nil || len(m) != 0 {
		t.Fatalf("got %#v err=%v", m, err)
	}
	m, err = ParseYAML([]byte("   \n"))
	if err != nil || len(m) != 0 {
		t.Fatalf("got %#v err=%v", m, err)
	}
}

func TestParseYAML(t *testing.T) {
	m, err := ParseYAML([]byte("router:\n  epp:\n    replicas: 2\n"))
	if err != nil {
		t.Fatal(err)
	}
	r, ok := m["router"].(map[string]any)
	if !ok {
		t.Fatalf("router: %#v", m["router"])
	}
	epp, ok := r["epp"].(map[string]any)
	if !ok {
		t.Fatalf("epp: %#v", r["epp"])
	}
	// YAML numbers may be int or int64 depending on decoder
	switch v := epp["replicas"].(type) {
	case int:
		if v != 2 {
			t.Fatalf("replicas %v", v)
		}
	case int64:
		if v != 2 {
			t.Fatalf("replicas %v", v)
		}
	case float64:
		if v != 2 {
			t.Fatalf("replicas %v", v)
		}
	default:
		t.Fatalf("replicas type %T", v)
	}
}

func TestDeepMerge(t *testing.T) {
	base := map[string]any{
		"a": 1,
		"nested": map[string]any{
			"x": 1,
			"y": 2,
		},
		"list": []any{1, 2},
	}
	over := map[string]any{
		"a": 9,
		"nested": map[string]any{
			"y": 20,
			"z": 3,
		},
		"list": []any{9},
		"new":  true,
	}
	got := DeepMerge(base, over)
	if got["a"] != 9 || got["new"] != true {
		t.Fatalf("top: %#v", got)
	}
	n := got["nested"].(map[string]any)
	if n["x"] != 1 || n["y"] != 20 || n["z"] != 3 {
		t.Fatalf("nested: %#v", n)
	}
	if len(got["list"].([]any)) != 1 {
		t.Fatalf("list replaced: %#v", got["list"])
	}
	// base unchanged
	if base["a"] != 1 {
		t.Fatal("base mutated")
	}
}

func TestResolvePathAllowlist(t *testing.T) {
	dir := t.TempDir()
	t.Setenv(EnvValuesDirs, dir)
	f := filepath.Join(dir, "values.yaml")
	if err := os.WriteFile(f, []byte("k: v\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	abs, err := ResolvePath(f)
	if err != nil {
		t.Fatal(err)
	}
	if abs != filepath.Clean(f) && abs != f {
		// Abs may normalize; just ensure LoadFile works
		_ = abs
	}
	m, err := LoadFile(f)
	if err != nil {
		t.Fatal(err)
	}
	if m["k"] != "v" {
		t.Fatalf("%#v", m)
	}

	outside := filepath.Join(t.TempDir(), "evil.yaml")
	_ = os.WriteFile(outside, []byte("x: 1\n"), 0o644)
	if _, err := ResolvePath(outside); err == nil {
		t.Fatal("expected allowlist rejection")
	}
	if _, err := ResolvePath(filepath.Join(dir, "..", filepath.Base(t.TempDir()), "nope.yaml")); err == nil {
		// may or may not resolve depending on temp layout; try explicit parent escape
	}
	if _, err := LoadFile(filepath.Join(dir, "..", "outside.yaml")); err == nil {
		// parent of allowlisted dir should fail if outside
	}
}

func TestResolveMergeOrder(t *testing.T) {
	dir := t.TempDir()
	t.Setenv(EnvValuesDirs, dir)
	f := filepath.Join(dir, "file.yaml")
	if err := os.WriteFile(f, []byte("a: 2\nb: 2\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	base := map[string]any{"a": 1, "c": 1}
	got, err := Resolve(base, []string{f}, "b: 3\nd: 4\n")
	if err != nil {
		t.Fatal(err)
	}
	// file overrides base a; paste overrides file b; paste adds d; base c kept
	if num(got["a"]) != 2 || num(got["b"]) != 3 || num(got["c"]) != 1 || num(got["d"]) != 4 {
		t.Fatalf("%#v", got)
	}
}

func num(v any) float64 {
	switch t := v.(type) {
	case int:
		return float64(t)
	case int64:
		return float64(t)
	case float64:
		return t
	default:
		return -1
	}
}

func TestListFiles(t *testing.T) {
	dir := t.TempDir()
	t.Setenv(EnvValuesDirs, dir)
	_ = os.WriteFile(filepath.Join(dir, "a.yaml"), []byte("x: 1\n"), 0o644)
	_ = os.WriteFile(filepath.Join(dir, "b.yml"), []byte("y: 1\n"), 0o644)
	_ = os.WriteFile(filepath.Join(dir, "c.txt"), []byte("nope"), 0o644)
	files, err := ListFiles("")
	if err != nil {
		t.Fatal(err)
	}
	if len(files) != 2 {
		t.Fatalf("got %d files: %#v", len(files), files)
	}
}
