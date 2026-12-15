import { apiUrl } from "@/lib/runtime-config";
import type { components } from "@/api/schema";

export type HealthResponse = components["schemas"]["HealthResponse"];
export type ReadyResponse = components["schemas"]["ReadyResponse"];

async function fetchJson<T>(path: string): Promise<T> {
  const response = await fetch(apiUrl(path), {
    headers: { Accept: "application/json" },
  });
  if (!response.ok) {
    throw new Error(`HTTP ${response.status} on ${path}`);
  }
  return (await response.json()) as T;
}

export const kugadaApi = {
  getHealthz: () => fetchJson<HealthResponse>("/healthz"),
  getReadyz: () => fetchJson<ReadyResponse>("/readyz"),
};
