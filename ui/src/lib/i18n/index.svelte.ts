import { messages, type MessageKey } from "./messages";

export type Locale = "en" | "es";

const STORAGE_KEY = "ui-locale";

function initialLocale(): Locale {
  try {
    const saved = localStorage.getItem(STORAGE_KEY);
    if (saved === "en" || saved === "es") return saved;
  } catch {
    // Storage can be blocked; the browser language still applies.
  }
  return typeof navigator !== "undefined" && navigator.language?.toLowerCase().startsWith("es") ? "es" : "en";
}

function applyToDocument(locale: Locale) {
  if (typeof document !== "undefined" && document.documentElement) document.documentElement.lang = locale;
}

let current = $state<Locale>(initialLocale());
applyToDocument(current);

export function getLocale(): Locale {
  return current;
}

export function setLocale(locale: Locale) {
  current = locale;
  applyToDocument(locale);
  try {
    localStorage.setItem(STORAGE_KEY, locale);
  } catch {
    // The choice still applies until the page is closed.
  }
}

/** Returns the text for key in the current language, with {name} replaced from params. */
export function t(key: MessageKey, params: Record<string, string | number> = {}): string {
  return messages[key][current].replace(/\{(\w+)\}/g, (whole, name) => String(params[name] ?? whole));
}

/** Locale for number and date formatting; undefined keeps the browser's own format. */
export function intlLocale(): string | undefined {
  return current === "es" ? "es-ES" : undefined;
}
