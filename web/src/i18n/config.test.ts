import { describe, expect, it } from "vitest";

import { DEFAULT_LOCALE, isLocale, LOCALES, resolveLocale } from "./config";

describe("i18n config (single locale, en)", () => {
  it("supports exactly one locale: English", () => {
    expect([...LOCALES]).toEqual(["en"]);
    expect(DEFAULT_LOCALE).toBe("en");
    expect(resolveLocale()).toBe("en");
  });

  it("accepts en and rejects retired locales", () => {
    expect(isLocale("en")).toBe(true);
    expect(isLocale("ko")).toBe(false);
    expect(isLocale("zh")).toBe(false);
    expect(isLocale("es")).toBe(false);
    expect(isLocale("ja")).toBe(false);
    expect(isLocale("fr")).toBe(false);
    expect(isLocale(null)).toBe(false);
  });
});
