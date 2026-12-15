import { useTranslation } from "react-i18next";
import type { KindHealthSummary } from "@/api/client";

interface HealthDonutCardProps {
  item: KindHealthSummary;
}

export function HealthDonutCard({ item }: HealthDonutCardProps) {
  const { t } = useTranslation();
  const radius = 26;
  const circumference = 2 * Math.PI * radius;

  const total = item.total;
  const healthyPct = total > 0 ? Math.round((item.healthy / total) * 100) : 100;

  const healthyLen = total > 0 ? (item.healthy / total) * circumference : circumference;
  const warningLen = total > 0 ? (item.warning / total) * circumference : 0;
  const errorLen = total > 0 ? (item.error / total) * circumference : 0;

  return (
    <div
      data-testid={`health-card-${item.kind}`}
      className="rounded-xl border border-[var(--border)] bg-[var(--surface)] p-4 flex items-center gap-4"
    >
      <div className="relative w-16 h-16 shrink-0">
        <svg viewBox="0 0 64 64" className="w-16 h-16 -rotate-90">
          <circle
            cx="32"
            cy="32"
            r={radius}
            fill="none"
            stroke="currentColor"
            strokeWidth="6"
            className="text-slate-200 dark:text-slate-800"
          />
          {total > 0 && healthyLen > 0 && (
            <circle
              cx="32"
              cy="32"
              r={radius}
              fill="none"
              stroke="#10b981"
              strokeWidth="6"
              strokeDasharray={`${healthyLen} ${circumference}`}
              strokeDashoffset={0}
            />
          )}
          {warningLen > 0 && (
            <circle
              cx="32"
              cy="32"
              r={radius}
              fill="none"
              stroke="#f59e0b"
              strokeWidth="6"
              strokeDasharray={`${warningLen} ${circumference}`}
              strokeDashoffset={-healthyLen}
            />
          )}
          {errorLen > 0 && (
            <circle
              cx="32"
              cy="32"
              r={radius}
              fill="none"
              stroke="#f43f5e"
              strokeWidth="6"
              strokeDasharray={`${errorLen} ${circumference}`}
              strokeDashoffset={-(healthyLen + warningLen)}
            />
          )}
        </svg>
        <div className="absolute inset-0 flex items-center justify-center text-xs font-bold">
          {total > 0 ? `${healthyPct}%` : "0"}
        </div>
      </div>

      <div className="min-w-0 flex-1">
        <div className="flex items-baseline justify-between gap-2">
          <h3 className="text-xs font-semibold truncate">{item.kind}</h3>
          <span className="text-sm font-bold">{item.total}</span>
        </div>
        <div className="mt-2 grid grid-cols-3 gap-1 text-[11px]">
          <div>
            <div className="text-[var(--muted)]">{t("overview.healthy")}</div>
            <div className="font-semibold text-emerald-600 dark:text-emerald-400">{item.healthy}</div>
          </div>
          <div>
            <div className="text-[var(--muted)]">{t("overview.warning")}</div>
            <div className="font-semibold text-amber-600 dark:text-amber-400">{item.warning}</div>
          </div>
          <div>
            <div className="text-[var(--muted)]">{t("overview.errorLabel")}</div>
            <div className="font-semibold text-rose-600 dark:text-rose-400">{item.error}</div>
          </div>
        </div>
      </div>
    </div>
  );
}
