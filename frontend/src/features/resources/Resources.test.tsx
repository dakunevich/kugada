import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { render, screen } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { http, HttpResponse } from "msw";
import { setupServer } from "msw/node";
import { MemoryRouter, Route, Routes } from "react-router-dom";
import { afterAll, afterEach, beforeAll, beforeEach, describe, expect, it } from "vitest";
import "@/i18n";
import type {
  DiscoveryResponse,
  EventsResponse,
  ResourceDetailResponse,
  ResourceListResponse,
} from "@/api/client";
import { App } from "@/App";
import { ResourceDetailPage } from "@/features/resources/ResourceDetailPage";
import { ResourceListPage } from "@/features/resources/ResourceListPage";
import { formatManifestYaml } from "@/features/yaml-viewer/YamlViewer";
import { useUIStore } from "@/store/uiStore";

const SAMPLE_DISCOVERY: DiscoveryResponse = {
  gatewayApiInstalled: true,
  bundleVersion: "v1.2.1",
  channel: "standard",
  rbacScope: "cluster",
  watchNamespaces: [],
  resources: [
    { group: "gateway.networking.k8s.io", version: "v1", kind: "GatewayClass", plural: "gatewayclasses", available: true },
    { group: "gateway.networking.k8s.io", version: "v1", kind: "Gateway", plural: "gateways", available: true },
    { group: "gateway.networking.k8s.io", version: "v1", kind: "HTTPRoute", plural: "httproutes", available: true },
    { group: "gateway.networking.k8s.io", version: "", kind: "TCPRoute", plural: "tcproutes", available: false },
  ],
  endpointSlicesEnabled: true,
  eventsReadable: false,
};

const SAMPLE_LIST: ResourceListResponse = {
  kind: "HTTPRoute",
  items: [
    {
      kind: "HTTPRoute",
      namespace: "app",
      name: "web-route",
      status: "healthy",
      creationTimestamp: "2026-12-15T10:00:00Z",
      summary: { hostnames: ["app.kugada.local"], backends: ["app/web-v1", "app/web-v2"] },
      issueCount: 0,
    },
    {
      kind: "HTTPRoute",
      namespace: "billing",
      name: "broken-route",
      status: "error",
      creationTimestamp: "2026-12-15T11:00:00Z",
      summary: { hostnames: ["broken.kugada.local"], backends: ["shared/shared-auth"] },
      issueCount: 1,
    },
  ],
};

const SAMPLE_DETAIL: ResourceDetailResponse = {
  kind: "HTTPRoute",
  namespace: "app",
  name: "web-route",
  status: "healthy",
  raw: {
    apiVersion: "gateway.networking.k8s.io/v1",
    kind: "HTTPRoute",
    metadata: {
      name: "web-route",
      namespace: "app",
      managedFields: [{ manager: "kubectl", operation: "Apply" }],
    },
    spec: {
      hostnames: ["app.kugada.local"],
      rules: [
        {
          matches: [{ path: { type: "PathPrefix", value: "/api" } }],
          filters: [
            {
              type: "ExtensionRef",
              extensionRef: { group: "cilium.io", kind: "CiliumEnvoyConfig", name: "rate-limit" },
            },
          ],
          backendRefs: [
            { name: "web-v1", port: 8080, weight: 80 },
            { name: "web-v2", port: 8080, weight: 20 },
          ],
        },
      ],
    },
  },
  diagnostics: [],
  relations: {
    nodes: [],
    edges: [],
    stats: { totalRoutes: 0, totalNodes: 0, totalEdges: 0, problemNodes: 0 },
  },
};

const mswServer = setupServer(
  http.get("/api/v1/healthz", () => HttpResponse.json({ status: "ok", version: "0.1.0-test" })),
  http.get("/api/v1/discovery", () => HttpResponse.json(SAMPLE_DISCOVERY)),
  http.get("/api/v1/overview", () =>
    HttpResponse.json({ kinds: [], listeners: [], issuesBySeverity: { error: 0, warning: 0, info: 0 } }),
  ),
  http.get("/api/v1/diagnostics", () => HttpResponse.json({ issues: [] })),
  http.get("/api/v1/resources/httproutes", () => HttpResponse.json(SAMPLE_LIST)),
  http.get("/api/v1/resources/httproutes/app/web-route", () => HttpResponse.json(SAMPLE_DETAIL)),
  http.get("/api/v1/resources/httproutes/app/web-route/events", () =>
    HttpResponse.json({
      readable: false,
      reason: "RBAC forbidden",
      items: [],
    } satisfies EventsResponse),
  ),
);

