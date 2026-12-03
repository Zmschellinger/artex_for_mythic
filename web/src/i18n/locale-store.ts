"use client";

import * as React from "react";

import { DEFAULT_LOCALE, type Locale } from "./config";

// English-only stub of the retired locale store. The useActiveLocale hook
// always resolves to "en"; setActiveLocale is a no-op (nothing calls it since
// the language switcher was removed). Kept so imports resolve without a
// tree-wide sweep in the same commit as the catalog deletion.
export function useActiveLocale(): Locale {
  return React.useSyncExternalStore(
    () => () => undefined,
    () => DEFAULT_LOCALE,
    () => DEFAULT_LOCALE,
  );
}

export function setActiveLocale(_locale: Locale) {
  // no-op: single-locale
}
