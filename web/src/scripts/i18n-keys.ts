/**
 * i18n locale key consistency helper.
 *
 * Uses ko.json as the baseline and compares each locale's "flattened key set" to find both
 * missing and extra keys. The CLI (check-i18n-keys.ts) and the Vitest tests share this pure
 * logic, so the check rules are defined in exactly one place.
 */

export interface KeyDiff {
  missing: string[]; // keys present in the baseline but absent from the target
  extra: string[]; // keys absent from the baseline but present in the target
}

/** Flattens a nested JSON object into a set of "a.b.c"-style keys. Arrays and primitives count as leaves. */
export function flattenKeys(tree: unknown, prefix = ""): Set<string> {
  const out = new Set<string>();
  if (tree === null || typeof tree !== "object" || Array.isArray(tree)) {
    if (prefix) out.add(prefix);
    return out;
  }
  for (const [key, value] of Object.entries(tree as Record<string, unknown>)) {
    const path = prefix ? `${prefix}.${key}` : key;
    for (const leaf of flattenKeys(value, path)) out.add(leaf);
  }
  return out;
}

/** Returns the target's missing and extra keys versus the baseline as sorted arrays. */
export function diffKeys(baseline: Set<string>, target: Set<string>): KeyDiff {
  const missing = [...baseline].filter((k) => !target.has(k)).sort();
  const extra = [...target].filter((k) => !baseline.has(k)).sort();
  return { missing, extra };
}

/** True when both missing and extra are empty. */
export function isInSync(diff: KeyDiff): boolean {
  return diff.missing.length === 0 && diff.extra.length === 0;
}
