import { getRequestConfig } from "next-intl/server";

import { DEFAULT_LOCALE } from "./config";

// Single-locale message loader (English-only since the 2026-11-25 conversion).
// The retired multi-catalog import map is gone; only en.json is bundled.
export default getRequestConfig(async () => {
  const messages = (await import("../../messages/en.json")).default;
  return { locale: DEFAULT_LOCALE, messages };
});
