import { expect, test } from "@playwright/test";

test.describe("Scenario 2: Topology Navigation & Detail Pages", () => {
  test("navigates Topology -> Only Problems -> Drawer -> Detail Page (Summary, Relations, YAML, Events)", async ({
    page,
  }) => {
    await page.goto("/topology");

    await expect(page.getByTestId("topology-node-Gateway/kugada-infra/main-gw")).toBeVisible({
      timeout: 10_000,
    });
    await expect(
      page.getByTestId("topology-node-HTTPRoute/kugada-app/web-route"),
    ).toBeVisible();

    // Toggle "Only problems" and inspect missing ReferenceGrant route
    await page.getByRole("button", { name: "Only problems" }).click();
    const brokenRoute = page.getByTestId("topology-node-HTTPRoute/kugada-billing/no-grant-route");
    await expect(brokenRoute).toBeVisible();
    await brokenRoute.click();

    const drawer = page.getByTestId("topology-inspector-drawer");
    await expect(drawer).toBeVisible();
    await drawer.getByRole("link", { name: "Open Details" }).click();

    // Detail Page tabs: Summary -> Relations -> YAML (managedFields hidden) -> Events
    await expect(page.getByTestId("route-rule-0")).toBeVisible();

    await page.getByRole("button", { name: "Relations" }).click();
    await page.getByRole("button", { name: "YAML (Read-Only)" }).click();
    await expect(page.getByTestId("yaml-viewer")).toBeVisible();
    await expect(page.getByRole("checkbox")).toBeChecked();

    await page.getByRole("button", { name: "Events" }).click();
    await expect(page.getByTestId("events-tab-panel")).toBeVisible();
  });
});
