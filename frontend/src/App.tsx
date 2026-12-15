import { useQuery } from "@tanstack/react-query";
import {
  Activity,
  GitBranch,
  Globe,
  Languages,
  Lock,
  Moon,
  Network,
  Radio,
  ShieldCheck,
  Sun,
} from "lucide-react";
import { useTranslation } from "react-i18next";
import { NavLink, Navigate, Route, Routes, useLocation } from "react-router-dom";
import { kugadaApi } from "@/api/client";
import { useLiveStream } from "@/api/useLiveStream";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { OverviewPage } from "@/features/overview/OverviewPage";
import { TopologyPage } from "@/features/topology/TopologyPage";
import { useUIStore } from "@/store/uiStore";

const NAV_ITEMS = [
  { key: "nav.overview", to: "/overview", icon: Activity, enabled: true },
  { key: "nav.topology", to: "/topology", icon: GitBranch, enabled: true },
  { key: "nav.httpRoutes", to: "/resources/httproutes", icon: Globe, enabled: false },
  { key: "nav.grpcRoutes", to: "/resources/grpcroutes", icon: Radio, enabled: false },
  { key: "nav.tlsRoutes", to: "/resources/tlsroutes", icon: Lock, enabled: false },
  { key: "nav.tcpRoutes", to: "/resources/tcproutes", icon: Network, enabled: false },
  { key: "nav.referenceGrants", to: "/resources/referencegrants", icon: ShieldCheck, enabled: false },
] as const;

export function App() {
  const { t } = useTranslation();
  const location = useLocation();
  const { theme, language, toggleTheme, setLanguage } = useUIStore();
  const sseStatus = useLiveStream();

  const healthQuery = useQuery({
    queryKey: ["healthz"],
    queryFn: kugadaApi.getHealthz,
    retry: false,
  });

  const pageTitle = location.pathname.startsWith("/topology")
    ? t("nav.topology")
    : t("nav.overview");

  return (
    <div className="h-screen flex bg-[var(--bg)] text-[var(--text)] overflow-hidden">
      <aside className="w-60 shrink-0 border-r border-[var(--border)] bg-[var(--surface)] flex flex-col p-4">
        <div className="flex items-center gap-3 pb-4 border-b border-[var(--border)]">
          <img src="./kugada-logo.svg" alt="Kugada" className="w-9 h-9 rounded-lg" />
          <div className="min-w-0">
            <div className="font-bold text-base tracking-tight">{t("app.name")}</div>
            <div className="text-[11px] text-[var(--muted)] truncate">{t("app.subtitle")}</div>
          </div>
        </div>

        <nav className="mt-4 flex flex-col gap-1 flex-1">
          {NAV_ITEMS.map(({ key, to, icon: Icon, enabled }) =>
            enabled ? (
              <NavLink
                key={key}
                to={to}
                className={({ isActive }) =>
                  `flex items-center gap-2.5 px-3 py-2 rounded-lg text-sm font-medium transition-colors ${
                    isActive
                      ? "bg-blue-500/10 text-blue-600 dark:text-sky-400"
                      : "text-[var(--muted)] hover:text-[var(--text)] hover:bg-slate-100 dark:hover:bg-slate-800/60"
                  }`
                }
              >
                <Icon className="w-4 h-4 shrink-0" />
                <span>{t(key)}</span>
              </NavLink>
            ) : (
              <span
                key={key}
                className="flex items-center gap-2.5 px-3 py-2 rounded-lg text-sm font-medium text-[var(--muted)]/50 cursor-not-allowed"
              >
                <Icon className="w-4 h-4 shrink-0" />
                <span>{t(key)}</span>
              </span>
            ),
          )}
        </nav>

        <div className="pt-3 border-t border-[var(--border)] flex items-center justify-between">
          <Badge variant="neutral">{t("app.readOnlyBadge")}</Badge>
          <span className="text-[11px] text-[var(--muted)]">
            {healthQuery.data?.version ?? "v0.1.0"}
          </span>
        </div>
      </aside>

      <div className="flex-1 flex flex-col min-w-0">
        <header className="h-14 shrink-0 border-b border-[var(--border)] bg-[var(--surface)] px-6 flex items-center justify-between">
          <div className="flex items-center gap-3">
            <h1 className="text-sm font-semibold">{pageTitle}</h1>
            <Badge
              variant={
                sseStatus === "connected"
                  ? "healthy"
                  : sseStatus === "reconnecting"
                    ? "warning"
                    : "neutral"
              }
            >
              {sseStatus === "connected"
                ? t("header.sseConnected")
                : sseStatus === "reconnecting"
                  ? t("header.sseReconnecting")
                  : t("header.sseDisconnected")}
            </Badge>
          </div>
          <div className="flex items-center gap-2">
            <Button
              type="button"
              aria-label={t("header.language")}
              onClick={() => setLanguage(language === "en" ? "ru" : "en")}
            >
              <Languages className="w-3.5 h-3.5" />
              <span>{language.toUpperCase()}</span>
            </Button>
            <Button type="button" onClick={toggleTheme}>
              {theme === "dark" ? <Sun className="w-3.5 h-3.5" /> : <Moon className="w-3.5 h-3.5" />}
              <span>{theme === "dark" ? t("header.themeLight") : t("header.themeDark")}</span>
            </Button>
          </div>
        </header>

        <Routes>
          <Route path="/" element={<Navigate to="/overview" replace />} />
          <Route path="/overview" element={<OverviewPage />} />
          <Route path="/topology" element={<TopologyPage />} />
          <Route path="*" element={<Navigate to="/overview" replace />} />
        </Routes>
      </div>
    </div>
  );
}
