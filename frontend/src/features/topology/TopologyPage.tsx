import { useMemo, useState } from "react";
import { useQuery } from "@tanstack/react-query";
import {
  Background,
  Controls,
  MarkerType,
  MiniMap,
  ReactFlow,
  type Edge as FlowEdge,
} from "@xyflow/react";
import "@xyflow/react/dist/style.css";
import { AlertTriangle, RotateCcw, Search } from "lucide-react";
import { useTranslation } from "react-i18next";
import { useSearchParams } from "react-router-dom";
import { kugadaApi, type TopologyEdge, type TopologyNode } from "@/api/client";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { computeHighlightedChain, computeTopologyLayout } from "@/features/topology/layout";
import { NodeInspectorDrawer } from "@/features/topology/NodeInspectorDrawer";
import {
  TopologyNodeCard,
  type TopologyFlowNode,
} from "@/features/topology/TopologyNodeCard";
import { useUIStore } from "@/store/uiStore";

const SMART_FOCUS_ROUTE_THRESHOLD = 40;
const NODE_TYPES = { kugadaNode: TopologyNodeCard };
const ROUTE_KINDS = ["HTTPRoute", "GRPCRoute", "TLSRoute", "TCPRoute"] as const;

export function TopologyPage() {
  const { t } = useTranslation();
  const theme = useUIStore((s) => s.theme);
  const [searchParams, setSearchParams] = useSearchParams();
  const [hoveredNodeId, setHoveredNodeId] = useState<string | null>(null);

  const namespaceFilter = searchParams.get("namespace") ?? "";
  const gatewayFilter = searchParams.get("gateway") ?? "";
  const routeKindFilter = searchParams.get("routeKind") ?? "";
  const searchFilter = searchParams.get("search") ?? "";
  const onlyProblems = searchParams.get("onlyProblems") === "true";
  const selectedNodeId = searchParams.get("selected") ?? "";
  const showAllOverride = searchParams.get("showAll") === "true";

  const updateParam = (key: string, value: string | boolean | null) => {
    const next = new URLSearchParams(searchParams);
    if (!value) {
      next.delete(key);
    } else {
      next.set(key, String(value));
    }
    setSearchParams(next, { replace: true });
  };

  const resetFilters = () => {
    setSearchParams(new URLSearchParams(), { replace: true });
  };

  // Fetch full unfiltered graph when needed for filter dropdown options + Smart Focus decision.
  const topologyQuery = useQuery({
    queryKey: ["topology", namespaceFilter, gatewayFilter, onlyProblems, searchFilter],
    queryFn: () =>
      kugadaApi.getTopology({
        namespace: namespaceFilter || undefined,
        gateway: gatewayFilter || undefined,
        onlyProblems: onlyProblems || undefined,
        search: searchFilter || undefined,
      }),
  });

  const rawGraph = topologyQuery.data;

  // Smart Focus: when > 40 routes and no explicit user filter or override is active,
  // focus on problematic branches (if errors exist) or the first Gateway for readability.
  const hasExplicitFilter = Boolean(
    namespaceFilter || gatewayFilter || routeKindFilter || searchFilter || onlyProblems,
  );

  const { visibleNodes, visibleEdges, smartFocusScope } = useMemo(() => {
    if (!rawGraph) {
      return { visibleNodes: [] as TopologyNode[], visibleEdges: [] as TopologyEdge[], smartFocusScope: null as string | null };
    }

    let nodes = rawGraph.nodes;
    let edges = rawGraph.edges;
    let scope: string | null = null;

    // Optional client-side route kind filter (preserving upstream+downstream chains).
    if (routeKindFilter) {
      const matchingRouteIds = nodes
        .filter((n) => n.kind === routeKindFilter)
        .map((n) => n.id);
      const keepIds = new Set<string>();
      for (const id of matchingRouteIds) {
        const chain = computeHighlightedChain(id, edges);
        chain.nodeIds.forEach((cid) => keepIds.add(cid));
      }
      nodes = nodes.filter((n) => keepIds.has(n.id));
      edges = edges.filter((e) => keepIds.has(e.source) && keepIds.has(e.target));
    }

    // Apply Smart Focus when cluster exceeds 40 routes.
    if (!hasExplicitFilter && !showAllOverride && rawGraph.stats.totalRoutes > SMART_FOCUS_ROUTE_THRESHOLD) {
      if (rawGraph.stats.problemNodes > 0) {
        scope = t("topology.smartFocusProblems");
        const keepIds = new Set<string>();
        for (const n of nodes) {
          if (n.status === "error" || n.status === "warning" || n.missing) {
            const chain = computeHighlightedChain(n.id, edges);
            chain.nodeIds.forEach((cid) => keepIds.add(cid));
          }
        }
        nodes = nodes.filter((n) => keepIds.has(n.id));
        edges = edges.filter((e) => keepIds.has(e.source) && keepIds.has(e.target));
      } else {
        const firstGW = nodes.find((n) => n.kind === "Gateway");
        if (firstGW) {
          scope = firstGW.namespace ? `${firstGW.namespace}/${firstGW.name}` : firstGW.name;
          const chain = computeHighlightedChain(firstGW.id, edges);
          nodes = nodes.filter((n) => chain.nodeIds.has(n.id));
          edges = edges.filter((e) => chain.nodeIds.has(e.source) && chain.nodeIds.has(e.target));
        }
      }
    }

    return { visibleNodes: nodes, visibleEdges: edges, smartFocusScope: scope };
  }, [rawGraph, routeKindFilter, hasExplicitFilter, showAllOverride, t]);

  const namespaces = useMemo(() => {
    const set = new Set<string>();
    for (const n of rawGraph?.nodes ?? []) {
      if (n.namespace) set.add(n.namespace);
    }
    return Array.from(set).sort();
  }, [rawGraph]);

  const gateways = useMemo(() => {
    return (rawGraph?.nodes ?? [])
      .filter((n) => n.kind === "Gateway")
      .map((n) => (n.namespace ? `${n.namespace}/${n.name}` : n.name))
      .sort();
  }, [rawGraph]);

  const activeFocusId = hoveredNodeId || selectedNodeId || null;
  const highlighted = useMemo(
    () => computeHighlightedChain(activeFocusId, visibleEdges),
    [activeFocusId, visibleEdges],
  );

  const flowNodes: TopologyFlowNode[] = useMemo(() => {
    const positioned = computeTopologyLayout(visibleNodes, visibleEdges);
    return positioned.map(({ node, x, y }) => ({
      id: node.id,
      type: "kugadaNode",
      position: { x, y },
      data: {
        item: node,
        dimmed: Boolean(activeFocusId) && !highlighted.nodeIds.has(node.id),
        selectedNode: selectedNodeId === node.id,
      },
    }));
  }, [visibleNodes, visibleEdges, activeFocusId, highlighted.nodeIds, selectedNodeId]);

  const flowEdges: FlowEdge[] = useMemo(() => {
    return visibleEdges.map((e) => {
      const isDimmed = Boolean(activeFocusId) && !highlighted.edgeIds.has(e.id);
      const stroke =
        e.status === "error"
          ? "#f43f5e"
          : e.status === "warning"
            ? "#f59e0b"
            : "#10b981";

      const grantSuffix =
        e.metadata?.referenceGrantStatus === "granted"
          ? ` • ${t("topology.grantGranted")}`
          : e.metadata?.referenceGrantStatus === "missing"
            ? ` • ${t("topology.grantMissing")}`
            : "";

      const fullLabel = `${e.label ?? ""}${grantSuffix}`.replace(/^ • /, "");

      return {
        id: e.id,
        source: e.source,
        target: e.target,
        label: fullLabel || undefined,
        animated: e.status === "error",
        markerEnd: { type: MarkerType.ArrowClosed, color: stroke },
        style: {
          stroke,
          strokeWidth: e.status === "error" ? 2.2 : 1.8,
          strokeDasharray: e.status === "error" ? "6 4" : undefined,
          opacity: isDimmed ? 0.18 : 1,
        },
        labelStyle: {
          fontSize: 10,
          fontWeight: 600,
          fill: theme === "dark" ? "#e2e8f0" : "#1e293b",
          opacity: isDimmed ? 0.2 : 1,
        },
        labelBgStyle: {
          fill: theme === "dark" ? "#0f172a" : "#ffffff",
          fillOpacity: 0.9,
        },
      };
    });
  }, [visibleEdges, activeFocusId, highlighted.edgeIds, theme, t]);

  const selectedNode = useMemo(
    () => visibleNodes.find((n) => n.id === selectedNodeId) ?? null,
    [visibleNodes, selectedNodeId],
  );

  return (
    <div className="flex-1 flex flex-col min-h-0">
      {/* Top Filter Bar */}
      <div className="px-4 py-2.5 border-b border-[var(--border)] bg-[var(--surface)] flex flex-wrap items-center gap-2">
        <div className="relative flex-1 min-w-[200px] max-w-xs">
          <Search className="w-3.5 h-3.5 text-[var(--muted)] absolute left-2.5 top-1/2 -translate-y-1/2" />
          <input
            type="text"
            value={searchFilter}
            onChange={(e) => updateParam("search", e.target.value)}
            placeholder={t("topology.searchPlaceholder")}
            aria-label={t("topology.searchPlaceholder")}
            className="w-full h-8 pl-8 pr-2.5 rounded-md border border-[var(--border)] bg-[var(--bg)] text-xs text-[var(--text)] placeholder:text-[var(--muted)] focus:outline-none focus:ring-1 focus:ring-blue-500"
          />
        </div>

        <select
          aria-label={t("topology.allNamespaces")}
          value={namespaceFilter}
          onChange={(e) => updateParam("namespace", e.target.value)}
          className="h-8 px-2.5 rounded-md border border-[var(--border)] bg-[var(--bg)] text-xs text-[var(--text)]"
        >
          <option value="">{t("topology.allNamespaces")}</option>
          {namespaces.map((ns) => (
            <option key={ns} value={ns}>
              {ns}
            </option>
          ))}
        </select>

        <select
          aria-label={t("topology.allGateways")}
          value={gatewayFilter}
          onChange={(e) => updateParam("gateway", e.target.value)}
          className="h-8 px-2.5 rounded-md border border-[var(--border)] bg-[var(--bg)] text-xs text-[var(--text)]"
        >
          <option value="">{t("topology.allGateways")}</option>
          {gateways.map((gw) => (
            <option key={gw} value={gw}>
              {gw}
            </option>
          ))}
        </select>

        <select
          aria-label={t("topology.allRouteKinds")}
          value={routeKindFilter}
          onChange={(e) => updateParam("routeKind", e.target.value)}
          className="h-8 px-2.5 rounded-md border border-[var(--border)] bg-[var(--bg)] text-xs text-[var(--text)]"
        >
          <option value="">{t("topology.allRouteKinds")}</option>
          {ROUTE_KINDS.map((k) => (
            <option key={k} value={k}>
              {k}
            </option>
          ))}
        </select>

        <Button
          type="button"
          variant={onlyProblems ? "default" : "outline"}
          onClick={() => updateParam("onlyProblems", !onlyProblems)}
          aria-pressed={onlyProblems}
        >
          <AlertTriangle className="w-3.5 h-3.5" />
          <span>{t("topology.onlyProblems")}</span>
        </Button>

        {(hasExplicitFilter || showAllOverride) && (
          <Button type="button" variant="ghost" onClick={resetFilters}>
            <RotateCcw className="w-3.5 h-3.5" />
            <span>{t("topology.resetFilters")}</span>
          </Button>
        )}

        {rawGraph && (
          <div className="ml-auto text-[11px] text-[var(--muted)]">
            {t("topology.stats", {
              nodes: visibleNodes.length,
              edges: visibleEdges.length,
              problems: rawGraph.stats.problemNodes,
            })}
          </div>
        )}
      </div>

      {/* Smart Focus Banner (> 40 routes) */}
      {smartFocusScope && rawGraph && (
        <div
          data-testid="smart-focus-banner"
          className="px-4 py-2 border-b border-amber-500/30 bg-amber-500/10 flex flex-wrap items-center justify-between gap-2 text-xs"
        >
          <span className="text-amber-800 dark:text-amber-200">
            {t("topology.smartFocusBanner", {
              totalRoutes: rawGraph.stats.totalRoutes,
              scope: smartFocusScope,
            })}
          </span>
          <Button type="button" size="sm" onClick={() => updateParam("showAll", true)}>
            {t("topology.showFullCluster", { totalRoutes: rawGraph.stats.totalRoutes })}
          </Button>
        </div>
      )}

      {/* Main Canvas + Inspector Drawer */}
      <div className="flex-1 flex min-h-0 relative">
        <div className="flex-1 min-w-0 h-full">
          {topologyQuery.isLoading ? (
            <div className="h-full flex items-center justify-center text-sm text-[var(--muted)]">
              {t("topology.loading")}
            </div>
          ) : topologyQuery.isError ? (
            <div className="h-full flex items-center justify-center">
              <Badge variant="error">{t("topology.error")}</Badge>
            </div>
          ) : visibleNodes.length === 0 ? (
            <div className="h-full flex items-center justify-center text-sm text-[var(--muted)]">
              {t("topology.empty")}
            </div>
          ) : (
            <ReactFlow
              nodes={flowNodes}
              edges={flowEdges}
              nodeTypes={NODE_TYPES}
              fitView
              fitViewOptions={{ padding: 0.18 }}
              minZoom={0.2}
              maxZoom={1.6}
              nodesDraggable={false}
              nodesConnectable={false}
              onNodeMouseEnter={(_, node) => setHoveredNodeId(node.id)}
              onNodeMouseLeave={() => setHoveredNodeId(null)}
              onNodeClick={(_, node) => updateParam("selected", node.id)}
              onPaneClick={() => updateParam("selected", null)}
            >
              <Background gap={20} size={1} />
              <Controls />
              <MiniMap pannable zoomable />
            </ReactFlow>
          )}
        </div>

        <NodeInspectorDrawer
          node={selectedNode}
          allNodes={visibleNodes}
          edges={visibleEdges}
          onClose={() => updateParam("selected", null)}
          onSelectNode={(id) => updateParam("selected", id)}
        />
      </div>
    </div>
  );
}
