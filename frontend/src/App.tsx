import { useQuery } from "@tanstack/react-query";
import {
  Activity,
  Cpu,
  GitBranch,
  Globe,
  Languages,
  Layers,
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
import { ResourceDetailPage } from "@/features/resources/ResourceDetailPage";
import { ResourceListPage } from "@/features/resources/ResourceListPage";
import { TopologyPage } from "@/features/topology/TopologyPage";
import { useUIStore } from "@/store/uiStore";

const RESOURCE_NAV_ITEMS = [
  { key: "nav.gatewayClasses", plural: "gatewayclasses", icon: Cpu },
  { key: "nav.gateways", plural: "gateways", icon: Layers },
  { key: "nav.httpRoutes", plural: "httproutes", icon: Globe },
  { key: "nav.grpcRoutes", plural: "grpcroutes", icon: Radio },
  { key: "nav.tlsRoutes", plural: "tlsroutes", icon: Lock },
  { key: "nav.tcpRoutes", plural: "tcproutes", icon: Network },
  { key: "nav.referenceGrants", plural: "referencegrants", icon: ShieldCheck },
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

  const discoveryQuery = useQuery({
    queryKey: ["discovery"],
    queryFn: kugadaApi.getDiscovery,
    retry: false,
  });

  // Dynamically hide resource types whose CRD is not installed in the cluster.
  const visibleResourceNav = RESOURCE_NAV_ITEMS.filter((item) => {
    const discovered = discoveryQuery.data?.resources;
    if (!discovered || discovered.length === 0) return true;
    const match = discovered.find((r) => r.plural === item.plural);
    return match ? match.available : true;
  });

  const pageTitle = (() => {
    if (location.pathname.startsWith("/topology")) return t("nav.topology");
    for (const item of RESOURCE_NAV_ITEMS) {
      if (location.pathname.startsWith(`/resources/${item.plural}`)) {
        return t(item.key);
      }
    }
    return t("nav.overview");
  })();

  const navLinkClass = ({ isActive }: { isActive: boolean }) =>
    `flex items-center gap-2.5 px-3 py-2 rounded-lg text-sm font-medium transition-colors ${
      isActive
        ? "bg-blue-500/10 text-blue-600 dark:text-sky-400"
        : "text-[var(--muted)] hover:text-[var(--text)] hover:bg-slate-100 dark:hover:bg-slate-800/60"
    }`;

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

        <nav data-testid="sidebar-nav" className="mt-4 flex flex-col gap-1 flex-1 overflow-y-auto">
          <NavLink to="/overview" className={navLinkClass}>
            <Activity className="w-4 h-4 shrink-0" />
            <span>{t("nav.overview")}</span>
          </NavLink>
          <NavLink to="/topology" className={navLinkClass}>
            <GitBranch className="w-4 h-4 shrink-0" />
            <span>{t("nav.topology")}</span>
          </NavLink>

          <div className="my-2 border-t border-[var(--border)]" />

          {visibleResourceNav.map(({ key, plural, icon: Icon }) => (
            <NavLink key={plural} to={`/resources/${plural}`} className={navLinkClass}>
              <Icon className="w-4 h-4 shrink-0" />
              <span>{t(key)}</span>
            </NavLink>
          ))}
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
          <Route path="/resources/:kind" element={<ResourceListPage />} />
          <Route path="/resources/:kind/:name" element={<ResourceDetailPage />} />
          <Route path="/resources/:kind/:namespace/:name" element={<ResourceDetailPage />} />
          <Route path="*" element={<Navigate to="/overview" replace />} />
        </Routes>
      </div>
    </div>
  );
}
