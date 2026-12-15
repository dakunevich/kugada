import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { render, screen } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { http, HttpResponse } from "msw";
import { setupServer } from "msw/node";
import { MemoryRouter } from "react-router-dom";
import { afterAll, afterEach, beforeAll, beforeEach, describe, expect, it, vi } from "vitest";
import "@/i18n";
import type {
  DiagnosticsResponse,
  DiscoveryResponse,
  OverviewResponse,
} from "@/api/client";
import { OverviewPage } from "@/features/overview/OverviewPage";
import { useUIStore } from "@/store/uiStore";

const SAMPLE_DISCOVERY: DiscoveryResponse = {
  gatewayApiInstalled: true,
  bundleVersion: "v1.2.1",
  channel: "experimental",
  rbacScope: "cluster",
  watchNamespaces: [],
  resources: [
    { group: "gateway.networking.k8s.io", version: "v1", kind: "Gateway", plural: "gateways", available: true },
    { group: "gateway.networking.k8s.io", version: "v1", kind: "HTTPRoute", plural: "httproutes", available: true },
  ],
  endpointSlicesEnabled: true,
  eventsReadable: true,
};

const SAMPLE_OVERVIEW: OverviewResponse = {
  kinds: [
    { kind: "Gateway", total: 2, healthy: 1, warning: 0, error: 1 },
    { kind: "HTTPRoute", total: 4, healthy: 2, warning: 1, error: 1 },
  ],
  listeners: [
    {
      gatewayNamespace: "infra",
      gatewayName: "main-gw",
      addresses: ["10.0.0.50"],
      name: "http",
      protocol: "HTTP",
      port: 80,
      hostname: "*.kugada.local",
      attachedRoutes: 3,
      status: "healthy",
      conditions: [
        { type: "Accepted", status: "True" },
        { type: "Programmed", status: "True" },
      ],
    },
  ],
  issuesBySeverity: { error: 1, warning: 1, info: 0 },
};

const SAMPLE_YAML = `apiVersion: gateway.networking.k8s.io/v1beta1
kind: ReferenceGrant
metadata:
  name: allow-billing-to-shared-auth
  namespace: shared
spec:
  from:
    - group: gateway.networking.k8s.io
      kind: HTTPRoute
      namespace: billing
  to:
    - group: ""
      kind: Service
      name: shared-auth
`;

const SAMPLE_DIAGNOSTICS: DiagnosticsResponse = {
  issues: [
    {
      id: "REF_GRANT_MISSING:HTTPRoute/billing/no-grant->Service/shared/shared-auth",
      code: "REF_GRANT_MISSING",
      severity: "error",
      resource: { kind: "HTTPRoute", namespace: "billing", name: "no-grant" },
      params: { target: "Service/shared/shared-auth" },
      title: "Missing ReferenceGrant",
      message: "Cross-namespace Service reference lacks ReferenceGrant.",
      hint: "Apply the ReferenceGrant in namespace shared.",
      suggestedAction: {
        type: "copy_yaml_snippet",
        yamlSnippet: SAMPLE_YAML,
      },
    },
    {
      id: "ROUTE_BACKEND_NO_ENDPOINTS:HTTPRoute/app/empty->Service/app/empty-svc",
      code: "ROUTE_BACKEND_NO_ENDPOINTS",
      severity: "warning",
      resource: { kind: "HTTPRoute", namespace: "app", name: "empty" },
      params: { service: "app/empty-svc" },
      title: "Service has 0 ready endpoints",
      message: "0 ready endpoints",
      hint: "Check pod readiness probes.",
    },
  ],
};

const mswServer = setupServer(
  http.get("/api/v1/discovery", () => HttpResponse.json(SAMPLE_DISCOVERY)),
  http.get("/api/v1/overview", () => HttpResponse.json(SAMPLE_OVERVIEW)),
  http.get("/api/v1/diagnostics", () => HttpResponse.json(SAMPLE_DIAGNOSTICS)),
);

function renderOverview() {
  const qc = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  return render(
    <QueryClientProvider client={qc}>
      <MemoryRouter>
        <OverviewPage />
      </MemoryRouter>
    </QueryClientProvider>,
  );
}

describe("OverviewPage & NeedsAttentionPanel (MSW + RTL)", () => {
  beforeAll(() => mswServer.listen({ onUnhandledRequest: "error" }));
  afterEach(() => mswServer.resetHandlers());
  afterAll(() => mswServer.close());

  beforeEach(() => {
    useUIStore.getState().setLanguage("en");
  });

  it("renders Gateway API bundle info, Listener Entrypoints, Health Donut cards, and filters Needs Attention by severity", async () => {
    const user = userEvent.setup();
    renderOverview();

    expect(await screen.findByText("v1.2.1")).toBeInTheDocument();
    expect(screen.getByText("experimental")).toBeInTheDocument();
    expect(screen.getByTestId("listener-card-main-gw-http")).toHaveTextContent(":80");
    expect(screen.getByTestId("health-card-HTTPRoute")).toHaveTextContent("50%");

    // Both error and warning visible initially
    expect(screen.getByTestId("issue-row-REF_GRANT_MISSING")).toBeInTheDocument();
    expect(screen.getByTestId("issue-row-ROUTE_BACKEND_NO_ENDPOINTS")).toBeInTheDocument();

    // Filter to Warnings only
    await user.click(screen.getByRole("button", { name: /Warnings/ }));
    expect(screen.queryByTestId("issue-row-REF_GRANT_MISSING")).not.toBeInTheDocument();
    expect(screen.getByTestId("issue-row-ROUTE_BACKEND_NO_ENDPOINTS")).toBeInTheDocument();
  });

  it("localizes diagnostic messages in Russian and copies ReferenceGrant YAML snippet", async () => {
    const user = userEvent.setup();
    const writeText = vi.spyOn(navigator.clipboard, "writeText").mockResolvedValue(undefined);

    useUIStore.getState().setLanguage("ru");
    renderOverview();

    const row = await screen.findByTestId("issue-row-REF_GRANT_MISSING");
    expect(row).toHaveTextContent(
      "Для cross-namespace ссылки на Service/shared/shared-auth отсутствует ReferenceGrant",
    );

    await user.click(screen.getByRole("button", { name: "Скопировать YAML ReferenceGrant" }));
    expect(writeText).toHaveBeenCalledWith(SAMPLE_YAML);
    expect(await screen.findByText("Скопировано!")).toBeInTheDocument();
  });
});
