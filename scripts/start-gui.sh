#!/usr/bin/env bash
# Start llm-d-gui on the lab host (single process: Go API + static SPA).
# The UI is served from web/dist — there is no separate Vite/dev server.
set -euo pipefail
cd "$(dirname "$0")/.."
ROOT="$(pwd)"

export KUBECONFIG="${KUBECONFIG:-/root/.kube/config}"
export APP_DISABLE_AUTH="${APP_DISABLE_AUTH:-true}"
export WEB_DIST_DIR="${WEB_DIST_DIR:-$ROOT/web/dist}"
export PRESETS_DIR="${PRESETS_DIR:-$ROOT/presets/v1}"

MON_NS="${MONITORING_NAMESPACE:-llm-d-monitoring}"
OBS_CM_NS="${BOOTSTRAP_STATUS_NAMESPACE:-llm-d-gui}"

# Prefer observability ConfigMap written by Bootstrap wire-gui (survives GUI restarts).
# Ignore in-cluster DNS (*.svc) — the lab GUI runs on the host and cannot resolve it.
load_observability_configmap() {
  local prom graf
  prom=$(kubectl -n "$OBS_CM_NS" get cm llm-d-gui-observability -o jsonpath='{.data.PROMETHEUS_URL}' 2>/dev/null || true)
  graf=$(kubectl -n "$OBS_CM_NS" get cm llm-d-gui-observability -o jsonpath='{.data.GRAFANA_BASE_URL}' 2>/dev/null || true)
  if [[ -n "$prom" && "$prom" != *".svc"* && -z "${PROMETHEUS_URL:-}" ]]; then
    PROMETHEUS_URL="$prom"
  fi
  if [[ -n "$graf" && "$graf" != *".svc"* && -z "${GRAFANA_BASE_URL:-}" ]]; then
    GRAFANA_BASE_URL="$graf"
  fi
}
load_observability_configmap

# Drop stale in-cluster URLs from the environment as well.
if [[ "${PROMETHEUS_URL:-}" == *".svc"* ]]; then
  unset PROMETHEUS_URL || true
fi
if [[ "${GRAFANA_BASE_URL:-}" == *".svc"* ]]; then
  unset GRAFANA_BASE_URL || true
fi

