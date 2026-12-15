import { useMemo, useState } from "react";
import { useQuery } from "@tanstack/react-query";
import { Background, Controls, MarkerType, ReactFlow, type Edge as FlowEdge } from "@xyflow/react";
import "@xyflow/react/dist/style.css";
import { ArrowLeft, ArrowRight, GitBranch, ShieldAlert } from "lucide-react";
import { useTranslation } from "react-i18next";
import { Link, useNavigate, useParams } from "react-router-dom";
import { kugadaApi, type ResourceDetailResponse } from "@/api/client";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { NeedsAttentionPanel } from "@/features/overview/NeedsAttentionPanel";
import { computeTopologyLayout } from "@/features/topology/layout";
import {
  TopologyNodeCard,
  type TopologyFlowNode,
} from "@/features/topology/TopologyNodeCard";
import { YamlViewer } from "@/features/yaml-viewer/YamlViewer";

type DetailTab = "summary" | "relations" | "yaml" | "events";

const NODE_TYPES = { kugadaNode: TopologyNodeCard };

const FLOW_TIER_ORDER: Record<string, number> = {
  GatewayClass: 0,
  Gateway: 1,
  Listener: 2,
  HTTPRoute: 3,
  GRPCRoute: 3,
  TLSRoute: 3,
  TCPRoute: 3,
  Service: 4,
};

function statusVariant(status: ResourceDetailResponse["status"]) {
  if (status === "healthy") return "healthy" as const;
  if (status === "warning") return "warning" as const;
  if (status === "error") return "error" as const;
  return "neutral" as const;
}

function asObj(v: unknown): Record<string, unknown> {
  return v && typeof v === "object" && !Array.isArray(v) ? (v as Record<string, unknown>) : {};
}

function asArr(v: unknown): Record<string, unknown>[] {
  return Array.isArray(v) ? v.map(asObj) : [];
}

function kindToPlural(kind: string): string | null {
  switch (kind) {
    case "GatewayClass":
      return "gatewayclasses";
    case "Gateway":
      return "gateways";
    case "HTTPRoute":
      return "httproutes";
    case "GRPCRoute":
      return "grpcroutes";
    case "TLSRoute":
      return "tlsroutes";
    case "TCPRoute":
      return "tcproutes";
    case "ReferenceGrant":
      return "referencegrants";
    default:
      return null;
  }
}

