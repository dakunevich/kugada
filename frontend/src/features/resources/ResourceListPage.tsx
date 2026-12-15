import { useMemo, useState } from "react";
import { useQuery } from "@tanstack/react-query";
import {
  flexRender,
  getCoreRowModel,
  getSortedRowModel,
  useReactTable,
  type ColumnDef,
  type SortingState,
} from "@tanstack/react-table";
import { ArrowUpDown, Search } from "lucide-react";
import { useTranslation } from "react-i18next";
import { useNavigate, useParams } from "react-router-dom";
import { kugadaApi, type ResourceListItem } from "@/api/client";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";

type StatusFilter = "all" | "healthy" | "warning" | "error";

const CLUSTER_SCOPED_PLURALS = new Set(["gatewayclasses", "namespaces"]);

function statusVariant(status: ResourceListItem["status"]) {
  if (status === "healthy") return "healthy" as const;
  if (status === "warning") return "warning" as const;
  if (status === "error") return "error" as const;
  return "neutral" as const;
}

function formatAge(iso: string): string {
  if (!iso || iso.startsWith("0001-")) return "—";
  const diffSec = Math.max(0, Math.floor((Date.now() - new Date(iso).getTime()) / 1000));
  if (diffSec < 60) return `${diffSec}s`;
  if (diffSec < 3600) return `${Math.floor(diffSec / 60)}m`;
  if (diffSec < 86400) return `${Math.floor(diffSec / 3600)}h`;
  return `${Math.floor(diffSec / 86400)}d`;
}

function stringList(val: unknown): string[] {
  return Array.isArray(val) ? val.filter((v): v is string => typeof v === "string") : [];
}