# Discover Prometheus / Grafana. Helm truncates names (…-stac-prometheus), so
# never hard-code the full Service name — match by label / name pattern.
discover_prometheus_url() {
  local ip port svc
  # Prefer the kube-prometheus-stack Prometheus Service (not headless operated).
  svc=$(kubectl -n "$MON_NS" get svc -o jsonpath='{range .items[*]}{.metadata.name}{"\t"}{.spec.clusterIP}{"\t"}{range .spec.ports[*]}{.name}{":"}{.port}{" "}{end}{"\n"}{end}' 2>/dev/null \
    | awk -F'\t' '
        $2 != "" && $2 != "None" && $1 ~ /prometheus/ && $1 !~ /operated|node-exporter|operator|alertmanager/ {
          if ($3 ~ /(^| )(http-web|web)?:9090 / || $3 ~ /:9090 /) { print $1; exit }
        }
      ')
  if [[ -z "${svc:-}" ]]; then
    svc=$(kubectl -n "$MON_NS" get svc -l app.kubernetes.io/name=prometheus -o jsonpath='{.items[0].metadata.name}' 2>/dev/null || true)
  fi
  if [[ -z "${svc:-}" ]]; then
    echo ""
    return 0
  fi
  ip=$(kubectl -n "$MON_NS" get svc "$svc" -o jsonpath='{.spec.clusterIP}' 2>/dev/null || true)
  port=$(kubectl -n "$MON_NS" get svc "$svc" -o jsonpath='{.spec.ports[?(@.name=="http-web")].port}' 2>/dev/null || true)
  port="${port:-$(kubectl -n "$MON_NS" get svc "$svc" -o jsonpath='{.spec.ports[0].port}' 2>/dev/null || true)}"
  port="${port:-9090}"
  if [[ -z "$ip" || "$ip" == "None" ]]; then
    echo ""
    return 0
  fi
  echo "http://${ip}:${port}"
}

discover_grafana_url() {
  local ip port np svc host
  svc=$(kubectl -n "$MON_NS" get svc -l app.kubernetes.io/name=grafana -o jsonpath='{.items[0].metadata.name}' 2>/dev/null || true)
  if [[ -z "${svc:-}" ]]; then
    svc=$(kubectl -n "$MON_NS" get svc -o name 2>/dev/null | grep -E 'grafana$' | head -1 | sed 's|.*/||' || true)
  fi
  host="${GRAFANA_HOST:-llm-d-host.local}"
  if [[ -n "${svc:-}" ]]; then
    np=$(kubectl -n "$MON_NS" get svc "$svc" -o jsonpath='{.spec.ports[0].nodePort}' 2>/dev/null || true)
    if [[ -n "$np" ]]; then
      echo "http://${host}:${np}"
      return 0
    fi
    # ClusterIP fallback (works on the lab host / in-cluster)
    ip=$(kubectl -n "$MON_NS" get svc "$svc" -o jsonpath='{.spec.clusterIP}' 2>/dev/null || true)
    port=$(kubectl -n "$MON_NS" get svc "$svc" -o jsonpath='{.spec.ports[0].port}' 2>/dev/null || true)
    if [[ -n "$ip" && "$ip" != "None" ]]; then
      echo "http://${ip}:${port:-80}"
      return 0
    fi
  fi
  echo "http://${host}:30776"
}

if [[ -z "${PROMETHEUS_URL:-}" ]]; then
  PROMETHEUS_URL="$(discover_prometheus_url)"
fi
if [[ -z "${PROMETHEUS_URL:-}" ]]; then
  unset PROMETHEUS_URL || true
  echo "warning: could not discover Prometheus in ${MON_NS}; KPIs disabled (unset PROMETHEUS_URL)" >&2
else
  export PROMETHEUS_URL
fi

if [[ -z "${GRAFANA_BASE_URL:-}" ]]; then
  # Only set Grafana when monitoring namespace still has a grafana Service.
  if kubectl -n "$MON_NS" get svc -l app.kubernetes.io/name=grafana -o name 2>/dev/null | grep -q .; then
    GRAFANA_BASE_URL="$(discover_grafana_url)"
  else
    unset GRAFANA_BASE_URL || true
  fi
fi
if [[ -n "${GRAFANA_BASE_URL:-}" ]]; then
  export GRAFANA_BASE_URL
  # Credentials must come from the environment or Settings — no default password.
  [[ -n "${GRAFANA_USER:-}" ]] && export GRAFANA_USER
  [[ -n "${GRAFANA_PASSWORD:-}" ]] && export GRAFANA_PASSWORD
else
  unset GRAFANA_BASE_URL GRAFANA_USER GRAFANA_PASSWORD || true
fi

need_web_build=0
if [[ "${REBUILD_WEB:-0}" == "1" ]]; then
  need_web_build=1
elif [[ ! -f "$WEB_DIST_DIR/index.html" ]]; then
  need_web_build=1
fi

if [[ "$need_web_build" -eq 1 ]]; then
  if ! command -v npm >/dev/null 2>&1; then
    echo "error: web/dist missing and npm is not installed; install Node 20+ or copy a built web/dist" >&2
    exit 1
  fi
  echo "Building frontend → $WEB_DIST_DIR"
  (cd web && npm ci && npm run build)
fi

if [[ ! -f "$WEB_DIST_DIR/index.html" ]]; then
  echo "error: $WEB_DIST_DIR/index.html not found after build" >&2
  exit 1
fi

need_go_build=0
if [[ "${REBUILD_GO:-0}" == "1" ]]; then
  need_go_build=1
elif [[ ! -x bin/llm-d-gui ]]; then
  need_go_build=1
fi

if [[ "$need_go_build" -eq 1 ]]; then
  echo "Building backend → bin/llm-d-gui"
  go build -buildvcs=false -o bin/llm-d-gui ./cmd/server
fi

pkill -f '/root/llm-d-gui/bin/llm-d-gui' 2>/dev/null || true
pkill -f "$ROOT/bin/llm-d-gui" 2>/dev/null || true
# Avoid matching this script itself
pkill -f '[.]/bin/llm-d-gui' 2>/dev/null || true
sleep 1

nohup ./bin/llm-d-gui >/tmp/llm-d-gui.log 2>&1 &
pid=$!
echo "llm-d-gui pid=$pid"
echo "WEB_DIST_DIR=$WEB_DIST_DIR"
echo "PROMETHEUS_URL=${PROMETHEUS_URL:-<unset>}"
echo "GRAFANA_BASE_URL=${GRAFANA_BASE_URL:-<unset>}"
echo "UI: http://llm-d-host.local:8080  (SPA served by Go from web/dist)"

# Quick smoke: fail loudly if the process died or index is not served
sleep 1
if ! kill -0 "$pid" 2>/dev/null; then
  echo "error: llm-d-gui exited; see /tmp/llm-d-gui.log" >&2
  tail -50 /tmp/llm-d-gui.log >&2 || true
  exit 1
fi
code=$(curl -sS -o /dev/null -w '%{http_code}' "http://127.0.0.1:${PORT:-8080}/" || echo 000)
if [[ "$code" != "200" ]]; then
  echo "warning: GET / returned HTTP $code (expected 200); check /tmp/llm-d-gui.log" >&2
fi
if [[ -n "${PROMETHEUS_URL:-}" ]]; then
  mcode=$(curl -sS -o /dev/null -w '%{http_code}' "${PROMETHEUS_URL}/api/v1/query?query=up" || echo 000)
  echo "Prometheus probe: ${PROMETHEUS_URL}/api/v1/query → HTTP ${mcode}"
fi
