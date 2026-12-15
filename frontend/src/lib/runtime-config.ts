interface KugadaRuntimeConfig {
  basePath?: string;
}

declare global {
  interface Window {
    __KUGADA_CONFIG__?: KugadaRuntimeConfig;
  }
}

export function getBasePath(): string {
  const raw = window.__KUGADA_CONFIG__?.basePath ?? "";
  if (!raw || raw === "/") {
    return "";
  }
  return raw.endsWith("/") ? raw.slice(0, -1) : raw;
}

export function apiUrl(path: string): string {
  const normalized = path.startsWith("/") ? path : `/${path}`;
  return `${getBasePath()}/api/v1${normalized}`;
}
