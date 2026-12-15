import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { fireEvent, render, screen } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { http, HttpResponse } from "msw";
import { setupServer } from "msw/node";
import { MemoryRouter } from "react-router-dom";
import { afterAll, afterEach, beforeAll, beforeEach, describe, expect, it } from "vitest";
import "@/i18n";
import type { TopologyResponse } from "@/api/client";
import { computeHighlightedChain } from "@/features/topology/layout";
import { TopologyPage } from "@/features/topology/TopologyPage";
import { useUIStore } from "@/store/uiStore";

const SAMPLE_GRAPH: TopologyResponse = {
  nodes: [
    {
      id: "GatewayClass/cilium",
      kind: "GatewayClass",
      name: "cilium",
      status: "healthy",
      summary: {
        controllerName: "io.cilium/gateway-controller",
        conditions: [{ type: "Accepted", status: "True" }],
      },
      issueIds: [],
    },
    {
      id: "Gateway/infra/main-gw",
      kind: "Gateway",
      namespace: "infra",
      name: "main-gw",
      status: "healthy",
      summary: {
        addresses: ["10.0.0.50"],
        conditions: [
          { type: "Accepted", status: "True" },
          { type: "Programmed", status: "True" },
        ],
      },
      issueIds: [],
    },
    {
      id: "Listener/infra/main-gw/http",
      kind: "Listener",
      namespace: "infra",
      name: "http",
      status: "healthy",
      summary: {
        protocol: "HTTP",
        port: 80,
        hostname: "*.kugada.local",
        attachedRoutes: 2,
      },
      issueIds: [],
    },
    {
      id: "HTTPRoute/app/web-route",
      kind: "HTTPRoute",
      namespace: "app",
      name: "web-route",
      status: "healthy",
      summary: {
        hostnames: ["app.kugada.local"],
        extensionRefs: [{ group: "cilium.io", kind: "CiliumEnvoyConfig", name: "rate-limit" }],
      },
      issueIds: [],
    },
    {
      id: "HTTPRoute/billing/broken-route",
      kind: "HTTPRoute",
      namespace: "billing",
      name: "broken-route",
      status: "error",
      summary: { hostnames: ["broken.kugada.local"] },
      issueIds: [],
    },
    {
      id: "Service/app/web-v1",
      kind: "Service",
      namespace: "app",
      name: "web-v1",
      status: "warning",
      summary: { readyEndpoints: 0, totalEndpoints: 2 },
      issueIds: [],
    },
    {
      id: "Service/billing/ghost-svc",
      kind: "Service",
      namespace: "billing",
      name: "ghost-svc",
      status: "error",
      missing: true,
      summary: {},
      issueIds: [],
    },
  ],
  edges: [
    { id: "edge:1", source: "GatewayClass/cilium", target: "Gateway/infra/main-gw", status: "valid" },
    { id: "edge:2", source: "Gateway/infra/main-gw", target: "Listener/infra/main-gw/http", status: "valid", label: "HTTP:80" },
    { id: "edge:3", source: "Listener/infra/main-gw/http", target: "HTTPRoute/app/web-route", status: "valid", label: "app.kugada.local" },
    { id: "edge:4", source: "Listener/infra/main-gw/http", target: "HTTPRoute/billing/broken-route", status: "valid", label: "broken.kugada.local" },
    { id: "edge:5", source: "HTTPRoute/app/web-route", target: "Service/app/web-v1", status: "warning", label: "2 rules • 100%" },
    { id: "edge:6", source: "HTTPRoute/billing/broken-route", target: "Service/billing/ghost-svc", status: "error", label: "100%", metadata: { referenceGrantStatus: "missing" } },
  ],
  stats: {
    totalRoutes: 2,
    totalNodes: 7,
    totalEdges: 6,
    problemNodes: 3,
  },
};

