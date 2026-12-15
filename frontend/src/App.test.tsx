import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { render, screen } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { MemoryRouter } from "react-router-dom";
import { beforeEach, describe, expect, it, vi } from "vitest";
import "@/i18n";
import { App } from "@/App";
import { useUIStore } from "@/store/uiStore";

function renderApp(initialEntries = ["/overview"]) {
  const qc = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  return render(
    <QueryClientProvider client={qc}>
      <MemoryRouter initialEntries={initialEntries}>
        <App />
      </MemoryRouter>
    </QueryClientProvider>,
  );
}

describe("Kugada App Shell", () => {
  beforeEach(() => {
    useUIStore.getState().setLanguage("en");
    useUIStore.getState().setTheme("dark");
    vi.stubGlobal(
      "fetch",
      vi.fn(async (input: RequestInfo | URL) => {
        const url = String(input);
        if (url.endsWith("/healthz")) {
          return new Response(JSON.stringify({ status: "ok", version: "0.1.0-test" }), {
            status: 200,
            headers: { "Content-Type": "application/json" },
          });
        }
        if (url.endsWith("/discovery")) {
          return new Response(
            JSON.stringify({
              gatewayApiInstalled: true,
              bundleVersion: "v1.2.1",
              channel: "experimental",
              rbacScope: "cluster",
              watchNamespaces: [],
              resources: [],
              endpointSlicesEnabled: true,
              eventsReadable: true,
            }),
            { status: 200, headers: { "Content-Type": "application/json" } },
          );
        }
        if (url.endsWith("/overview")) {
          return new Response(
            JSON.stringify({
              kinds: [],
              listeners: [],
              issuesBySeverity: { error: 0, warning: 0, info: 0 },
            }),
            { status: 200, headers: { "Content-Type": "application/json" } },
          );
        }
        return new Response(JSON.stringify({ issues: [] }), {
          status: 200,
          headers: { "Content-Type": "application/json" },
        });
      }),
    );
  });

  it("renders Kugada brand, version, and overview dashboard", async () => {
    renderApp();
    expect(screen.getByText("Kugada")).toBeInTheDocument();
    expect(await screen.findByText("0.1.0-test")).toBeInTheDocument();
    expect(await screen.findByText("v1.2.1")).toBeInTheDocument();
  });

  it("switches UI language between EN and RU", async () => {
    const user = userEvent.setup();
    renderApp();
    expect(screen.getByText("Read-Only")).toBeInTheDocument();

    await user.click(screen.getByRole("button", { name: "Language" }));
    expect(screen.getByText("Только чтение")).toBeInTheDocument();
    expect(screen.getByText("Топология")).toBeInTheDocument();
  });
});
