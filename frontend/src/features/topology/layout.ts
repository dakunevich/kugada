import dagre from "@dagrejs/dagre";
import type { TopologyEdge, TopologyNode } from "@/api/client";

export const NODE_WIDTH = 248;
export const NODE_HEIGHT = 96;

export interface PositionedNode {
  node: TopologyNode;
  x: number;
  y: number;
}

const COLUMN_RANK: Record<TopologyNode["kind"], number> = {
  GatewayClass: 0,
  Gateway: 1,
  Listener: 2,
  HTTPRoute: 3,
  GRPCRoute: 3,
  TLSRoute: 3,
  TCPRoute: 3,
  Service: 4,
};

const COLUMN_X_SPACING = 330;

/**
 * Deterministic left-to-right 5-column layout using Dagre for vertical ordering
 * while pinning horizontal X coordinates to strict architectural tiers:
 * GatewayClass -> Gateway -> Listener -> Route -> Service.
 */
export function computeTopologyLayout(
  nodes: TopologyNode[],
  edges: TopologyEdge[],
): PositionedNode[] {
  const g = new dagre.graphlib.Graph();
  g.setDefaultEdgeLabel(() => ({}));
  g.setGraph({
    rankdir: "LR",
    nodesep: 28,
    ranksep: 90,
    marginx: 24,
    marginy: 24,
  });

  for (const n of nodes) {
    g.setNode(n.id, { width: NODE_WIDTH, height: NODE_HEIGHT });
  }
  for (const e of edges) {
    if (g.hasNode(e.source) && g.hasNode(e.target)) {
      g.setEdge(e.source, e.target);
    }
  }

  dagre.layout(g);

  // Align X strictly to tier columns and de-overlap Y within each column if needed.
  const byCol = new Map<number, PositionedNode[]>();
  for (const n of nodes) {
    const pos = g.node(n.id);
    const col = COLUMN_RANK[n.kind] ?? 3;
    const item: PositionedNode = {
      node: n,
      x: col * COLUMN_X_SPACING + 24,
      y: pos ? pos.y - NODE_HEIGHT / 2 : 24,
    };
    const list = byCol.get(col) ?? [];
    list.push(item);
    byCol.set(col, list);
  }

  const out: PositionedNode[] = [];
  for (const list of byCol.values()) {
    list.sort((a, b) => a.y - b.y || a.node.id.localeCompare(b.node.id));
    let lastBottom = -Infinity;
    for (const item of list) {
      if (item.y < lastBottom + 24) {
        item.y = lastBottom + 24;
      }
      lastBottom = item.y + NODE_HEIGHT;
      out.push(item);
    }
  }
  return out;
}

/**
 * Returns the set of node IDs and edge IDs forming the full upstream + downstream
 * routing chain passing through activeNodeId.
 */
export function computeHighlightedChain(
  activeNodeId: string | null,
  edges: TopologyEdge[],
): { nodeIds: Set<string>; edgeIds: Set<string> } {
  const nodeIds = new Set<string>();
  const edgeIds = new Set<string>();
  if (!activeNodeId) {
    return { nodeIds, edgeIds };
  }

  const parents = new Map<string, TopologyEdge[]>();
  const children = new Map<string, TopologyEdge[]>();
  for (const e of edges) {
    const cList = children.get(e.source) ?? [];
    cList.push(e);
    children.set(e.source, cList);

    const pList = parents.get(e.target) ?? [];
    pList.push(e);
    parents.set(e.target, pList);
  }

  const walk = (start: string, adj: Map<string, TopologyEdge[]>, pickNext: (e: TopologyEdge) => string) => {
    const queue = [start];
    const visited = new Set<string>([start]);
    nodeIds.add(start);
    while (queue.length > 0) {
      const curr = queue.shift()!;
      for (const edge of adj.get(curr) ?? []) {
        edgeIds.add(edge.id);
        const next = pickNext(edge);
        if (!visited.has(next)) {
          visited.add(next);
          nodeIds.add(next);
          queue.push(next);
        }
      }
    }
  };

  walk(activeNodeId, parents, (e) => e.source);
  walk(activeNodeId, children, (e) => e.target);
  return { nodeIds, edgeIds };
}
