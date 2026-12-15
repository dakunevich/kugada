import { expect, test } from "@playwright/test";

test.describe("Scenario 1: Smoke, Overview & Needs Attention", () => {
  test("displays live SSE status, Gateway API bundle, Entrypoints, and broken fixtures in Needs Attention", async ({
    page,
    request,
  }) => {
    const health = await request.get("/api/v1/healthz");
    expect(health.ok()).toBeTruthy();

    const ready = await request.get("/api/v1/readyz");
    expect(ready.ok()).toBeTruthy();

    await page.goto("/overview");
    await expect(page.getByText("Kugada")).toBeVisible();
    await expect(page.getByText("Live SSE")).toBeVisible({ timeout: 10_000 });

    // Entrypoints from deploy/test-fixtures/10-gateways.yaml
    await expect(page.getByTestId("listener-card-main-gw-http")).toBeVisible();

    // Needs Attention catches intentionally broken test fixtures
    const panel = page.getByTestId("needs-attention-panel");
    await expect(panel).toBeVisible();
    await expect(page.getByTestId("issue-row-REF_GRANT_MISSING").first()).toBeVisible();
    await expect(page.getByTestId("issue-row-ROUTE_BACKEND_MISSING").first()).toBeVisible();
  });
});
