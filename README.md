<p align="center">
  <img src="assets/kugada-logo.svg" alt="Kugada Logo" width="96" height="96" />
</p>

<h1 align="center">Kugada</h1>

<p align="center">
  <strong>Ku</strong>bernetes <strong>Ga</strong>teway <strong>Da</strong>shboard — a standalone, real-time, read-only visual topology and diagnostics dashboard for Kubernetes Gateway API (<code>gateway.networking.k8s.io</code>), built with Cilium Gateway API (<code>cilium-envoy</code>) as a first-class target.
</p>

<p align="center">
  <a href="LICENSE"><img src="https://img.shields.io/badge/License-Apache_2.0-blue.svg" alt="Apache 2.0 License" /></a>
  <img src="https://img.shields.io/badge/Status-Vibecoded-blueviolet.svg" alt="Vibecoded Project" />
  <img src="https://img.shields.io/badge/Mode-Read--Only-10b981.svg" alt="Read-Only v1.0" />
  <img src="https://img.shields.io/badge/UI-EN%20%7C%20RU-0ea5e9.svg" alt="Bilingual EN/RU" />
</p>

> **Note:** Kugada is a **vibecoded** project — designed, architected, implemented, and tested collaboratively with AI.

---

## Screenshots

### Overview, Gateway Listeners & Resource Health
![Kugada Overview Dashboard](assets/screenshots/overview.png)

### Interactive Routing Topology & Node Inspector
![Kugada Interactive Topology](assets/screenshots/topology.png)

### Route Detail, Request Flow & Traffic Weights
![Kugada HTTPRoute Detail](assets/screenshots/route-detail.png)

### Read-Only YAML Viewer (CodeMirror 6)
![Kugada Read-Only YAML Viewer](assets/screenshots/yaml-viewer.png)

---

## Why Kugada?

**Kugada** (**Ku**bernetes **Ga**teway **Da**shboard) gives platform engineers and developers a Traefik-style dashboard for **Kubernetes Gateway API**:

- **Live Topology (`GatewayClass → Gateway → Listener → Route → Service`)** powered by `client-go` Informers + Server-Sent Events (SSE), supporting `HTTPRoute`, `GRPCRoute`, `TLSRoute`, and `TCPRoute`, with Smart Focus for large clusters (`> 40` routes) and URL deep-linking.
- **12-Rule Hybrid Diagnostics ("Needs Attention"):** reconciles controller `status.conditions` with spec-level verification (`ReferenceGrant`, missing `Service`/port, `0` ready `EndpointSlice` pods, listener conflicts, hostname/path overlaps) and generates copy-ready `ReferenceGrant` YAML snippets.
- **Strictly Read-Only (v1.0 Open-Source):** zero write permissions, zero access to `Secret.data`, GitOps-safe (ArgoCD / Flux), supporting both Cluster-wide (`ClusterRole`) and strict Namespace-scoped (`Role`) deployments.
- **High Availability out of the box:** stateless Active-Active Go single binary with embedded React SPA (`embed.FS`), designed for `>= 2` replicas with `PodDisruptionBudget`, zero inter-pod state sync, and no sticky sessions.
- **Prometheus Metrics (`/metrics`):** dedicated metrics port (`:9090`, optional `ServiceMonitor`) exposing operational telemetry and `kugada_diagnostic_issues{code,severity,namespace}` for Alertmanager.
- **Bilingual UI:** English and Russian (`EN / RU`) via `react-i18next` with Light/Dark themes.

## Architecture

- **Backend (`backend/`):** Go 1.23+, `net/http`, `client-go` (`DynamicSharedInformerFactory` + `EndpointSlice` `SetTransform`), Prometheus `client_golang`, `embed.FS` (with runtime `BASE_PATH` injection), and thin extension hooks (`server.Option`) for future **Kugada Pro** modules.
- **Frontend (`frontend/`):** React 19, TypeScript 5, Vite, Tailwind CSS v4, shadcn/ui, React Flow (`@xyflow/react`) + Dagre, CodeMirror 6, TanStack Query + Table v8, Zustand, `react-i18next`.
- **API Contract (`api/openapi.yaml`):** OpenAPI 3.1 single source of truth with generated TypeScript types (`make gen-types`).

## Quickstart

### Deploy to Kubernetes with Helm (2 HA Replicas)

```bash
helm upgrade --install kugada ./charts/kugada \
  --namespace kugada-system \
  --create-namespace \
  --set replicaCount=2
```

Access the UI locally:

```bash
kubectl -n kugada-system port-forward svc/kugada 8080:80 9090:9090
# UI:         http://localhost:8080
# Prometheus: http://localhost:9090/metrics
```

### Local Development

**Prerequisites:** Go 1.23+, Node.js 22+ & npm (optional for local cluster & E2E: `kind`, `kubectl`, `helm`).

```bash
# 1. Spin up a local kind + Cilium Gateway API cluster with healthy & broken fixtures
make cluster-up

# 2. Run Go backend (:8080, metrics :9090) + Vite dev server (:5173)
make dev

# 3. Build single static Go binary with embedded React SPA
make build

# 4. Run unit (-race + Vitest/MSW), envtest integration, and Helm tests
make test
make test-integration
make test-helm
```

## Configuration (Environment Variables)

| Variable | Default | Description |
| :--- | :--- | :--- |
| `PORT` | `8080` | Main HTTP port (UI, REST API, SSE, `/api/v1/healthz`, `/api/v1/readyz`) |
| `METRICS_ENABLED` | `true` | Enable dedicated Prometheus metrics server |
| `METRICS_ADDR` | `:9090` | Listen address for Prometheus `/metrics` (kept separate from public `HTTPRoute`) |
| `BASE_PATH` | `` | Optional subpath prefix (e.g. `/kugada`), injected into SPA `index.html` at runtime |
| `WATCH_NAMESPACES` | `` | Comma-separated namespaces to watch (empty = cluster-wide) |
| `ENABLE_ENDPOINTSLICES` | `true` | Enable lightweight `EndpointSlice` readiness checks (`ROUTE_BACKEND_NO_ENDPOINTS`) |
| `KUBECONFIG` | `` | Path to kubeconfig for local dev (uses `InClusterConfig` inside Kubernetes) |
| `LOG_LEVEL` | `info` | Structured JSON log level (`debug`, `info`, `warn`, `error`) |

## License

Licensed under the [Apache License 2.0](LICENSE).

## Acknowledgements

Special thanks to **[headlamp-plugins/gateway](https://github.com/batuhancikrikci/headlamp-plugins/tree/main/gateway)** by [@batuhancikrikci](https://github.com/batuhancikrikci) — its Gateway API topology, "Needs Attention" diagnostics, and resource relationship concepts were a major inspiration for building Kugada as a standalone, lightweight Kubernetes application.
