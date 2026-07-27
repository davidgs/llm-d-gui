# llm-d-gui HTTP API

Generated from Go `mux.HandleFunc` registrations and handler comments.
Machine-readable: [openapi.yaml](./openapi.yaml).

| Method | Path | Summary |
|--------|------|---------|
| `GET` | `/api/config` | serves GET /api/config (namespaces, gateway, observability URLs). |
| `GET` | `/api/presets` | serves GET /api/presets. |
| `GET` | `/api/namespaces/{namespace}/health` | serves GET /api/namespaces/{namespace}/health. |
| `GET` | `/api/namespaces/{namespace}/models` | serves GET /api/namespaces/{namespace}/models. |
| `GET` | `/api/namespaces/{namespace}/models/{name}` | serves GET /api/namespaces/{namespace}/models/{name}. |
| `POST` | `/api/namespaces/{namespace}/models` | serves POST /api/namespaces/{namespace}/models (Helm install/upgrade). |
| `DELETE` | `/api/namespaces/{namespace}/models/{name}` | serves DELETE /api/namespaces/{namespace}/models/{name}. |
| `PUT` | `/api/namespaces/{namespace}/model-servers/{name}/model` | serves PUT /api/namespaces/{namespace}/model-servers/{name}/model. |
| `GET` | `/api/namespaces/{namespace}/model-servers/{name}/model` | serves GET /api/namespaces/{namespace}/model-servers/{name}/model. |
| `GET` | `/api/namespaces/{namespace}/hf/access` | serves GET /api/namespaces/{namespace}/hf/access?modelUri=. |
| `GET` | `/api/namespaces/{namespace}/models/{name}/events` | serves GET /api/namespaces/{namespace}/models/{name}/events. |
| `GET` | `/api/namespaces/{namespace}/models/{name}/pods/{pod}/logs` | serves GET /api/namespaces/{namespace}/models/{name}/pods/{pod}/logs. |
| `GET` | `/api/namespaces/{namespace}/pods/{pod}/logs` | serves GET /api/namespaces/{namespace}/pods/{pod}/logs. |
| `GET` | `/api/namespaces/{namespace}/pools` | serves GET /api/namespaces/{namespace}/pools. |
| `GET` | `/api/namespaces/{namespace}/routing` | serves GET /api/namespaces/{namespace}/routing. |
| `GET` | `/api/namespaces/{namespace}/topology` | serves GET /api/namespaces/{namespace}/topology. |
| `GET` | `/api/namespaces/{namespace}/metrics` | serves GET /api/namespaces/{namespace}/metrics. |
| `GET` | `/api/namespaces/{namespace}/inference/models` | serves GET /api/namespaces/{namespace}/inference/models (proxies /v1/models). |
| `POST` | `/api/namespaces/{namespace}/inference/test` | serves POST /api/namespaces/{namespace}/inference/test (proxies chat/completions). |
| `GET` | `/api/sse/namespaces/{namespace}/models` | serves GET /api/sse/namespaces/{namespace}/models. |
| `GET` | `/api/sse/namespaces/{namespace}/models/{name}` | serves GET /api/sse/namespaces/{namespace}/models/{name}. |
| `POST` | `/api/bootstrap/preflight` | serves POST /api/bootstrap/preflight. |
| `POST` | `/api/bootstrap/plan` | serves POST /api/bootstrap/plan. |
| `POST` | `/api/bootstrap/install` | serves POST /api/bootstrap/install (async install). |
| `GET` | `/api/bootstrap/status` | serves GET /api/bootstrap/status. |
| `GET` | `/api/helm-values/files` | serves GET /api/helm-values/files. |
| `GET` | `/api/settings` | serves GET /api/settings. |
| `PUT` | `/api/settings/observability` | serves PUT /api/settings/observability. |
| `POST` | `/api/settings/observability/discover` | serves POST /api/settings/observability/discover. |
| `PUT` | `/api/namespaces/{namespace}/hf-token` | serves PUT /api/namespaces/{namespace}/hf-token. |
| `GET` | `/api/namespaces/{namespace}/objectives` | serves GET /api/namespaces/{namespace}/objectives. |
| `POST` | `/api/namespaces/{namespace}/objectives` | serves POST /api/namespaces/{namespace}/objectives. |
| `PUT` | `/api/namespaces/{namespace}/objectives/{name}` | serves PUT /api/namespaces/{namespace}/objectives/{name}. |
| `DELETE` | `/api/namespaces/{namespace}/objectives/{name}` | serves DELETE /api/namespaces/{namespace}/objectives/{name}. |
| `GET` | `/api/namespaces/{namespace}/rewrites` | serves GET /api/namespaces/{namespace}/rewrites. |
| `POST` | `/api/namespaces/{namespace}/rewrites` | serves POST /api/namespaces/{namespace}/rewrites. |
| `PUT` | `/api/namespaces/{namespace}/rewrites/{name}` | serves PUT /api/namespaces/{namespace}/rewrites/{name}. |
| `DELETE` | `/api/namespaces/{namespace}/rewrites/{name}` | serves DELETE /api/namespaces/{namespace}/rewrites/{name}. |
| `GET` | `/api/namespaces/{namespace}/httproutes` | serves GET /api/namespaces/{namespace}/httproutes. |
| `PUT` | `/api/namespaces/{namespace}/pools/{name}` | serves PUT /api/namespaces/{namespace}/pools/{name}. |
| `GET` | `/api/namespaces/{namespace}/models/{name}/autoscaling` | serves GET /api/namespaces/{namespace}/models/{name}/autoscaling. |
| `PUT` | `/api/namespaces/{namespace}/models/{name}/autoscaling` | serves PUT /api/namespaces/{namespace}/models/{name}/autoscaling. |
| `GET` | `/api/namespaces/{namespace}/epp/config` | serves GET /api/namespaces/{namespace}/epp/config. |
| `PUT` | `/api/namespaces/{namespace}/epp/config` | serves PUT /api/namespaces/{namespace}/epp/config. |
| `POST` | `/api/namespaces/{namespace}/llm-d-resources` | serves POST /api/namespaces/{namespace}/llm-d-resources. |
| `POST` | `/api/namespaces/{namespace}/validate` | serves POST /api/namespaces/{namespace}/validate (port alignment checks). |
| `GET` | `/api/clusters` | serves GET /api/clusters. |
| `POST` | `/api/clusters` | serves POST /api/clusters. |
| `GET` | `/api/clusters/{id}/namespaces/{namespace}/pool-imports` | serves GET /api/clusters/{id}/namespaces/{namespace}/pool-imports. |
| `POST` | `/api/namespaces/{namespace}/benchmarks` | serves POST /api/namespaces/{namespace}/benchmarks. |
| `GET` | `/api/namespaces/{namespace}/benchmarks/{id}` | serves GET /api/namespaces/{namespace}/benchmarks/{id}. |
| `GET` | `/api/namespaces/{namespace}/benchmarks` | serves GET /api/namespaces/{namespace}/benchmarks. |
| `GET` | `/api/namespaces/{namespace}/models/{name}/drift` | serves GET /api/namespaces/{namespace}/models/{name}/drift. |

Regenerate with `make docs-http`.
