#!/usr/bin/env bash
# Start llm-d-gui on llm-d-host with observability wired to the cluster stack.
set -euo pipefail
cd "$(dirname "$0")/.."

export KUBECONFIG="${KUBECONFIG:-/root/.kube/config}"
export APP_DISABLE_AUTH="${APP_DISABLE_AUTH:-true}"

# ClusterIP of Prometheus (stable enough on this small cluster; refresh if needed)
PROM_IP=$(kubectl -n llm-d-monitoring get svc llmd-kube-prometheus-stack-prometheus -o jsonpath='{.spec.clusterIP}' 2>/dev/null || true)
export PROMETHEUS_URL="${PROMETHEUS_URL:-http://${PROM_IP}:9090}"

GPORT=$(kubectl -n llm-d-monitoring get svc llmd-grafana -o jsonpath='{.spec.ports[0].nodePort}' 2>/dev/null || echo 30776)
export GRAFANA_BASE_URL="${GRAFANA_BASE_URL:-http://llm-d-host.local:${GPORT}}"
export GRAFANA_USER="${GRAFANA_USER:-admin}"
export GRAFANA_PASSWORD="${GRAFANA_PASSWORD:-admin}"

pkill -f '/root/llm-d-gui/bin/llm-d-gui' 2>/dev/null || true
pkill -f './bin/llm-d-gui' 2>/dev/null || true
sleep 1

if [[ ! -x bin/llm-d-gui ]]; then
  go build -buildvcs=false -o bin/llm-d-gui ./cmd/server
fi

nohup ./bin/llm-d-gui >/tmp/llm-d-gui.log 2>&1 &
echo "llm-d-gui pid=$!"
echo "PROMETHEUS_URL=$PROMETHEUS_URL"
echo "GRAFANA_BASE_URL=$GRAFANA_BASE_URL"
