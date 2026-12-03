// Supported locale and default. The 2026-11-25 English-only conversion narrowed
// the UI to a single locale; the retired multi-language machinery (catalogs,
// switcher, locale store) has been dismantled.
export const LOCALES = ["en"] as const;
export type Locale = (typeof LOCALES)[number];

// The display language is always English.
export const DEFAULT_LOCALE: Locale = "en";

// The locale cookie/storage keys are vestigial (nothing reads them now that
// there is a single locale); kept only so stale values in existing browsers
// are harmlessly ignored rather than causing a lookup miss.
export const LOCALE_COOKIE = "artex_locale";
export const LOCALE_STORAGE_KEY = "artex_locale";

// Guard that narrows an arbitrary string down to a supported locale.
export function isLocale(raw: unknown): raw is Locale {
  return typeof raw === "string" && (LOCALES as readonly string[]).includes(raw);
}

// Resolves the active locale. Always "en"; the build-time override is retired.
export function resolveLocale(): Locale {
  return DEFAULT_LOCALE;
}
