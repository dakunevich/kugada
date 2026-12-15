<p align="center">
  <img src="assets/kugada-logo.svg" alt="Kugada Logo" width="96" height="96" />
</p>

<h1 align="center">Kugada</h1>

<p align="center">
  <strong>Ku</strong>bernetes <strong>Ga</strong>teway <strong>Da</strong>shboard — a standalone, real-time, read-only visual topology and diagnostics dashboard for Kubernetes Gateway API (<code>gateway.networking.k8s.io</code>), built with Cilium Gateway API (<code>cilium-envoy</code>) as a first-class target.
</p>

<p align="center">
  <a href="LICENSE"><img src="https://img.shields.io/badge/License-Apache_2.0-blue.svg" alt="Apache 2.0 License" /></a>
</p>

---

## Why Kugada?

**Kugada** (**Ku**bernetes **Ga**teway **Da**shboard) gives platform engineers and developers a Traefik-style dashboard for **Kubernetes Gateway API**:

- **Live Topology (`GatewayClass → Gateway → Listener → Route → Service`)** powered by `client-go` Informers + Server-Sent Events (SSE), supporting `HTTPRoute`, `GRPCRoute`, `TLSRoute`, and `TCPRoute`.
- **Hybrid Diagnostics ("Needs Attention"):** reconciles controller `status.conditions` with spec-level verification (`ReferenceGrant`, missing `Service`/port, `0` ready `EndpointSlice` pods, listener conflicts, hostname/path overlaps) and generates copy-ready `ReferenceGrant` YAML snippets.
- **Strictly Read-Only (v1.0 Open-Source):** zero write permissions, zero access to `Secret.data`, GitOps-safe (ArgoCD / Flux), supporting both Cluster-wide (`ClusterRole`) and strict Namespace-scoped (`Role`) deployments.
- **High Availability out of the box:** stateless Active-Active Go single binary (~25 MB) with embedded React SPA (`embed.FS`), designed for `>= 2` replicas with zero inter-pod state sync and no sticky sessions.
- **Prometheus Metrics (`/metrics`):** dedicated metrics port (`:9090`) exposing both operational telemetry and `kugada_diagnostic_issues{code,severity,namespace}` for Alertmanager.
- **Bilingual UI:** English and Russian (`EN / RU`) via `react-i18next` with Light/Dark themes.

## Architecture

- **Backend (`backend/`):** Go 1.23+, `net/http`, `client-go` (`DynamicSharedInformerFactory`), `sigs.k8s.io/gateway-api`, Prometheus `client_golang`, `embed.FS` (with runtime `BASE_PATH` injection), and thin extension hooks (`server.Option`) for future **Kugada Pro** modules.
- **Frontend (`frontend/`):** React 19, TypeScript 5, Vite, Tailwind CSS, shadcn/ui, React Flow (`@xyflow/react`), CodeMirror 6, TanStack Query + Table, Zustand, `react-i18next`.
- **API Contract (`api/openapi.yaml`):** OpenAPI 3.1 single source of truth with generated TypeScript types (`make gen-types`).

## Quickstart (Local Development)

### Prerequisites
- Go 1.23+
- Node.js 22+ & npm
- Optional for local cluster & E2E: `kind`, `kubectl`, `helm`, `cilium` CLI

### 1. Run locally (Go backend + Vite frontend)

```bash
make dev
```

- Frontend (Vite dev server with `/api` proxy): `http://localhost:5173`
- Backend API: `http://localhost:8080/api/v1/healthz`
- Prometheus metrics: `http://localhost:9090/metrics`

### 2. Spin up a local `kind` + Cilium Gateway API cluster with test fixtures

```bash
make cluster-up
```

This creates a `kind` cluster (`kugada-dev`), installs Gateway API CRDs + Cilium Gateway API, and applies healthy and intentionally broken test manifests from `deploy/test-fixtures/`.

### 3. Build single binary with embedded SPA

```bash
make build
./bin/kugada
```

### 4. Run tests & contract checks

```bash
make gen-types
make test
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
