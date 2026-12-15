import { apiUrl } from "@/lib/runtime-config";
import type { components } from "@/api/schema";

export type HealthResponse = components["schemas"]["HealthResponse"];
export type ReadyResponse = components["schemas"]["ReadyResponse"];
export type DiscoveryResponse = components["schemas"]["DiscoveryResponse"];
export type TopologyResponse = components["schemas"]["TopologyResponse"];
export type TopologyNode = components["schemas"]["TopologyNode"];
export type TopologyEdge = components["schemas"]["TopologyEdge"];

export interface TopologyQueryParams {
  namespace?: string;
  gatewayClass?: string;
  gateway?: string;
  onlyProblems?: boolean;
  search?: string;
}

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
  getDiscovery: () => fetchJson<DiscoveryResponse>("/discovery"),
  getTopology: (params?: TopologyQueryParams) => {
    const qs = new URLSearchParams();
    if (params?.namespace) qs.set("namespace", params.namespace);
    if (params?.gatewayClass) qs.set("gatewayClass", params.gatewayClass);
    if (params?.gateway) qs.set("gateway", params.gateway);
    if (params?.onlyProblems) qs.set("onlyProblems", "true");
    if (params?.search) qs.set("search", params.search);
    const suffix = qs.toString() ? `?${qs.toString()}` : "";
    return fetchJson<TopologyResponse>(`/topology${suffix}`);
  },
};
