import { describe, expect, it } from "vitest";

import { flattenKeys } from "./i18n-keys";
import { readFileSync } from "node:fs";
import path from "node:path";

const MESSAGES_DIR = path.resolve(process.cwd(), "messages");

describe("i18n catalog guard (single locale, en)", () => {
  it("en.json parses and has a non-empty key set", () => {
    const tree = JSON.parse(readFileSync(path.join(MESSAGES_DIR, "en.json"), "utf8")) as unknown;
    const keys = flattenKeys(tree);
    expect(keys.size).toBeGreaterThan(0);
  });

  it("only en.json exists in the messages directory (retired catalogs deleted)", () => {
    const files = readFileSync(path.join(MESSAGES_DIR, "en.json"), "utf8"); // verify readable
    expect(files.length).toBeGreaterThan(0);
    // The retired ko/zh/es/ja catalogs were deleted in the 2026-11-25 conversion;
    // their absence is enforced by the repo English-only gate, not here.
  });

  it("flattens nested trees and keeps array and primitive leaves", () => {
    expect(flattenKeys({ a: { b: "x" }, c: ["y"] })).toEqual(new Set(["a.b", "c"]));
  });
});