export function ResourceListPage() {
  const { t } = useTranslation();
  const navigate = useNavigate();
  const { kind = "httproutes" } = useParams<{ kind: string }>();
  const plural = kind.toLowerCase();
  const isClusterScoped = CLUSTER_SCOPED_PLURALS.has(plural);

  const [statusFilter, setStatusFilter] = useState<StatusFilter>("all");
  const [namespaceFilter, setNamespaceFilter] = useState("");
  const [search, setSearch] = useState("");
  const [sorting, setSorting] = useState<SortingState>([{ id: "name", desc: false }]);

  const query = useQuery({
    queryKey: ["resources", plural],
    queryFn: () => kugadaApi.listResources(plural),
  });

  const allItems = query.data?.items ?? [];

  const namespaces = useMemo(() => {
    const set = new Set<string>();
    for (const item of allItems) {
      if (item.namespace) set.add(item.namespace);
    }
    return Array.from(set).sort();
  }, [allItems]);

  const filteredItems = useMemo(() => {
    const q = search.trim().toLowerCase();
    return allItems.filter((item) => {
      if (statusFilter !== "all" && item.status !== statusFilter) return false;
      if (!isClusterScoped && namespaceFilter && item.namespace !== namespaceFilter) return false;
      if (q) {
        const haystack = [
          item.name,
          item.namespace ?? "",
          JSON.stringify(item.summary ?? {}),
        ]
          .join(" ")
          .toLowerCase();
        if (!haystack.includes(q)) return false;
      }
      return true;
    });
  }, [allItems, statusFilter, namespaceFilter, isClusterScoped, search]);

  const columns = useMemo<ColumnDef<ResourceListItem>[]>(
    () => [
      {
        accessorKey: "status",
        header: () => t("resources.colStatus"),
        cell: ({ row }) => (
          <Badge variant={statusVariant(row.original.status)}>{row.original.status}</Badge>
        ),
      },
      {
        id: "name",
        accessorFn: (row) => (row.namespace ? `${row.namespace}/${row.name}` : row.name),
        header: ({ column }) => (
          <button
            type="button"
            onClick={() => column.toggleSorting(column.getIsSorted() === "asc")}
            className="inline-flex items-center gap-1 cursor-pointer hover:text-[var(--text)]"
          >
            <span>{t("resources.colName")}</span>
            <ArrowUpDown className="w-3 h-3" />
          </button>
        ),
        cell: ({ row }) => (
          <div className="font-mono text-xs font-semibold">
            {row.original.namespace && (
              <span className="text-[var(--muted)] font-normal">{row.original.namespace}/</span>
            )}
            {row.original.name}
          </div>
        ),
      },
      {
        id: "details",
        header: () => t("resources.colDetails"),
        cell: ({ row }) => {
          const s = row.original.summary ?? {};
          const hostnames = stringList(s.hostnames);
          const parents = stringList(s.parentRefs);
          const addrs = stringList(s.addresses);
          if (typeof s.controllerName === "string") {
            return <span className="font-mono text-xs text-[var(--muted)]">{s.controllerName}</span>;
          }
          if (typeof s.gatewayClassName === "string") {
            return (
              <div className="text-xs space-y-0.5">
                <div className="font-mono">class: {s.gatewayClassName}</div>
                {addrs.length > 0 && <div className="text-[var(--muted)]">{addrs.join(", ")}</div>}
              </div>
            );
          }
          if (typeof s.fromCount === "number" || typeof s.toCount === "number") {
            return (
              <span className="text-xs text-[var(--muted)]">
                from: {String(s.fromCount ?? 0)} → to: {String(s.toCount ?? 0)}
              </span>
            );
          }
          return (
            <div className="text-xs space-y-0.5">
              {hostnames.length > 0 && (
                <div className="font-mono truncate max-w-xs">{hostnames.join(", ")}</div>
              )}
              {parents.length > 0 && (
                <div className="text-[11px] text-[var(--muted)] truncate max-w-xs">
                  GW: {parents.join(", ")}
                </div>
              )}
            </div>
          );
        },
      },
      {
        id: "backends",
        header: () => t("resources.colBackends"),
        cell: ({ row }) => {
          const s = row.original.summary ?? {};
          const backends = stringList(s.backends);
          if (backends.length > 0) {
            return (
              <div className="flex flex-wrap gap-1">
                {backends.slice(0, 3).map((b) => (
                  <span key={b} className="font-mono text-[11px] px-1.5 py-0.5 rounded bg-slate-500/10">
                    {b}
                  </span>
                ))}
                {backends.length > 3 && (
                  <span className="text-[11px] text-[var(--muted)]">+{backends.length - 3}</span>
                )}
              </div>
            );
          }
          if (typeof s.listenerCount === "number") {
            return <span className="text-xs">{s.listenerCount} listeners</span>;
          }
          return <span className="text-xs text-[var(--muted)]">—</span>;
        },
      },
      {
        accessorKey: "issueCount",
        header: () => t("resources.colIssues"),
        cell: ({ row }) => {
          const cnt = row.original.issueCount ?? 0;
          return cnt > 0 ? (
            <Badge variant="error">{cnt}</Badge>
          ) : (
            <span className="text-xs text-[var(--muted)]">0</span>
          );
        },
      },
      {
        accessorKey: "creationTimestamp",
        header: () => t("resources.colAge"),
        cell: ({ row }) => (
          <span className="text-xs font-mono text-[var(--muted)]">
            {formatAge(row.original.creationTimestamp)}
          </span>
        ),
      },
    ],
    [t],
  );

  const table = useReactTable({
    data: filteredItems,
    columns,
    state: { sorting },
    onSortingChange: setSorting,
    getCoreRowModel: getCoreRowModel(),
    getSortedRowModel: getSortedRowModel(),
  });

  const openDetail = (item: ResourceListItem) => {
    if (item.namespace) {
      navigate(`/resources/${plural}/${encodeURIComponent(item.namespace)}/${encodeURIComponent(item.name)}`);
    } else {
      navigate(`/resources/${plural}/${encodeURIComponent(item.name)}`);
    }
  };

  return (
    <main className="flex-1 overflow-y-auto p-6 space-y-4">
      <div className="flex flex-wrap items-center gap-2">
        <div className="relative flex-1 min-w-[220px] max-w-sm">
          <Search className="w-3.5 h-3.5 text-[var(--muted)] absolute left-2.5 top-1/2 -translate-y-1/2" />
          <input
            type="text"
            value={search}
            onChange={(e) => setSearch(e.target.value)}
            placeholder={t("resources.searchPlaceholder")}
            aria-label={t("resources.searchPlaceholder")}
            className="w-full h-8 pl-8 pr-2.5 rounded-md border border-[var(--border)] bg-[var(--surface)] text-xs text-[var(--text)] placeholder:text-[var(--muted)] focus:outline-none focus:ring-1 focus:ring-blue-500"
          />
        </div>

        {!isClusterScoped && (
          <select
            aria-label={t("topology.allNamespaces")}
            value={namespaceFilter}
            onChange={(e) => setNamespaceFilter(e.target.value)}
            className="h-8 px-2.5 rounded-md border border-[var(--border)] bg-[var(--surface)] text-xs text-[var(--text)]"
          >
            <option value="">{t("topology.allNamespaces")}</option>
            {namespaces.map((ns) => (
              <option key={ns} value={ns}>
                {ns}
              </option>
            ))}
          </select>
        )}

        <div className="flex items-center gap-1">
          {(
            [
              ["all", t("resources.allStatuses")],
              ["healthy", t("resources.statusHealthy")],
              ["warning", t("resources.statusWarning")],
              ["error", t("resources.statusError")],
            ] as const
          ).map(([key, label]) => (
            <Button
              key={key}
              type="button"
              size="sm"
              variant={statusFilter === key ? "default" : "outline"}
              onClick={() => setStatusFilter(key)}
            >
              {label}
            </Button>
          ))}
        </div>
      </div>

      {query.isLoading ? (
        <div className="p-8 text-center text-sm text-[var(--muted)]">{t("resources.loading")}</div>
      ) : query.isError ? (
        <div className="p-8 text-center">
          <Badge variant="error">{t("resources.error")}</Badge>
        </div>
      ) : (
        <div className="rounded-xl border border-[var(--border)] bg-[var(--surface)] overflow-x-auto">
          <table className="w-full text-left border-collapse">
            <thead>
              {table.getHeaderGroups().map((hg) => (
                <tr key={hg.id} className="border-b border-[var(--border)] text-[11px] uppercase tracking-wider text-[var(--muted)]">
                  {hg.headers.map((header) => (
                    <th key={header.id} className="px-4 py-3 font-semibold">
                      {header.isPlaceholder
                        ? null
                        : flexRender(header.column.columnDef.header, header.getContext())}
                    </th>
                  ))}
                </tr>
              ))}
            </thead>
            <tbody className="divide-y divide-[var(--border)]">
              {table.getRowModel().rows.length === 0 ? (
                <tr>
                  <td colSpan={columns.length} className="px-4 py-8 text-center text-xs text-[var(--muted)]">
                    {t("resources.empty")}
                  </td>
                </tr>
              ) : (
                table.getRowModel().rows.map((row) => (
                  <tr
                    key={row.id}
                    data-testid={`resource-row-${row.original.name}`}
                    onClick={() => openDetail(row.original)}
                    className="hover:bg-slate-50 dark:hover:bg-slate-800/40 cursor-pointer transition-colors"
                  >
                    {row.getVisibleCells().map((cell) => (
                      <td key={cell.id} className="px-4 py-3 align-middle">
                        {flexRender(cell.column.columnDef.cell, cell.getContext())}
                      </td>
                    ))}
                  </tr>
                ))
              )}
            </tbody>
          </table>
        </div>
      )}
    </main>
  );
}
