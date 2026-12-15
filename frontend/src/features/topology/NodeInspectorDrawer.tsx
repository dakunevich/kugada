import { ArrowRight, ExternalLink, X } from "lucide-react";
import { useTranslation } from "react-i18next";
import { Link } from "react-router-dom";
import type { TopologyEdge, TopologyNode } from "@/api/client";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";

interface NodeInspectorDrawerProps {
  node: TopologyNode | null;
  allNodes: TopologyNode[];
  edges: TopologyEdge[];
  onClose: () => void;
  onSelectNode: (nodeId: string) => void;
}

function statusVariant(status: TopologyNode["status"]) {
  if (status === "healthy") return "healthy" as const;
  if (status === "warning") return "warning" as const;
  if (status === "error") return "error" as const;
  return "neutral" as const;
}

function detailPathForNode(node: TopologyNode): string | null {
  if (node.missing || node.externalNoRbac) return null;
  const pluralMap: Partial<Record<TopologyNode["kind"], string>> = {
    GatewayClass: "gatewayclasses",
    Gateway: "gateways",
    HTTPRoute: "httproutes",
    GRPCRoute: "grpcroutes",
    TLSRoute: "tlsroutes",
    TCPRoute: "tcproutes",
  };
  const plural = pluralMap[node.kind];
  if (!plural) return null;
  if (node.namespace) {
    return `/resources/${plural}/${encodeURIComponent(node.namespace)}/${encodeURIComponent(node.name)}`;
  }
  return `/resources/${plural}/${encodeURIComponent(node.name)}`;
}

