import { useState } from "react";
import { AlertCircle, AlertTriangle, Check, CheckCircle2, Code2, Copy, GitBranch, Info } from "lucide-react";
import { useTranslation } from "react-i18next";
import { Link } from "react-router-dom";
import type { DiagnosticIssue } from "@/api/client";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";

interface NeedsAttentionPanelProps {
  issues: DiagnosticIssue[];
}

type SeverityFilter = "all" | "error" | "warning" | "info";

function topologyLinkForIssue(issue: DiagnosticIssue): string {
  const { kind, namespace, name } = issue.resource;
  if (kind === "GatewayClass") {
    return `/topology?selected=${encodeURIComponent(`GatewayClass/${name}`)}`;
  }
  if (kind === "Gateway" && namespace) {
    return `/topology?selected=${encodeURIComponent(`Gateway/${namespace}/${name}`)}`;
  }
  if (["HTTPRoute", "GRPCRoute", "TLSRoute", "TCPRoute"].includes(kind) && namespace) {
    return `/topology?selected=${encodeURIComponent(`${kind}/${namespace}/${name}`)}`;
  }
  return `/topology?onlyProblems=true&search=${encodeURIComponent(name)}`;
}

export function NeedsAttentionPanel({ issues }: NeedsAttentionPanelProps) {
  const { t } = useTranslation();
  const [filter, setFilter] = useState<SeverityFilter>("all");
  const [copiedId, setCopiedId] = useState<string | null>(null);
  const [expandedYamlId, setExpandedYamlId] = useState<string | null>(null);

  const counts = {
    all: issues.length,
    error: issues.filter((i) => i.severity === "error").length,
    warning: issues.filter((i) => i.severity === "warning").length,
    info: issues.filter((i) => i.severity === "info").length,
  };

  const filtered = filter === "all" ? issues : issues.filter((i) => i.severity === filter);

  const copyYaml = async (issue: DiagnosticIssue) => {
    const snippet = issue.suggestedAction?.yamlSnippet;
    if (!snippet) return;
    try {
      await navigator.clipboard.writeText(snippet);
      setCopiedId(issue.id);
      setTimeout(() => setCopiedId((prev) => (prev === issue.id ? null : prev)), 2000);
    } catch {
      // Fallback: open inline YAML preview if clipboard API is unavailable.
      setExpandedYamlId(issue.id);
    }
  };

  const severityIcon = (sev: DiagnosticIssue["severity"]) => {
    if (sev === "error") return <AlertCircle className="w-4 h-4 text-rose-500 shrink-0 mt-0.5" />;
    if (sev === "warning") return <AlertTriangle className="w-4 h-4 text-amber-500 shrink-0 mt-0.5" />;
    return <Info className="w-4 h-4 text-sky-500 shrink-0 mt-0.5" />;
  };

  return (
    <section
      data-testid="needs-attention-panel"
      className="rounded-xl border border-[var(--border)] bg-[var(--surface)] overflow-hidden"
    >
      <div className="px-5 py-3.5 border-b border-[var(--border)] flex flex-wrap items-center justify-between gap-3">
        <h2 className="text-sm font-semibold">{t("overview.needsAttention")}</h2>
        <div className="flex items-center gap-1.5">
          {(
            [
              ["all", t("overview.filterAll"), counts.all],
              ["error", t("overview.filterError"), counts.error],
              ["warning", t("overview.filterWarning"), counts.warning],
              ["info", t("overview.filterInfo"), counts.info],
            ] as const
          ).map(([key, label, count]) => (
            <Button
              key={key}
              type="button"
              size="sm"
              variant={filter === key ? "default" : "outline"}
              onClick={() => setFilter(key)}
            >
              <span>{label}</span>
              <span className="opacity-80">({count})</span>
            </Button>
          ))}
        </div>
      </div>

      {filtered.length === 0 ? (
        <div className="p-8 flex items-center justify-center gap-2 text-sm text-emerald-600 dark:text-emerald-400">
          <CheckCircle2 className="w-4 h-4" />
          <span>{t("overview.allClear")}</span>
        </div>
      ) : (
        <div className="divide-y divide-[var(--border)]">
          {filtered.map((issue) => {
            const localizedTitle = t(`diagnostics.${issue.code}`, {
              ...(issue.params ?? {}),
              defaultValue: issue.title,
            });
            const hasYaml = Boolean(issue.suggestedAction?.yamlSnippet);
            const isCopied = copiedId === issue.id;
            const isYamlOpen = expandedYamlId === issue.id;

            return (
              <div
                key={issue.id}
                data-testid={`issue-row-${issue.code}`}
                className="p-4 flex flex-col gap-2.5"
              >
                <div className="flex flex-wrap items-start justify-between gap-3">
                  <div className="flex items-start gap-2.5 min-w-0 flex-1">
                    {severityIcon(issue.severity)}
                    <div className="min-w-0 space-y-1">
                      <div className="flex flex-wrap items-center gap-2">
                        <span className="text-sm font-semibold">{localizedTitle}</span>
                        <Badge
                          variant={
                            issue.severity === "error"
                              ? "error"
                              : issue.severity === "warning"
                                ? "warning"
                                : "neutral"
                          }
                        >
                          {issue.code}
                        </Badge>
                        <span className="font-mono text-xs text-[var(--muted)]">
                          {issue.resource.kind}/
                          {issue.resource.namespace ? `${issue.resource.namespace}/` : ""}
                          {issue.resource.name}
                        </span>
                      </div>

                      <p className="text-xs text-[var(--muted)]">{issue.hint}</p>

                      {issue.controllerMessage && (
                        <div className="text-[11px] font-mono px-2.5 py-1.5 rounded bg-slate-100 dark:bg-slate-900 text-[var(--muted)]">
                          <span className="font-semibold text-[var(--text)]">
                            {t("overview.controllerMessage")}:
                          </span>{" "}
                          {issue.controllerMessage}
                        </div>
                      )}
                    </div>
                  </div>

                  <div className="flex items-center gap-1.5 shrink-0">
                    {hasYaml && (
                      <>
                        <Button type="button" size="sm" onClick={() => void copyYaml(issue)}>
                          {isCopied ? <Check className="w-3.5 h-3.5 text-emerald-500" /> : <Copy className="w-3.5 h-3.5" />}
                          <span>{isCopied ? t("overview.copied") : t("overview.copyYaml")}</span>
                        </Button>
                        <Button
                          type="button"
                          size="sm"
                          variant="ghost"
                          onClick={() => setExpandedYamlId(isYamlOpen ? null : issue.id)}
                        >
                          <Code2 className="w-3.5 h-3.5" />
                          <span>{t("overview.previewYaml")}</span>
                        </Button>
                      </>
                    )}
                    <Link
                      to={topologyLinkForIssue(issue)}
                      className="inline-flex items-center gap-1.5 h-8 px-2.5 rounded-md border border-[var(--border)] bg-[var(--surface)] text-xs font-medium hover:bg-slate-100 dark:hover:bg-slate-800"
                    >
                      <GitBranch className="w-3.5 h-3.5" />
                      <span>{t("overview.openTopology")}</span>
                    </Link>
                  </div>
                </div>

                {hasYaml && isYamlOpen && (
                  <pre className="text-[11px] font-mono p-3 rounded-lg border border-[var(--border)] bg-slate-950 text-slate-100 overflow-x-auto">
                    {issue.suggestedAction?.yamlSnippet}
                  </pre>
                )}
              </div>
            );
          })}
        </div>
      )}
    </section>
  );
}
