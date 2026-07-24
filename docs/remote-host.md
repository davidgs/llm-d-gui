# Remote host (`llm-d-host`)

Operational notes for developing against the physical `llm-d-host.local` cluster.
Prefer the local git clone at `/Users/davidgs/github.com/llm-d-gui` as source of
truth; sync to the host when deploying.

## Paths

**On the host (SSH):** `/root/llm-d-gui`

**Mountain Duck (writable WebDAV mount):**

```
/Users/davidgs/Library/Application Support/Mountain Duck/Volumes.noindex/llm-d-host.local – WebDAV (HTTP).localized
```

That volume root maps to `/root/llm-d-gui`. Mount names include an en-dash (`–`)
and a protocol suffix.

Legacy Cyberduck Group Containers path is often **read-only** — prefer the
Volumes.noindex path above or `rsync`/`scp` over SSH.

## Sync and restart

Typical deploy from the Mac clone:

```bash
# Example: sync changed trees
rsync -avz internal/topology/ root@llm-d-host.local:/root/llm-d-gui/internal/topology/
rsync -avz web/src/pages/TopologyPage.tsx root@llm-d-host.local:/root/llm-d-gui/web/src/pages/
rsync -avz web/dist/ root@llm-d-host.local:/root/llm-d-gui/web/dist/

ssh root@llm-d-host.local 'cd /root/llm-d-gui && go build -buildvcs=false -o bin/llm-d-gui ./cmd/server'
ssh root@llm-d-host.local 'bash /root/llm-d-gui/scripts/start-gui.sh'
```

`scripts/start-gui.sh`:

- Resolves Prometheus ClusterIP in `llm-d-monitoring`
- Sets `GRAFANA_BASE_URL` to the Grafana NodePort on `llm-d-host.local`
- Sets `GRAFANA_USER` / `GRAFANA_PASSWORD` (default `admin` / `admin`)
- Restarts `bin/llm-d-gui` (builds only if the binary is missing — rebuild
  explicitly after Go changes)

## Observability on llm-d-host

Installed into `llm-d-monitoring` (kube-prometheus-stack release `llmd`).

| Service | Access |
|---------|--------|
| Grafana | http://llm-d-host.local:30776 (admin / admin) |
| Prometheus | http://llm-d-host.local:31434 |
| GUI API | http://llm-d-host.local:8080 |
| Vite (if used) | http://llm-d-host.local:5173 |

Env wired by `start-gui.sh`:

```bash
PROMETHEUS_URL=http://<prom-cluster-ip>:9090
GRAFANA_BASE_URL=http://llm-d-host.local:30776
GRAFANA_USER=admin
GRAFANA_PASSWORD=admin
APP_DISABLE_AUTH=true
KUBECONFIG=/root/.kube/config
```

EPP `/metrics` currently returns **401 Unauthorized** on this cluster; vLLM
scrapes are healthy and power the UI KPIs.

## Notes for agents

- Use SSH + rsync for reliable deploys; Duck mounts can be flaky (symlink loops).
- Keep the local git clone and `/root/llm-d-gui` in sync when changing code.
- After UI changes: `npm run build` locally, then rsync `web/dist/`.
- Hard-refresh the browser if an old hashed JS bundle is cached.
- See [observability.md](observability.md) for PromQL and scrape verification.