const mswServer = setupServer(
  http.get("/api/v1/topology", ({ request }) => {
    const url = new URL(request.url);
    if (url.searchParams.get("onlyProblems") === "true") {
      return HttpResponse.json({
        nodes: SAMPLE_GRAPH.nodes.filter((n) => n.id !== "HTTPRoute/app/web-route"),
        edges: SAMPLE_GRAPH.edges.filter((e) => e.id !== "edge:3" && e.id !== "edge:5"),
        stats: { totalRoutes: 1, totalNodes: 6, totalEdges: 4, problemNodes: 3 },
      } satisfies TopologyResponse);
    }
    return HttpResponse.json(SAMPLE_GRAPH);
  }),
);

function renderTopology(initialUrl = "/topology") {
  const qc = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  return render(
    <QueryClientProvider client={qc}>
      <MemoryRouter initialEntries={[initialUrl]}>
        <TopologyPage />
      </MemoryRouter>
    </QueryClientProvider>,
  );
}

describe("TopologyPage (MSW + RTL)", () => {
  beforeAll(() => mswServer.listen({ onUnhandledRequest: "error" }));
  afterEach(() => mswServer.resetHandlers());
  afterAll(() => mswServer.close());

  beforeEach(() => {
    useUIStore.getState().setLanguage("en");
  });

  it("renders topology nodes, ExtensionRef, Missing, and 0 Ready badges, and opens Inspector Drawer on click", async () => {
    renderTopology();

    expect(await screen.findByTestId("topology-node-HTTPRoute/app/web-route")).toBeInTheDocument();
    expect(screen.getByText("Ext: CiliumEnvoyConfig")).toBeInTheDocument();
    expect(screen.getByText("Missing")).toBeInTheDocument();
    expect(screen.getByText("0/2 Ready")).toBeInTheDocument();

    fireEvent.click(screen.getByTestId("topology-node-HTTPRoute/app/web-route"));
    const drawer = await screen.findByTestId("topology-inspector-drawer");
    expect(drawer).toHaveTextContent("cilium.io/CiliumEnvoyConfig: rate-limit");
  });

  it("toggles Only Problems filter via backend query parameter", async () => {
    const user = userEvent.setup();
    renderTopology();

    expect(await screen.findByTestId("topology-node-HTTPRoute/app/web-route")).toBeInTheDocument();

    await user.click(screen.getByRole("button", { name: "Only problems" }));
    expect(await screen.findByTestId("topology-node-HTTPRoute/billing/broken-route")).toBeInTheDocument();
    expect(screen.queryByTestId("topology-node-HTTPRoute/app/web-route")).not.toBeInTheDocument();
  });

  it("activates Smart Focus banner when cluster has > 40 routes and allows showing full cluster", async () => {
    const user = userEvent.setup();
    mswServer.use(
      http.get("/api/v1/topology", () =>
        HttpResponse.json({
          ...SAMPLE_GRAPH,
          stats: { ...SAMPLE_GRAPH.stats, totalRoutes: 45 },
        } satisfies TopologyResponse),
      ),
    );

    renderTopology();

    const banner = await screen.findByTestId("smart-focus-banner");
    expect(banner).toHaveTextContent("45 routes");

    await user.click(screen.getByRole("button", { name: "Show full cluster (45 routes)" }));
    expect(screen.queryByTestId("smart-focus-banner")).not.toBeInTheDocument();
  });

  it("computes full upstream and downstream highlight chain for a route", () => {
    const chain = computeHighlightedChain("HTTPRoute/app/web-route", SAMPLE_GRAPH.edges);
    expect(chain.nodeIds.has("GatewayClass/cilium")).toBe(true);
    expect(chain.nodeIds.has("Gateway/infra/main-gw")).toBe(true);
    expect(chain.nodeIds.has("Listener/infra/main-gw/http")).toBe(true);
    expect(chain.nodeIds.has("Service/app/web-v1")).toBe(true);
    expect(chain.nodeIds.has("Service/billing/ghost-svc")).toBe(false);
  });
});
