import { Handle, Position, type Node, type NodeProps } from "@xyflow/react";
import {
  Box,
  Cpu,
  Globe,
  Layers,
  Lock,
  Network,
  Radio,
  Server,
  ShieldAlert,
} from "lucide-react";
import { useTranslation } from "react-i18next";
import type { TopologyNode } from "@/api/client";
import { cn } from "@/lib/utils";

export interface TopologyFlowNodeData extends Record<string, unknown> {
  item: TopologyNode;
  dimmed: boolean;
  selectedNode: boolean;
}

export type TopologyFlowNode = Node<TopologyFlowNodeData, "kugadaNode">;

function kindIcon(kind: TopologyNode["kind"]) {
  switch (kind) {
    case "GatewayClass":
      return Cpu;
    case "Gateway":
      return Layers;
    case "Listener":
      return Server;
    case "HTTPRoute":
      return Globe;
    case "GRPCRoute":
      return Radio;
    case "TLSRoute":
      return Lock;
    case "TCPRoute":
      return Network;
    case "Service":
      return Box;
  }
}

function statusBorderClass(item: TopologyNode): string {
  if (item.missing) return "border-dashed border-rose-500 bg-rose-500/5";
  if (item.externalNoRbac) return "border-dashed border-slate-400 dark:border-slate-600 bg-slate-500/5";
  switch (item.status) {
    case "healthy":
      return "border-emerald-500/60 bg-[var(--surface)]";
    case "warning":
      return "border-amber-500/80 bg-amber-500/5";
    case "error":
      return "border-rose-500 bg-rose-500/5";
    default:
      return "border-[var(--border)] bg-[var(--surface)]";
  }
}

function statusDotClass(item: TopologyNode): string {
  if (item.missing || item.status === "error") return "bg-rose-500";
  if (item.status === "warning") return "bg-amber-500";
  if (item.status === "healthy") return "bg-emerald-500";
  return "bg-slate-400";
}

export function TopologyNodeCard({ data }: NodeProps<TopologyFlowNode>) {
  const { t } = useTranslation();
  const { item, dimmed, selectedNode } = data;
  const Icon = kindIcon(item.kind);
  const summary = item.summary ?? {};

  const subtitle = (() => {
    if (item.kind === "GatewayClass") return summary.controllerName ?? "";
    if (item.kind === "Gateway") return summary.addresses?.join(", ") || item.namespace || "";
    if (item.kind === "Listener") {
      const protoPort = summary.protocol && summary.port ? `${summary.protocol}:${summary.port}` : "";
      return [protoPort, summary.hostname].filter(Boolean).join(" • ");
    }
    if (item.kind === "Service") return item.namespace ?? "";
    if (summary.hostnames && summary.hostnames.length > 0) {
      const extra = summary.hostnames.length > 1 ? ` +${summary.hostnames.length - 1}` : "";
      return `${summary.hostnames[0]}${extra}`;
    }
    return item.namespace ?? "";
  })();

  return (
    <div
      data-testid={`topology-node-${item.id}`}
      className={cn(
        "w-[248px] rounded-xl border-2 px-3 py-2.5 shadow-sm transition-all duration-150 select-none",
        statusBorderClass(item),
        selectedNode && "ring-2 ring-blue-500 ring-offset-2 ring-offset-[var(--bg)]",
        dimmed && "opacity-25",
      )}
    >
      {item.kind !== "GatewayClass" && (
        <Handle type="target" position={Position.Left} className="!w-2 !h-2 !bg-slate-400" />
      )}

      <div className="flex items-center justify-between gap-2">
        <div className="flex items-center gap-1.5 min-w-0">
          <Icon className="w-3.5 h-3.5 text-blue-500 dark:text-sky-400 shrink-0" />
          <span className="text-[10px] font-semibold uppercase tracking-wide text-[var(--muted)]">
            {item.kind}
          </span>
        </div>
        <span className={cn("w-2 h-2 rounded-full shrink-0", statusDotClass(item))} />
      </div>

      <div className="mt-1 font-semibold text-xs text-[var(--text)] truncate" title={item.name}>
        {item.namespace && item.kind !== "Listener" ? (
          <>
            <span className="text-[var(--muted)] font-normal">{item.namespace}/</span>
            {item.name}
          </>
        ) : (
          item.name
        )}
      </div>

      {subtitle && (
        <div className="mt-0.5 text-[11px] text-[var(--muted)] truncate" title={subtitle}>
          {subtitle}
        </div>
      )}

      <div className="mt-2 flex flex-wrap items-center gap-1">
        {item.missing && (
          <span className="inline-flex items-center gap-1 px-1.5 py-0.5 rounded text-[10px] font-semibold bg-rose-500/15 text-rose-600 dark:text-rose-400">
            <ShieldAlert className="w-2.5 h-2.5" />
            {t("topology.missingBadge")}
          </span>
        )}
        {item.externalNoRbac && (
          <span className="px-1.5 py-0.5 rounded text-[10px] font-medium bg-slate-500/15 text-slate-600 dark:text-slate-300">
            {t("topology.externalNoRbacBadge")}
          </span>
        )}

        {item.kind === "Service" && summary.readyEndpoints !== undefined && (
          <span
            className={cn(
              "px-1.5 py-0.5 rounded text-[10px] font-semibold",
              summary.readyEndpoints === 0
                ? "bg-amber-500/15 text-amber-700 dark:text-amber-400"
                : "bg-emerald-500/15 text-emerald-700 dark:text-emerald-400",
            )}
          >
            {summary.readyEndpoints === 0
              ? t("topology.noReadyEndpoints", { total: summary.totalEndpoints ?? 0 })
              : t("topology.readyEndpoints", {
                  ready: summary.readyEndpoints,
                  total: summary.totalEndpoints ?? summary.readyEndpoints,
                })}
          </span>
        )}

        {summary.extensionRefs && summary.extensionRefs.length > 0 && (
          <span
            className="px-1.5 py-0.5 rounded text-[10px] font-medium bg-indigo-500/15 text-indigo-700 dark:text-indigo-300 truncate max-w-[160px]"
            title={summary.extensionRefs.map((e) => `${e.group}/${e.kind}/${e.name}`).join(", ")}
          >
            Ext: {summary.extensionRefs[0].kind}
          </span>
        )}

        {summary.conditions?.slice(0, 3).map((c) => {
          const isBad =
            (c.type === "Conflicted" && c.status === "True") ||
            (c.type !== "Conflicted" && c.status !== "True");
          const shortLabel =
            c.type === "Accepted"
              ? "Acc"
              : c.type === "Programmed"
                ? "Prog"
                : c.type === "ResolvedRefs"
                  ? "Refs"
                  : c.type;
          return (
            <span
              key={c.type}
              className={cn(
                "px-1.5 py-0.5 rounded text-[10px] font-medium",
                isBad
                  ? "bg-rose-500/15 text-rose-600 dark:text-rose-400"
                  : "bg-emerald-500/15 text-emerald-700 dark:text-emerald-400",
              )}
            >
              {shortLabel} {isBad ? "✗" : "✓"}
            </span>
          );
        })}
      </div>

      {item.kind !== "Service" && (
        <Handle type="source" position={Position.Right} className="!w-2 !h-2 !bg-slate-400" />
      )}
    </div>
  );
}
