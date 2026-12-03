#!/usr/bin/env python3
"""Checks the statically exported web UI (web/out) for non-Latin text in HTML.

The 2026-11-25 English-only conversion narrowed this gate from "no Chinese
characters" to "no non-Latin text at all" (Han, Hangul, Kana, CJK punctuation,
and full-width forms), matching the repo-wide gate's detection ranges. This
gate specifically covers the build artifact (exported HTML including inline
scripts and RSC flight data), which the repo-wide source gate cannot see.

Method
------
Scans every `.html` file under `web/out` for its **raw content** (not just the
rendered markup -- inline scripts and React Server Components flight data too).
Any non-Latin character fails with exit code 1. Raw content matters because
user-visible text travels in the flight data (JSON-shaped strings) alongside
the HTML; stripping tags alone would miss that leak path.

Known limitation (honest scope)
-------------------------------
This gate sees only the static export. **MOCK mode** (`NEXT_PUBLIC_MOCK=1`, the
public demo mode) renders content at runtime in the browser, so mock data
(`web/src/lib/mock/data.ts`, `handler.ts`) lives only in the runtime JS bundle,
not the exported HTML. That surface is covered by the repo-wide source gate
(`scripts/check-repo-english.py`).

Detection ranges
----------------
- Han (CJK ideographs): U+3400-U+9FFF, compat U+F900-U+FAFF, ext B+ U+20000+
- Hangul syllables, Jamo, and compatibility Jamo
- Kana (hiragana + katakana) and kana supplements
- CJK punctuation, full-width forms, half-width katakana
- Bopomofo, CJK radicals, CJK strokes, Kanbun, enclosed CJK

Intentional exceptions
----------------------
The ALLOWED set is empty -- no non-Latin text is permitted in exported HTML.
If a deliberate exception ever becomes necessary, add it below with a comment
explaining why.

Uses only the standard library and touches no network.
Run: `python3 -I scripts/check-web-cjk.py [out directory]`
(defaults to web/out at the repository root; CI calls it from the web
working directory as `python3 -I ../scripts/check-web-cjk.py`).
"""
import os
import re
import subprocess
import sys

# Non-Latin detection: Han, Hangul, Kana, CJK punctuation, full-width forms.
# Mirrors the ranges in scripts/check-repo-english.py so the source gate and
# the build-artifact gate stay in sync.
NON_LATIN = re.compile(
    "["
    "\u3400-\u9fff"      # Han: ext A + unified
    "\uf900-\ufaff"  # Han: compatibility ideographs
    "\U00020000-\U0002ffff"  # Han: supplementary plane ext B+
    "\u1100-\u11ff"   # Hangul Jamo
    "\u3130-\u318f"   # Hangul compatibility Jamo
    "\uac00-\ud7a3"   # Hangul syllables
    "\u3040-\u30ff"   # Kana: hiragana + katakana
    "\u3000-\u303f"   # CJK punctuation
    "\uff00-\uff60"   # full-width forms
    "\uffe0-\uffe6"   # full-width signs
    "\uff61-\uff9f"  # half-width katakana + ideographic punctuation
    "\u2e80-\u2eff"  # CJK radicals
    "\u3100-\u312f"  # Bopomofo
    "\u31c0-\u31ef"  # CJK strokes
    "\u31f0-\u31ff"  # Kana phonetic extensions
    "\u3190-\u32ff"  # Kanbun + enclosed CJK letters/months
    "\ua960-\ua97f"  # Hangul Jamo Extended-A
    "\ud7b0-\ud7ff"  # Hangul Jamo Extended-B
    "\U00030000-\U0003ffff"  # Han: plane 3+ (ext G/H)
    "\U0001b000-\U0001b16f"  # Kana supplements
    "]"
)

# Intentionally permitted non-Latin characters (currently none). Add with a
# comment explaining why when an exception becomes necessary.
ALLOWED: set = set()


def find_out_dir() -> str:
    """Resolves the `out` directory to scan (argument or repo-root web/out)."""
    if len(sys.argv) > 1:
        return os.path.abspath(sys.argv[1])
    root = subprocess.check_output(
        ["git", "rev-parse", "--show-toplevel"], text=True
    ).strip()
    return os.path.join(root, "web", "out")


def main() -> int:
    out_dir = find_out_dir()
    if not os.path.isdir(out_dir):
        print(
            f"Error: directory to scan does not exist -- {out_dir}\n"
            "Run `npm run build:static` first to generate the static export."
        )
        return 2

    checked = 0
    offenders = []
    for dirpath, _dirnames, filenames in os.walk(out_dir):
        for name in filenames:
            if not name.endswith(".html"):
                continue
            checked += 1
            path = os.path.join(dirpath, name)
            with open(path, encoding="utf-8", errors="ignore") as fh:
                text = fh.read()
            found = [ch for ch in NON_LATIN.findall(text) if ch not in ALLOWED]
            if found:
                rel = os.path.relpath(path, out_dir)
                kinds = "".join(sorted(set(found)))
                offenders.append((rel, len(found), kinds))

    print(f"checked {checked} HTML files (target: {out_dir})")
    if offenders:
        print(f"{len(offenders)} files with non-Latin text in user-visible HTML:")
        for rel, count, kinds in offenders:
            preview = kinds if len(kinds) <= 30 else kinds[:30] + "..."
            print(f"  out/{rel}: {count} non-Latin chars, kinds {preview}")
        print(
            "\nTranslate the source string to English, or add a documented "
            "exception to ALLOWED in scripts/check-web-cjk.py."
        )
        return 1
    if checked == 0:
        print("Warning: no HTML files found -- check that the build completed.")
        return 2
    print("0 non-Latin characters -- user-visible HTML is English-only.")
    return 0


if __name__ == "__main__":
    sys.exit(main())
