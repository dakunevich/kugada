import { expect, test } from "@playwright/test";

test("Iteration 0 smoke: Kugada UI loads and healthz returns 200", async ({ page, request }) => {
  const health = await request.get("/api/v1/healthz");
  expect(health.ok()).toBeTruthy();

  await page.goto("/");
  await expect(page.getByText("Kugada")).toBeVisible();
  await expect(page.getByText("Live SSE")).toBeVisible({ timeout: 10_000 });
});