export function ResourceDetailPage() {
  const { t } = useTranslation();
  const navigate = useNavigate();
  const { kind = "httproutes", namespace, name = "" } = useParams<{
    kind: string;
    namespace?: string;
    name: string;
  }>();
  const plural = kind.toLowerCase();
  const [tab, setTab] = useState<DetailTab>("summary");

  const detailQuery = useQuery({
    queryKey: ["resources", "detail", plural, namespace ?? "", name],
    queryFn: () => kugadaApi.getResourceDetail(plural, name, namespace),
    enabled: Boolean(name),
  });

  const eventsQuery = useQuery({
    queryKey: ["resources", "events", plural, namespace ?? "", name],
    queryFn: () => kugadaApi.getResourceEvents(plural, name, namespace),
    enabled: Boolean(name) && tab === "events",
  });

  const detail = detailQuery.data;

  const miniFlow = useMemo(() => {
    const rel = detail?.relations;
    if (!rel || rel.nodes.length === 0) return { nodes: [] as TopologyFlowNode[], edges: [] as FlowEdge[] };
    const positioned = computeTopologyLayout(rel.nodes, rel.edges);
    const nodes: TopologyFlowNode[] = positioned.map(({ node, x, y }) => ({
      id: node.id,
      type: "kugadaNode",
      position: { x, y },
      data: {
        item: node,
        dimmed: false,
        selectedNode: node.name === detail.name && (node.namespace ?? "") === (detail.namespace ?? ""),
      },
    }));
    const edges: FlowEdge[] = rel.edges.map((e) => {
      const stroke = e.status === "error" ? "#f43f5e" : e.status === "warning" ? "#f59e0b" : "#10b981";
      return {
        id: e.id,
        source: e.source,
        target: e.target,
        label: e.label,
        markerEnd: { type: MarkerType.ArrowClosed, color: stroke },
        style: {
          stroke,
          strokeWidth: 2,
          strokeDasharray: e.status === "error" ? "6 4" : undefined,
        },
      };
    });
    return { nodes, edges };
  }, [detail]);

  if (detailQuery.isLoading) {
    return (
      <div className="flex-1 flex items-center justify-center text-sm text-[var(--muted)]">
        {t("resources.loading")}
      </div>
    );
  }

  if (detailQuery.isError || !detail) {
    return (
      <div className="flex-1 flex items-center justify-center">
        <Badge variant="error">{t("resources.error")}</Badge>
      </div>
    );
  }

  const spec = asObj(detail.raw.spec);
  const status = asObj(detail.raw.status);
  const topologyNodeId =
    detail.kind === "GatewayClass"
      ? `GatewayClass/${detail.name}`
      : detail.namespace
        ? `${detail.kind}/${detail.namespace}/${detail.name}`
        : "";

  return (
    <main className="flex-1 overflow-y-auto p-6 space-y-5">
      {/* Header */}
      <div className="flex flex-wrap items-center justify-between gap-3">
        <div className="space-y-1">
          <Link
            to={`/resources/${plural}`}
            className="inline-flex items-center gap-1 text-xs text-[var(--muted)] hover:text-[var(--text)]"
          >
            <ArrowLeft className="w-3.5 h-3.5" />
            <span>{t("resources.backToList")}</span>
          </Link>
          <div className="flex flex-wrap items-center gap-2.5">
            <Badge variant="neutral">{detail.kind}</Badge>
            <h2 className="text-lg font-bold font-mono">
              {detail.namespace ? `${detail.namespace}/` : ""}
              {detail.name}
            </h2>
            <Badge variant={statusVariant(detail.status)}>{detail.status}</Badge>
          </div>
        </div>

        {topologyNodeId && (
          <Link
            to={`/topology?selected=${encodeURIComponent(topologyNodeId)}`}
            className="inline-flex items-center gap-1.5 h-8 px-3 rounded-md border border-[var(--border)] bg-[var(--surface)] text-xs font-medium hover:bg-slate-100 dark:hover:bg-slate-800"
          >
            <GitBranch className="w-3.5 h-3.5" />
            <span>{t("overview.openTopology")}</span>
          </Link>
        )}
      </div>

      {/* Traefik Hub-style Request Flow Bar */}
      {detail.relations.nodes.length > 0 && (
        <section className="rounded-xl border border-[var(--border)] bg-[var(--surface)] px-4 py-3 space-y-2">
          <div className="text-[11px] font-semibold uppercase tracking-wider text-[var(--muted)]">
            {t("resources.requestFlow")}
          </div>
          <div className="flex flex-wrap items-center gap-2 text-xs">
            {[...detail.relations.nodes]
              .sort(
                (a, b) =>
                  (FLOW_TIER_ORDER[a.kind] ?? 9) - (FLOW_TIER_ORDER[b.kind] ?? 9) ||
                  a.id.localeCompare(b.id),
              )
              .map((n, idx) => (
                <div key={n.id} className="inline-flex items-center gap-2">
                  {idx > 0 && <ArrowRight className="w-3.5 h-3.5 text-[var(--muted)]" />}
                  <span className="inline-flex items-center gap-1.5 px-2.5 py-1 rounded-lg border border-[var(--border)] bg-[var(--bg)] font-mono">
                    <span className="text-[10px] text-[var(--muted)]">{n.kind}</span>
                    <span>{n.namespace && n.kind !== "Listener" ? `${n.namespace}/${n.name}` : n.name}</span>
                    <Badge variant={statusVariant(n.status)}>{n.status}</Badge>
                  </span>
                </div>
              ))}
          </div>
        </section>
      )}

      {/* Diagnostics Banner */}
      {detail.diagnostics.length > 0 && <NeedsAttentionPanel issues={detail.diagnostics} />}

      {/* Tab Bar */}
      <div className="flex items-center gap-1.5 border-b border-[var(--border)] pb-2">
        {(
          [
            ["summary", t("resources.tabSummary")],
            ["relations", t("resources.tabRelations")],
            ["yaml", t("resources.tabYaml")],
            ["events", t("resources.tabEvents")],
          ] as const
        ).map(([key, label]) => (
          <Button
            key={key}
            type="button"
            size="sm"
            variant={tab === key ? "default" : "ghost"}
            onClick={() => setTab(key)}
          >
            {label}
          </Button>
        ))}
      </div>

      {/* Tab 1: Summary */}
      {tab === "summary" && (
        <div className="space-y-4">
          {detail.kind === "Gateway" && (
            <section className="rounded-xl border border-[var(--border)] bg-[var(--surface)] overflow-x-auto">
              <div className="px-4 py-3 border-b border-[var(--border)] text-xs font-semibold">
                {t("resources.listenersMatrix")}
              </div>
              <table className="w-full text-left text-xs">
                <thead className="border-b border-[var(--border)] text-[11px] uppercase text-[var(--muted)]">
                  <tr>
                    <th className="px-4 py-2.5">Listener</th>
                    <th className="px-4 py-2.5">Protocol:Port</th>
                    <th className="px-4 py-2.5">Hostname</th>
                    <th className="px-4 py-2.5">Routes</th>
                    <th className="px-4 py-2.5">Conditions</th>
                  </tr>
                </thead>
                <tbody className="divide-y divide-[var(--border)]">
                  {asArr(spec.listeners).map((l) => {
                    const lName = String(l.name ?? "");
                    const st = asArr(status.listeners).find((sl) => sl.name === lName);
                    const conds = asArr(st?.conditions);
                    return (
                      <tr key={lName}>
                        <td className="px-4 py-2.5 font-mono font-semibold">{lName}</td>
                        <td className="px-4 py-2.5 font-mono">
                          {String(l.protocol ?? "")}:{String(l.port ?? "")}
                        </td>
                        <td className="px-4 py-2.5 font-mono text-[var(--muted)]">
                          {String(l.hostname ?? "*")}
                        </td>
                        <td className="px-4 py-2.5">{String(st?.attachedRoutes ?? 0)}</td>
                        <td className="px-4 py-2.5">
                          <div className="flex flex-wrap gap-1">
                            {conds.map((c) => {
                              const ct = String(c.type ?? "");
                              const cs = String(c.status ?? "");
                              const bad =
                                (ct === "Conflicted" && cs === "True") ||
                                (ct !== "Conflicted" && cs !== "True");
                              return (
                                <Badge key={ct} variant={bad ? "error" : "healthy"}>
                                  {ct}: {cs}
                                </Badge>
                              );
                            })}
                          </div>
                        </td>
                      </tr>
                    );
                  })}
                </tbody>
              </table>
            </section>
          )}

          {["HTTPRoute", "GRPCRoute", "TLSRoute", "TCPRoute"].includes(detail.kind) && (
            <section className="space-y-3">
              <h3 className="text-xs font-semibold uppercase tracking-wider text-[var(--muted)]">
                {t("resources.routingRules")}
              </h3>
              {asArr(spec.rules).map((rule, idx) => {
                const matches = asArr(rule.matches);
                const filters = asArr(rule.filters);
                const backends = asArr(rule.backendRefs);
                const totalWeight = backends.reduce(
                  (acc, b) => acc + (typeof b.weight === "number" ? b.weight : 1),
                  0,
                );
                return (
                  <div
                    key={idx}
                    data-testid={`route-rule-${idx}`}
                    className="rounded-xl border border-[var(--border)] bg-[var(--surface)] p-4 space-y-3"
                  >
                    <div className="text-xs font-semibold">
                      {t("resources.ruleLabel", { index: idx + 1 })}
                    </div>

                    <div className="grid md:grid-cols-3 gap-4 text-xs">
                      <div className="space-y-1.5">
                        <div className="text-[11px] font-semibold uppercase text-[var(--muted)]">
                          {t("resources.matches")}
                        </div>
                        {matches.length === 0 ? (
                          <div className="font-mono text-[var(--muted)]">/* (default)</div>
                        ) : (
                          matches.map((m, mi) => {
                            const p = asObj(m.path);
                            const method = asObj(m.method);
                            return (
                              <div key={mi} className="font-mono px-2 py-1 rounded bg-slate-500/10">
                                {p.value
                                  ? `${String(p.type ?? "PathPrefix")} ${String(p.value)}`
                                  : method.service
                                    ? `${String(method.service)}/${String(method.method ?? "*")}`
                                    : JSON.stringify(m)}
                              </div>
                            );
                          })
                        )}
                      </div>

                      <div className="space-y-1.5">
                        <div className="text-[11px] font-semibold uppercase text-[var(--muted)]">
                          {t("resources.filters")}
                        </div>
                        {filters.length === 0 ? (
                          <div className="text-[var(--muted)]">—</div>
                        ) : (
                          filters.map((f, fi) => {
                            const ext = asObj(f.extensionRef);
                            return (
                              <div
                                key={fi}
                                className="font-mono px-2 py-1 rounded bg-indigo-500/10 text-indigo-700 dark:text-indigo-300"
                              >
                                {f.type === "ExtensionRef"
                                  ? `Ext: ${String(ext.group ?? "")}/${String(ext.kind ?? "")}/${String(ext.name ?? "")}`
                                  : String(f.type ?? "Filter")}
                              </div>
                            );
                          })
                        )}
                      </div>

                      <div className="space-y-2">
                        <div className="text-[11px] font-semibold uppercase text-[var(--muted)]">
                          {t("resources.backends")}
                        </div>
                        {backends.map((b, bi) => {
                          const w = typeof b.weight === "number" ? b.weight : 1;
                          const pct = totalWeight > 0 ? Math.round((w / totalWeight) * 100) : 0;
                          const bNS = typeof b.namespace === "string" ? b.namespace : detail.namespace;
                          return (
                            <div key={bi} className="space-y-1">
                              <div className="flex items-center justify-between font-mono">
                                <span>
                                  {bNS ? `${bNS}/` : ""}
                                  {String(b.name ?? "")}:{String(b.port ?? "")}
                                </span>
                                <span className="font-semibold">{pct}%</span>
                              </div>
                              <div className="h-1.5 w-full rounded-full bg-slate-200 dark:bg-slate-800 overflow-hidden">
                                <div
                                  className="h-full bg-blue-500 dark:bg-sky-400 rounded-full"
                                  style={{ width: `${pct}%` }}
                                />
                              </div>
                            </div>
                          );
                        })}
                      </div>
                    </div>
                  </div>
                );
              })}
            </section>
          )}

          {detail.kind === "ReferenceGrant" && (
            <section className="rounded-xl border border-[var(--border)] bg-[var(--surface)] p-4 grid md:grid-cols-2 gap-4 text-xs">
              <div className="space-y-2">
                <div className="text-[11px] font-semibold uppercase text-[var(--muted)]">
                  {t("resources.grantFrom")}
                </div>
                {asArr(spec.from).map((f, i) => (
                  <div key={i} className="font-mono px-2.5 py-1.5 rounded bg-slate-500/10">
                    {String(f.kind ?? "")} in ns/{String(f.namespace ?? "")} ({String(f.group ?? "")})
                  </div>
                ))}
              </div>
              <div className="space-y-2">
                <div className="text-[11px] font-semibold uppercase text-[var(--muted)]">
                  {t("resources.grantTo")}
                </div>
                {asArr(spec.to).map((to, i) => (
                  <div key={i} className="font-mono px-2.5 py-1.5 rounded bg-emerald-500/10">
                    {String(to.kind ?? "")}/{String(to.name || "*")} ({String(to.group || "core")})
                  </div>
                ))}
              </div>
            </section>
          )}

          {detail.kind === "GatewayClass" && (
            <section className="rounded-xl border border-[var(--border)] bg-[var(--surface)] p-4 text-xs space-y-2">
              <div>
                <span className="text-[var(--muted)]">controllerName: </span>
                <span className="font-mono font-semibold">{String(spec.controllerName ?? "—")}</span>
              </div>
            </section>
          )}
        </div>
      )}

      {/* Tab 2: Relations Mini-Graph */}
      {tab === "relations" && (
        <div className="h-[440px] rounded-xl border border-[var(--border)] bg-[var(--surface)] overflow-hidden">
          {miniFlow.nodes.length === 0 ? (
            <div className="h-full flex items-center justify-center text-xs text-[var(--muted)]">
              {t("topology.empty")}
            </div>
          ) : (
            <ReactFlow
              nodes={miniFlow.nodes}
              edges={miniFlow.edges}
              nodeTypes={NODE_TYPES}
              fitView
              nodesDraggable={false}
              nodesConnectable={false}
              onNodeClick={(_, node) => {
                const targetPlural = kindToPlural(node.data.item.kind);
                if (!targetPlural) return;
                if (node.data.item.namespace) {
                  navigate(
                    `/resources/${targetPlural}/${encodeURIComponent(node.data.item.namespace)}/${encodeURIComponent(node.data.item.name)}`,
                  );
                } else {
                  navigate(`/resources/${targetPlural}/${encodeURIComponent(node.data.item.name)}`);
                }
              }}
            >
              <Background gap={20} size={1} />
              <Controls />
            </ReactFlow>
          )}
        </div>
      )}

      {/* Tab 3: Read-Only YAML Viewer (CodeMirror 6) */}
      {tab === "yaml" && (
        <YamlViewer
          raw={detail.raw}
          filename={`${detail.kind.toLowerCase()}-${detail.name}.yaml`}
        />
      )}

      {/* Tab 4: Kubernetes Events */}
      {tab === "events" && (
        <section
          data-testid="events-tab-panel"
          className="rounded-xl border border-[var(--border)] bg-[var(--surface)] overflow-hidden"
        >
          {eventsQuery.isLoading ? (
            <div className="p-6 text-center text-xs text-[var(--muted)]">{t("resources.loading")}</div>
          ) : eventsQuery.data && !eventsQuery.data.readable ? (
            <div
              data-testid="events-forbidden-banner"
              className="p-5 flex items-center gap-2.5 text-xs text-amber-700 dark:text-amber-300 bg-amber-500/10"
            >
              <ShieldAlert className="w-4 h-4 shrink-0" />
              <span>{t("resources.eventsForbidden")}</span>
            </div>
          ) : !eventsQuery.data || eventsQuery.data.items.length === 0 ? (
            <div className="p-6 text-center text-xs text-[var(--muted)]">{t("resources.eventsEmpty")}</div>
          ) : (
            <table className="w-full text-left text-xs">
              <thead className="border-b border-[var(--border)] text-[11px] uppercase text-[var(--muted)]">
                <tr>
                  <th className="px-4 py-2.5">{t("resources.eventType")}</th>
                  <th className="px-4 py-2.5">{t("resources.eventReason")}</th>
                  <th className="px-4 py-2.5">{t("resources.eventMessage")}</th>
                  <th className="px-4 py-2.5">{t("resources.eventCount")}</th>
                  <th className="px-4 py-2.5">{t("resources.eventSource")}</th>
                  <th className="px-4 py-2.5">{t("resources.eventLastSeen")}</th>
                </tr>
              </thead>
              <tbody className="divide-y divide-[var(--border)]">
                {eventsQuery.data.items.map((ev, idx) => (
                  <tr key={`${ev.reason}-${idx}`}>
                    <td className="px-4 py-2.5">
                      <Badge variant={ev.type === "Warning" ? "warning" : "healthy"}>{ev.type}</Badge>
                    </td>
                    <td className="px-4 py-2.5 font-mono font-semibold">{ev.reason}</td>
                    <td className="px-4 py-2.5 text-[var(--muted)]">{ev.message}</td>
                    <td className="px-4 py-2.5 font-mono">{ev.count}</td>
                    <td className="px-4 py-2.5 font-mono text-[var(--muted)]">{ev.source || "—"}</td>
                    <td className="px-4 py-2.5 font-mono text-[var(--muted)]">{ev.lastTimestamp || "—"}</td>
                  </tr>
                ))}
              </tbody>
            </table>
          )}
        </section>
      )}
    </main>
  );
}
