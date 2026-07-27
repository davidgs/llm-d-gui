# Testing & CI

## Local commands

```bash
make test-go      # Go unit tests
make test-web     # Vitest (frontend)
make test         # both
make vet          # go vet
make check        # vet + tests + web typecheck/build + kustomize (CI parity without Docker)
```

Frontend-only:

```bash
cd web
npm ci
npm test          # vitest run
npm run test:watch
npm run typecheck
npm run build
```

## What is covered

| Area | Framework | Location |
|------|-----------|----------|
| Config, topology roles/edges, Prom KPIs, Grafana links | `go test` | `internal/**/*_test.go` |
| Presets / validator | `go test` | existing |
| API metrics + validate + API 404 | `httptest` | `internal/api/handlers_test.go` |
| Fleet layout helpers | Vitest | `web/src/lib/fleetLayout.test.ts` |
| StatusBadge | Vitest + Testing Library | `web/src/components/StatusBadge.test.tsx` |

Tests avoid a live Kubernetes cluster. Topology **Build()** against a real API remains a manual/e2e concern on `llm-d-host`.

## GitHub Actions

### CI — [`.github/workflows/ci.yml`](../.github/workflows/ci.yml)

Triggers on pushes and pull requests to `main` / `master`:

1. **Go** — `go vet`, `go test ./...`, `go build`
2. **Web** — `npm ci`, typecheck, vitest, production build
3. **Manifests** — `kubectl kustomize` for app + observability; preset dirs present
4. **Docker** — multi-stage image build (no push), after Go/Web succeed

### Publish — [`.github/workflows/publish.yml`](../.github/workflows/publish.yml)

Triggers on push to `main` / `master` (including PR merges) and on `v*` tags:

- Builds multi-arch (`linux/amd64`, `linux/arm64`) and pushes to
  `ghcr.io/<owner>/<repo>` (for this repo: `ghcr.io/davidgs/llm-d-gui`)
- Tags: `latest` (default branch), `sha-<short>`, and semver tags when applicable

After the first publish, set the GHCR package visibility to **Public** if
clusters should pull anonymously.

## Adding tests

- Prefer table-driven Go unit tests next to the package under test.
- Keep frontend tests fast and free of network; extract pure helpers (see `web/src/lib/fleetLayout.ts`) when Topology/UI logic grows.
- Do not require kubeconfig or Prometheus in unit CI.