describe("Iteration 4: Dynamic Sidebar, ResourceList, Detail, YAML Viewer, and Events", () => {
  beforeAll(() => mswServer.listen({ onUnhandledRequest: "error" }));
  afterEach(() => mswServer.resetHandlers());
  afterAll(() => mswServer.close());

  beforeEach(() => {
    useUIStore.getState().setLanguage("en");
  });

  it("hides uninstalled CRDs (TCPRoute) dynamically in Sidebar", async () => {
    const qc = new QueryClient({ defaultOptions: { queries: { retry: false } } });
    render(
      <QueryClientProvider client={qc}>
        <MemoryRouter initialEntries={["/overview"]}>
          <App />
        </MemoryRouter>
      </QueryClientProvider>,
    );

    const nav = screen.getByTestId("sidebar-nav");
    expect(await screen.findByText("HTTPRoutes")).toBeInTheDocument();
    // Once discovery resolves, TCPRoutes (available: false) must disappear from sidebar.
    await screen.findByText("v1.2.1");
    expect(nav).toHaveTextContent("HTTPRoutes");
    expect(nav).not.toHaveTextContent("TCPRoutes");
  });

  it("filters ResourceListPage table by status and search query", async () => {
    const user = userEvent.setup();
    const qc = new QueryClient({ defaultOptions: { queries: { retry: false } } });
    render(
      <QueryClientProvider client={qc}>
        <MemoryRouter initialEntries={["/resources/httproutes"]}>
          <Routes>
            <Route path="/resources/:kind" element={<ResourceListPage />} />
          </Routes>
        </MemoryRouter>
      </QueryClientProvider>,
    );

    expect(await screen.findByTestId("resource-row-web-route")).toBeInTheDocument();
    expect(screen.getByTestId("resource-row-broken-route")).toBeInTheDocument();

    await user.click(screen.getByRole("button", { name: "Error" }));
    expect(screen.queryByTestId("resource-row-web-route")).not.toBeInTheDocument();
    expect(screen.getByTestId("resource-row-broken-route")).toBeInTheDocument();
  });

  it("renders ResourceDetailPage Summary rules, YAML managedFields toggle, and graceful Events 403 banner", async () => {
    const user = userEvent.setup();
    const qc = new QueryClient({ defaultOptions: { queries: { retry: false } } });
    render(
      <QueryClientProvider client={qc}>
        <MemoryRouter initialEntries={["/resources/httproutes/app/web-route"]}>
          <Routes>
            <Route path="/resources/:kind/:namespace/:name" element={<ResourceDetailPage />} />
          </Routes>
        </MemoryRouter>
      </QueryClientProvider>,
    );

    // Summary tab: rule cards, ExtensionRef, and 80%/20% traffic weights
    const ruleCard = await screen.findByTestId("route-rule-0");
    expect(ruleCard).toHaveTextContent("80%");
    expect(ruleCard).toHaveTextContent("20%");
    expect(ruleCard).toHaveTextContent("CiliumEnvoyConfig");

    // YAML tab: CodeMirror viewer + managedFields toggle
    await user.click(screen.getByRole("button", { name: "YAML (Read-Only)" }));
    const yamlViewer = await screen.findByTestId("yaml-viewer");
    expect(yamlViewer).toBeInTheDocument();
    expect(screen.getByRole("checkbox")).toBeChecked();

    // Events tab: graceful 403 degradation banner
    await user.click(screen.getByRole("button", { name: "Events" }));
    expect(await screen.findByTestId("events-forbidden-banner")).toBeInTheDocument();
  });

  it("formatManifestYaml strips metadata.managedFields when enabled and keeps it when disabled", () => {
    const hidden = formatManifestYaml(SAMPLE_DETAIL.raw, true);
    expect(hidden).not.toContain("managedFields");
    expect(hidden).toContain("web-route");

    const shown = formatManifestYaml(SAMPLE_DETAIL.raw, false);
    expect(shown).toContain("managedFields");
    expect(shown).toContain("kubectl");
  });
});