export function NodeInspectorDrawer({
  node,
  allNodes,
  edges,
  onClose,
  onSelectNode,
}: NodeInspectorDrawerProps) {
  const { t } = useTranslation();
  if (!node) return null;

  const nodeById = new Map(allNodes.map((n) => [n.id, n]));
  const incoming = edges
    .filter((e) => e.target === node.id)
    .map((e) => ({ edge: e, peer: nodeById.get(e.source) }))
    .filter((x) => Boolean(x.peer));
  const outgoing = edges
    .filter((e) => e.source === node.id)
    .map((e) => ({ edge: e, peer: nodeById.get(e.target) }))
    .filter((x) => Boolean(x.peer));

  const s = node.summary ?? {};
  const detailPath = detailPathForNode(node);

  return (
    <aside
      data-testid="topology-inspector-drawer"
      className="w-80 shrink-0 border-l border-[var(--border)] bg-[var(--surface)] flex flex-col overflow-hidden"
    >
      <div className="px-4 py-3 border-b border-[var(--border)] flex items-center justify-between gap-2">
        <div className="min-w-0">
          <div className="text-[11px] font-semibold uppercase tracking-wide text-[var(--muted)]">
            {node.kind}
          </div>
          <div className="font-semibold text-sm truncate" title={node.name}>
            {node.name}
          </div>
        </div>
        <Button variant="ghost" size="sm" aria-label={t("topology.drawer.close")} onClick={onClose}>
          <X className="w-4 h-4" />
        </Button>
      </div>

      <div className="p-4 space-y-4 overflow-y-auto text-xs flex-1">
        {detailPath && (
          <Link
            to={detailPath}
            className="w-full inline-flex items-center justify-center gap-1.5 h-8 px-3 rounded-md bg-blue-600 text-white text-xs font-medium hover:bg-blue-700"
          >
            <span>{t("resources.openDetails")}</span>
            <ExternalLink className="w-3.5 h-3.5" />
          </Link>
        )}
        <div className="flex items-center justify-between">
          <span className="text-[var(--muted)]">{t("topology.drawer.status")}</span>
          <Badge variant={statusVariant(node.status)}>{node.status}</Badge>
        </div>

        {node.namespace && (
          <div className="flex items-center justify-between">
            <span className="text-[var(--muted)]">{t("topology.drawer.namespace")}</span>
            <span className="font-mono">{node.namespace}</span>
          </div>
        )}

        {node.missing && (
          <div className="rounded-lg border border-rose-500/40 bg-rose-500/10 p-2.5 text-rose-700 dark:text-rose-300">
            {t("topology.drawer.missingHint")}
          </div>
        )}

        {node.externalNoRbac && (
          <div className="rounded-lg border border-slate-400/40 bg-slate-500/10 p-2.5 text-[var(--muted)]">
            {t("topology.drawer.externalHint")}
          </div>
        )}

        {s.controllerName && (
          <div>
            <div className="text-[var(--muted)] mb-1">{t("topology.drawer.controller")}</div>
            <div className="font-mono break-all">{s.controllerName}</div>
          </div>
        )}

        {s.addresses && s.addresses.length > 0 && (
          <div>
            <div className="text-[var(--muted)] mb-1">{t("topology.drawer.addresses")}</div>
            <div className="font-mono">{s.addresses.join(", ")}</div>
          </div>
        )}

        {s.protocol && s.port && (
          <div className="flex items-center justify-between">
            <span className="text-[var(--muted)]">{t("topology.drawer.protocolPort")}</span>
            <span className="font-mono">
              {s.protocol}:{s.port}
            </span>
          </div>
        )}

        {s.attachedRoutes !== undefined && (
          <div className="flex items-center justify-between">
            <span className="text-[var(--muted)]">{t("topology.drawer.attachedRoutes")}</span>
            <span className="font-semibold">{s.attachedRoutes}</span>
          </div>
        )}

        {(s.hostname || (s.hostnames && s.hostnames.length > 0)) && (
          <div>
            <div className="text-[var(--muted)] mb-1">{t("topology.drawer.hostnames")}</div>
            <div className="flex flex-wrap gap-1">
              {(s.hostnames ?? [s.hostname!]).map((h) => (
                <span key={h} className="font-mono px-1.5 py-0.5 rounded bg-slate-500/10">
                  {h}
                </span>
              ))}
            </div>
          </div>
        )}

        {s.readyEndpoints !== undefined && (
          <div className="flex items-center justify-between">
            <span className="text-[var(--muted)]">{t("topology.drawer.endpoints")}</span>
            <span className="font-mono">
              {s.readyEndpoints} / {s.totalEndpoints ?? s.readyEndpoints} Ready
            </span>
          </div>
        )}

        {s.extensionRefs && s.extensionRefs.length > 0 && (
          <div>
            <div className="text-[var(--muted)] mb-1.5">{t("topology.drawer.extensionRefs")}</div>
            <div className="space-y-1">
              {s.extensionRefs.map((ref) => (
                <div
                  key={`${ref.group}/${ref.kind}/${ref.name}`}
                  className="font-mono text-[11px] px-2 py-1 rounded border border-indigo-500/30 bg-indigo-500/10"
                >
                  {ref.group}/{ref.kind}: {ref.name}
                </div>
              ))}
            </div>
          </div>
        )}

        {s.conditions && s.conditions.length > 0 && (
          <div>
            <div className="text-[var(--muted)] mb-1.5">{t("topology.drawer.conditions")}</div>
            <div className="space-y-1.5">
              {s.conditions.map((c) => (
                <div key={c.type} className="rounded-lg border border-[var(--border)] p-2 space-y-0.5">
                  <div className="flex items-center justify-between">
                    <span className="font-semibold">{c.type}</span>
                    <Badge variant={c.status === "True" && c.type !== "Conflicted" ? "healthy" : "error"}>
                      {c.status}
                    </Badge>
                  </div>
                  {c.reason && <div className="text-[11px] font-mono text-[var(--muted)]">{c.reason}</div>}
                  {c.message && <div className="text-[11px] text-[var(--muted)]">{c.message}</div>}
                </div>
              ))}
            </div>
          </div>
        )}

        <div>
          <div className="text-[var(--muted)] mb-1.5">{t("topology.drawer.upstream")}</div>
          {incoming.length === 0 ? (
            <div className="text-[var(--muted)]">{t("topology.drawer.none")}</div>
          ) : (
            <div className="space-y-1">
              {incoming.map(({ edge, peer }) => (
                <button
                  key={edge.id}
                  type="button"
                  onClick={() => onSelectNode(peer!.id)}
                  className="w-full flex items-center justify-between gap-2 px-2 py-1.5 rounded-md border border-[var(--border)] hover:bg-slate-100 dark:hover:bg-slate-800 text-left cursor-pointer"
                >
                  <span className="truncate font-medium">
                    {peer!.kind}: {peer!.namespace ? `${peer!.namespace}/` : ""}
                    {peer!.name}
                  </span>
                  <ArrowRight className="w-3 h-3 shrink-0 text-[var(--muted)]" />
                </button>
              ))}
            </div>
          )}
        </div>

        <div>
          <div className="text-[var(--muted)] mb-1.5">{t("topology.drawer.downstream")}</div>
          {outgoing.length === 0 ? (
            <div className="text-[var(--muted)]">{t("topology.drawer.none")}</div>
          ) : (
            <div className="space-y-1">
              {outgoing.map(({ edge, peer }) => (
                <button
                  key={edge.id}
                  type="button"
                  onClick={() => onSelectNode(peer!.id)}
                  className="w-full flex items-center justify-between gap-2 px-2 py-1.5 rounded-md border border-[var(--border)] hover:bg-slate-100 dark:hover:bg-slate-800 text-left cursor-pointer"
                >
                  <div className="min-w-0">
                    <div className="truncate font-medium">
                      {peer!.kind}: {peer!.namespace ? `${peer!.namespace}/` : ""}
                      {peer!.name}
                    </div>
                    {edge.label && (
                      <div className="text-[10px] text-[var(--muted)] truncate">{edge.label}</div>
                    )}
                  </div>
                  <ArrowRight className="w-3 h-3 shrink-0 text-[var(--muted)]" />
                </button>
              ))}
            </div>
          )}
        </div>
      </div>
    </aside>
  );
}
