import { useQuery } from "@tanstack/react-query";
import { Layers, Server, ShieldCheck } from "lucide-react";
import { useTranslation } from "react-i18next";
import { Link } from "react-router-dom";
import { kugadaApi } from "@/api/client";
import { Badge } from "@/components/ui/badge";
import { HealthDonutCard } from "@/features/overview/HealthDonutCard";
import { NeedsAttentionPanel } from "@/features/overview/NeedsAttentionPanel";
import { cn } from "@/lib/utils";

export function OverviewPage() {
  const { t } = useTranslation();

  const discoveryQuery = useQuery({
    queryKey: ["discovery"],
    queryFn: kugadaApi.getDiscovery,
  });

  const overviewQuery = useQuery({
    queryKey: ["overview"],
    queryFn: kugadaApi.getOverview,
  });

  const diagnosticsQuery = useQuery({
    queryKey: ["diagnostics"],
    queryFn: () => kugadaApi.getDiagnostics(),
  });

  const isLoading = discoveryQuery.isLoading || overviewQuery.isLoading || diagnosticsQuery.isLoading;
  const isError = overviewQuery.isError && diagnosticsQuery.isError;

  if (isLoading) {
    return (
      <div className="flex-1 flex items-center justify-center text-sm text-[var(--muted)]">
        {t("overview.loading")}
      </div>
    );
  }

  if (isError) {
    return (
      <div className="flex-1 flex items-center justify-center">
        <Badge variant="error">{t("overview.error")}</Badge>
      </div>
    );
  }

  const discovery = discoveryQuery.data;
  const overview = overviewQuery.data;
  const issues = diagnosticsQuery.data?.issues ?? [];

  return (
    <main className="flex-1 overflow-y-auto p-6 space-y-6">
      {/* Cluster & Gateway API Info Strip */}
      {discovery && (
        <section className="rounded-xl border border-[var(--border)] bg-[var(--surface)] px-5 py-3.5 flex flex-wrap items-center justify-between gap-4 text-xs">
          <div className="flex flex-wrap items-center gap-4">
            <div className="flex items-center gap-2">
              <Layers className="w-4 h-4 text-blue-500 dark:text-sky-400" />
              <span className="text-[var(--muted)]">{t("overview.gatewayApiBundle")}:</span>
              <span className="font-mono font-semibold">
                {discovery.bundleVersion || (discovery.gatewayApiInstalled ? "installed" : "—")}
              </span>
              {discovery.channel && <Badge variant="neutral">{discovery.channel}</Badge>}
            </div>

            <div className="flex items-center gap-2">
              <ShieldCheck className="w-4 h-4 text-emerald-500" />
              <span className="text-[var(--muted)]">{t("overview.rbacScope")}:</span>
              <span className="font-medium">
                {discovery.rbacScope === "namespaced"
                  ? `${t("overview.scopeNamespaced")} (${discovery.watchNamespaces.join(", ") || "restricted"})`
                  : t("overview.scopeCluster")}
              </span>
            </div>
          </div>

          <div className="flex flex-wrap items-center gap-1.5">
            {discovery.resources
              .filter((r) => r.available)
              .map((r) => (
                <Badge key={r.plural} variant="neutral">
                  {r.kind} {r.version}
                </Badge>
              ))}
          </div>
        </section>
      )}

      {/* Row 1: Traefik v3.4-inspired Gateway Listeners (Entrypoints) */}
      <section className="space-y-3">
        <h2 className="text-xs font-semibold uppercase tracking-wider text-[var(--muted)]">
          {t("overview.entrypointsTitle")}
        </h2>

        {!overview || overview.listeners.length === 0 ? (
          <div className="rounded-xl border border-dashed border-[var(--border)] p-6 text-xs text-[var(--muted)] text-center">
            {t("overview.noListeners")}
          </div>
        ) : (
          <div className="grid grid-cols-1 sm:grid-cols-2 lg:grid-cols-4 gap-3.5">
            {overview.listeners.map((l) => {
              const gwKey = `${l.gatewayNamespace}/${l.gatewayName}`;
              return (
                <Link
                  key={`${gwKey}/${l.name}`}
                  to={`/topology?gateway=${encodeURIComponent(gwKey)}`}
                  data-testid={`listener-card-${l.gatewayName}-${l.name}`}
                  className={cn(
                    "rounded-xl border bg-[var(--surface)] p-4 flex flex-col gap-2 hover:border-blue-500/60 transition-colors",
                    l.status === "error"
                      ? "border-rose-500/70"
                      : l.status === "warning"
                        ? "border-amber-500/70"
                        : "border-[var(--border)]",
                  )}
                >
                  <div className="flex items-baseline justify-between">
                    <div className="flex items-center gap-2">
                      <Server className="w-4 h-4 text-blue-500 dark:text-sky-400" />
                      <span className="text-2xl font-bold font-mono tracking-tight">:{l.port}</span>
                    </div>
                    <Badge
                      variant={
                        l.status === "healthy"
                          ? "healthy"
                          : l.status === "error"
                            ? "error"
                            : "neutral"
                      }
                    >
                      {l.protocol}
                    </Badge>
                  </div>

                  <div className="text-xs font-semibold truncate">
                    {l.name}{" "}
                    <span className="font-normal text-[var(--muted)]">({gwKey})</span>
                  </div>

                  {(l.hostname || (l.addresses && l.addresses.length > 0)) && (
                    <div className="text-[11px] font-mono text-[var(--muted)] truncate">
                      {[l.hostname, l.addresses?.[0]].filter(Boolean).join(" • ")}
                    </div>
                  )}

                  <div className="mt-auto pt-2 border-t border-[var(--border)] flex flex-wrap items-center justify-between gap-1.5">
                    <span className="text-[11px] font-medium text-[var(--muted)]">
                      {t("overview.attachedRoutes", { count: l.attachedRoutes })}
                    </span>
                    <div className="flex items-center gap-1">
                      {l.conditions.slice(0, 3).map((c) => {
                        const bad =
                          (c.type === "Conflicted" && c.status === "True") ||
                          (c.type !== "Conflicted" && c.status !== "True");
                        const short =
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
                              "px-1.5 py-0.5 rounded text-[10px] font-semibold",
                              bad
                                ? "bg-rose-500/15 text-rose-600 dark:text-rose-400"
                                : "bg-emerald-500/15 text-emerald-700 dark:text-emerald-400",
                            )}
                          >
                            {short} {bad ? "✗" : "✓"}
                          </span>
                        );
                      })}
                    </div>
                  </div>
                </Link>
              );
            })}
          </div>
        )}
      </section>

      {/* Row 2: Resource Health Summary Cards (Donuts) */}
      {overview && overview.kinds.length > 0 && (
        <section className="space-y-3">
          <h2 className="text-xs font-semibold uppercase tracking-wider text-[var(--muted)]">
            {t("overview.healthTitle")}
          </h2>
          <div className="grid grid-cols-1 sm:grid-cols-2 lg:grid-cols-4 gap-3.5">
            {overview.kinds.map((item) => (
              <HealthDonutCard key={item.kind} item={item} />
            ))}
          </div>
        </section>
      )}

      {/* Row 3: Needs Attention Diagnostic Panel */}
      <NeedsAttentionPanel issues={issues} />
    </main>
  );
}
