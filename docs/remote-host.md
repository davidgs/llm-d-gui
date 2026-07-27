# Lab host (`llm-d-host`) — reference only

> **Not the primary product path.** For enterprise GPU Kubernetes, use
> [deploy-enterprise.md](deploy-enterprise.md). This page documents the
> Raspberry Pi / Jetson-style lab box used during early development.

Primary **writable** working copy when using Mountain Duck:

```
/Users/davidgs/Library/Application Support/Mountain Duck/Volumes.noindex/llm-d-host.local – WebDAV (HTTP).localized
```

Host path: `/root/llm-d-gui`. Prefer `rsync` + SSH over the Duck mount.

## Sync and restart (out-of-cluster GUI)

```bash
rsync -avz internal/topology/ root@llm-d-host.local:/root/llm-d-gui/internal/topology/
# … sync other changed trees …
ssh root@llm-d-host.local 'cd /root/llm-d-gui && go build -buildvcs=false -o bin/llm-d-gui ./cmd/server'
ssh root@llm-d-host.local 'bash /root/llm-d-gui/scripts/start-gui.sh'
```

`scripts/start-gui.sh` wires Prom/Grafana NodePorts for this lab and restarts
the binary. Prefer in-cluster GUI + Bootstrap for rebuilds: [lab-rebuild.md](lab-rebuild.md).

## Lab observability endpoints

| Service | Access |
|---------|--------|
| Grafana | http://llm-d-host.local:30776 (use your Grafana credentials) |
| Prometheus | http://llm-d-host.local:31434 |
| GUI API | http://llm-d-host.local:8080 |

EPP `/metrics` may return 401 on this cluster; vLLM scrapes power UI KPIs.
