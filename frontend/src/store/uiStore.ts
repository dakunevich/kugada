import { create } from "zustand";
import i18n from "@/i18n";

export type ThemeMode = "light" | "dark";
export type LanguageCode = "en" | "ru";

interface UIState {
  theme: ThemeMode;
  language: LanguageCode;
  setTheme: (theme: ThemeMode) => void;
  toggleTheme: () => void;
  setLanguage: (lang: LanguageCode) => void;
}

function safeGetStorage(key: string): string | null {
  try {
    if (typeof window !== "undefined" && typeof window.localStorage?.getItem === "function") {
      return window.localStorage.getItem(key);
    }
  } catch {
    // Ignore storage restrictions.
  }
  return null;
}

function safeSetStorage(key: string, value: string): void {
  try {
    if (typeof window !== "undefined" && typeof window.localStorage?.setItem === "function") {
      window.localStorage.setItem(key, value);
    }
  } catch {
    // Ignore storage restrictions.
  }
}

function getInitialTheme(): ThemeMode {
  if (typeof window === "undefined") return "dark";
  const saved = safeGetStorage("kugada_theme");
  if (saved === "light" || saved === "dark") return saved;
  return window.matchMedia?.("(prefers-color-scheme: dark)").matches ? "dark" : "light";
}

function applyThemeClass(theme: ThemeMode) {
  if (typeof document === "undefined") return;
  document.documentElement.classList.toggle("dark", theme === "dark");
  safeSetStorage("kugada_theme", theme);
}

const initialTheme = getInitialTheme();
applyThemeClass(initialTheme);

export const useUIStore = create<UIState>((set, get) => ({
  theme: initialTheme,
  language: i18n.language === "ru" ? "ru" : "en",
  setTheme: (theme) => {
    applyThemeClass(theme);
    set({ theme });
  },
  toggleTheme: () => {
    const next: ThemeMode = get().theme === "dark" ? "light" : "dark";
    applyThemeClass(next);
    set({ theme: next });
  },
  setLanguage: (lang) => {
    void i18n.changeLanguage(lang);
    safeSetStorage("kugada_lang", lang);
    set({ language: lang });
  },
}));
