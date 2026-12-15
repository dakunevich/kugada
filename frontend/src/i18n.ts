import i18n from "i18next";
import { initReactI18next } from "react-i18next";
import enCommon from "@/locales/en/common.json";
import ruCommon from "@/locales/ru/common.json";

function readSavedLang(): string | null {
  try {
    if (typeof window !== "undefined" && typeof window.localStorage?.getItem === "function") {
      return window.localStorage.getItem("kugada_lang");
    }
  } catch {
    // Ignore storage restrictions (e.g. strict iframe / test runtime).
  }
  return null;
}

const savedLang = readSavedLang();

void i18n.use(initReactI18next).init({
  resources: {
    en: { translation: enCommon },
    ru: { translation: ruCommon },
  },
  lng: savedLang === "ru" ? "ru" : "en",
  fallbackLng: "en",
  interpolation: {
    escapeValue: false,
  },
});

export default i18n;
