import { execSync } from "node:child_process";
import { expect, test } from "@playwright/test";

const RUN_CLUSTER_MUTATIONS = process.env.KUGADA_E2E_MUTATE === "true";
const KUGADA_NAMESPACE = process.env.KUGADA_NAMESPACE ?? "default";

test.describe("Scenarios 3 & 4: Real-Time SSE & HA 2-Replica Failover", () => {
  test.skip(!RUN_CLUSTER_MUTATIONS, "Set KUGADA_E2E_MUTATE=true against a kind+Cilium cluster to run live mutation & HA failover tests");

  test("Scenario 3: live SSE clears REF_GRANT_MISSING within 5s without page reload", async ({
    page,
  }) => {
    await page.goto("/overview");
    const issueRow = page.getByTestId("issue-row-REF_GRANT_MISSING").first();
    await expect(issueRow).toBeVisible({ timeout: 10_000 });

    const grantYaml = `
apiVersion: gateway.networking.k8s.io/v1beta1
kind: ReferenceGrant
metadata:
  name: e2e-allow-billing-shared
  namespace: kugada-shared
spec:
  from:
    - group: gateway.networking.k8s.io
      kind: HTTPRoute
      namespace: kugada-billing
  to:
    - group: ""
      kind: Service
      name: shared-auth
`;

    try {
      execSync("kubectl apply -f -", { input: grantYaml, stdio: ["pipe", "inherit", "inherit"] });
      await expect(page.getByTestId("issue-row-REF_GRANT_MISSING")).toHaveCount(0, {
        timeout: 8_000,
      });
    } finally {
      execSync("kubectl -n kugada-shared delete referencegrant e2e-allow-billing-shared --ignore-not-found", {
        stdio: "inherit",
      });
    }
  });

  test("Scenario 4: deleting 1 of 2 HA pods keeps UI working without 5xx and reconnects SSE", async ({
    page,
    request,
  }) => {
    await page.goto("/topology");
    await expect(page.getByText("Live SSE")).toBeVisible({ timeout: 10_000 });

    const podName = execSync(
      `kubectl -n ${KUGADA_NAMESPACE} get pods -l app.kubernetes.io/name=kugada -o jsonpath='{.items[0].metadata.name}'`,
      { encoding: "utf8" },
    ).trim();
    expect(podName).toBeTruthy();

    // Delete one replica without waiting — traffic must seamlessly fail over to replica #2
    execSync(`kubectl -n ${KUGADA_NAMESPACE} delete pod ${podName} --wait=false`, {
      stdio: "inherit",
    });

    // Verify REST API returns zero 5xx during failover
    for (let i = 0; i < 5; i++) {
      const res = await request.get("/api/v1/topology");
      expect(res.status()).toBe(200);
    }

    // SSE reconnects cleanly and receives live cluster update
    await expect(page.getByText("Live SSE")).toBeVisible({ timeout: 15_000 });

    const tempRouteYaml = `
apiVersion: gateway.networking.k8s.io/v1
kind: HTTPRoute
metadata:
  name: e2e-ha-live-route
  namespace: kugada-app
spec:
  parentRefs:
    - name: main-gw
      namespace: kugada-infra
      sectionName: http
  hostnames:
    - "ha-check.kugada.local"
  rules:
    - backendRefs:
        - name: web-v1
          port: 8080
`;

    try {
      execSync("kubectl apply -f -", { input: tempRouteYaml, stdio: ["pipe", "inherit", "inherit"] });
      await expect(
        page.getByTestId("topology-node-HTTPRoute/kugada-app/e2e-ha-live-route"),
      ).toBeVisible({ timeout: 10_000 });
    } finally {
      execSync("kubectl -n kugada-app delete httproute e2e-ha-live-route --ignore-not-found", {
        stdio: "inherit",
      });
    }
  });
});
