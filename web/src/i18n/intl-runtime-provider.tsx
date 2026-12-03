"use client";

import type { ReactNode } from "react";
import * as React from "react";

import { NextIntlClientProvider } from "next-intl";

import enMessages from "../../messages/en.json";
import { DEFAULT_LOCALE } from "./config";

// Single-locale provider (English-only since the 2026-11-25 conversion). The
// retired five-catalog runtime switcher is gone; only en.json is bundled.
const TIME_ZONE = Intl.DateTimeFormat().resolvedOptions().timeZone;

export function IntlRuntimeProvider({ children }: Readonly<{ children: ReactNode }>) {
  React.useEffect(() => {
    document.documentElement.lang = DEFAULT_LOCALE;
  }, []);

  return (
    <NextIntlClientProvider locale={DEFAULT_LOCALE} messages={enMessages} timeZone={TIME_ZONE}>
      {children}
    </NextIntlClientProvider>
  );
}
