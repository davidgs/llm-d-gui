#!/usr/bin/env bash
# Generate Go package reference markdown under docs/api/go/ (godoc → Markdown).
set -euo pipefail
ROOT="$(cd "$(dirname "$0")/.." && pwd)"
OUT="$ROOT/docs/api/go"
mkdir -p "$OUT"

# One page per package under internal/ (+ cmd/server).
pkgs=(
  ./cmd/server
  ./internal/api
  ./internal/auth
  ./internal/benchmark
  ./internal/bootstrap
  ./internal/config
  ./internal/drift
  ./internal/fleet
  ./internal/grafana
  ./internal/helm
  ./internal/helmvalues
  ./internal/k8s
  ./internal/presets
  ./internal/prom
  ./internal/topology
  ./internal/validator
  ./internal/watch
)

INDEX="$OUT/README.md"
{
  echo "# llm-d-gui Go packages"
  echo
  echo "Generated package documentation from godoc comments."
  echo "Regenerate with \`make docs-go\`."
  echo
  echo "For an interactive browser UI (pkgsite):"
  echo
  echo '```bash'
  echo "make docs-go-serve   # http://127.0.0.1:6060"
  echo '```'
  echo
  echo "| Package | Doc |"
  echo "|---------|------|"
} >"$INDEX"

cd "$ROOT"
for pkg in "${pkgs[@]}"; do
  name="${pkg#./}"
  slug="${name//\//-}"
  file="$OUT/${slug}.md"
  {
    echo "# Package \`${name}\`"
    echo
    go doc -all "$pkg" 2>/dev/null || go doc "$pkg"
  } >"$file"
  echo "| \`${name}\` | [${slug}.md](./${slug}.md) |" >>"$INDEX"
done

echo "wrote $OUT ($(ls "$OUT" | wc -l | tr -d ' ') files)"
