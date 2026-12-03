#!/usr/bin/env python3
"""Repo-wide English-only gate: fails when tracked files contain non-Latin text.

The artex-global fork is being converted to English-only (decision recorded in
MAINTAINING.md). This gate extends the idea behind check-web-cjk.py (which only
sees the exported web HTML) to the whole tracked tree, so that no file class --
Go comments, seeds, mock data, test fixtures, docs -- can quietly regress.

What it detects
---------------
Any tracked text file containing at least one character from:
  - Han (CJK ideographs): U+3400-U+9FFF, compat U+F900-U+FAFF, ext B+ U+20000-U+2FFFF
  - Hangul syllables U+AC00-U+D7A3 and Jamo U+1100-U+11FF, U+3130-U+318F
  - Kana (hiragana + katakana) U+3040-U+30FF
  - CJK punctuation U+3000-U+303F and full-width forms U+FF00-U+FF60, U+FFE0-U+FFE6

Ratchet / allowlist
-------------------
scripts/english-allowlist.txt lists every file that currently offends (one
`path<TAB>count` per line, count = allowed non-Latin characters). The gate enforces:
  1. An offending file that is NOT in the allowlist fails the check.
  2. An allowlist entry whose file is now clean (or deleted) fails as stale --
     fix a file and remove its entry in the same commit, so the list always
     mirrors reality.
  3. The allowlist may only shrink: if the entry count grew relative to the
     version in git HEAD, the check fails. (Skipped when the file is new to HEAD.)

Intentional exceptions (e.g. a deliberate unicode test fixture documented in
MAINTAINING.md) should be expressed as \\uXXXX escapes in source, not literal
characters, so the allowlist can stay empty at the end of the migration.

Binary files (anything with a NUL byte) are skipped. Files that are not valid
UTF-8 are additionally decoded as GBK before scanning, so legacy .bat/.sh files
encoded in a Chinese codepage cannot slip through.

Uses only the standard library and touches no network.
Run: python3 -I scripts/check-repo-english.py [--update-allowlist]
"""
import os
import re
import subprocess
import sys

ALLOWLIST_NAME = "scripts/english-allowlist.txt"

# One combined pattern: any Han, Hangul, Kana, CJK punctuation, or full-width
# form. Detection is deliberately wider than check-web-cjk.py (which allows
# Hangul): this repo is English-only, so Korean and Japanese text fail too.
NON_LATIN = re.compile(
    "["
    "\u3400-\u9fff"       # Han: ext A + unified
    "\uf900-\ufaff"       # Han: compatibility ideographs
    "\U00020000-\U0002ffff"  # Han: supplementary plane ext B+
    "\u1100-\u11ff"       # Hangul Jamo
    "\u3130-\u318f"       # Hangul compatibility Jamo
    "\uac00-\ud7a3"       # Hangul syllables
    "\u3040-\u30ff"       # Kana: hiragana + katakana (+ CJK punct tail)
    "\u3000-\u303f"       # CJK punctuation
    "\uff00-\uff60"       # full-width forms
    "\uffe0-\uffe6"       # full-width signs
    "\uff61-\uff9f"       # half-width katakana + half-width ideographic punctuation
    "\u2e80-\u2eff"       # CJK radicals (Kangxi + CJK)
    "\u3100-\u312f"       # Bopomofo
    "\u31c0-\u31ef"       # CJK strokes
    "\u31f0-\u31ff"       # Kana phonetic extensions
    "\u3190-\u32ff"       # Kanbun marks + enclosed CJK letters and months
    "\ua960-\ua97f"       # Hangul Jamo Extended-A
    "\ud7b0-\ud7ff"       # Hangul Jamo Extended-B
    "\U00030000-\U0003ffff"  # Han: plane 3+ (ext G/H)
    "\U0001b000-\U0001b16f"  # Kana supplements
    "]"
)


def repo_root() -> str:
    return subprocess.check_output(
        ["git", "rev-parse", "--show-toplevel"], text=True
    ).strip()


def tracked_files(root: str) -> list:
    out = subprocess.check_output(
        ["git", "ls-files", "-z"], cwd=root, text=True
    ).split("\0")
    return [name for name in out if name]


TEXT_EXTENSIONS = {
    ".go", ".ts", ".tsx", ".js", ".mjs", ".cjs", ".py", ".sh", ".bat", ".cmd",
    ".yml", ".yaml", ".json", ".sql", ".md", ".txt", ".csv", ".rules",
    ".toml", ".ini", ".cfg", ".conf", ".html", ".css", ".svg", ".gitignore",
}


def read_text(path: str):
    """Return (text, non_utf8): decoded text and whether a non-UTF-8 fallback was used.

    Decoding order: UTF-8, then UTF-16/UTF-32 when a BOM (or, for NUL-bearing
    files with a text extension, the NUL pattern) indicates it, then GBK. The
    UTF-16 path matters because GitHub renders BOM-marked UTF-16 markdown as
    text while a naive NUL-is-binary rule would skip it entirely. True
    binaries (NUL bytes, non-text extension) return (None, False). Files that
    are not valid UTF-8 are flagged so the caller reports them separately:
    GBK decoding of ordinary Latin-1 accents can produce Han mojibake.
    """
    with open(path, "rb") as fh:
        data = fh.read()
    if data.startswith(b"\xff\xfe") or data.startswith(b"\xfe\xff"):
        return data.decode("utf-16"), True
    if data.startswith(b"\xff\xfe\x00\x00") or data.startswith(b"\x00\x00\xfe\xff"):
        return data.decode("utf-32"), True
    has_nul = b"\x00" in data
    if has_nul:
        ext = os.path.splitext(path)[1].lower()
        if ext not in TEXT_EXTENSIONS:
            return None, False  # binary
        # NUL-bearing text file without a BOM: sniff UTF-16/32 by NUL position.
        if len(data) >= 4 and data[1::2].count(0) > len(data) // 4:
            return data.decode("utf-16-le", errors="replace"), True
        if len(data) >= 8 and data[0::4].count(0) > len(data) // 8:
            return data.decode("utf-32-le", errors="replace"), True
        return data.decode("utf-8", errors="replace"), True
    try:
        return data.decode("utf-8"), False
    except UnicodeDecodeError:
        return data.decode("gbk", errors="replace"), True


def offenders_in(root: str, names: list):
    """Returns (offending_names, non_utf8_names, per_file_counts) sorted."""
    bad, not_utf8, counts = [], [], {}
    for name in names:
        path = os.path.join(root, name)
        if not os.path.isfile(path):
            continue  # deleted in the working tree; not this gate's concern
        text, fell_back = read_text(path)
        if text is None:
            continue
        if fell_back:
            not_utf8.append(name)
        hits = len(NON_LATIN.findall(text))
        if hits:
            bad.append(name)
            counts[name] = hits
    return sorted(bad), sorted(not_utf8), counts


def load_allowlist(path: str):
    """Returns (paths, counts): the listed paths and their allowed non-Latin counts.

    Lines are `path` or `path<TAB>count`. A bare path means "no count recorded"
    (treated as unlimited until regenerated); a counted line fails when the
    file's current non-Latin character count exceeds the recorded value, so a
    listed file cannot silently accrue new non-Latin text.
    """
    paths, counts = set(), {}
    if not os.path.isfile(path):
        return paths, counts
    with open(path, encoding="utf-8") as fh:
        for line in fh:
            line = line.rstrip("\n")
            if not line.strip() or line.lstrip().startswith("#"):
                continue
            if "\t" in line:
                name, _, num = line.rpartition("\t")
                if num.strip().isdigit():
                    counts[name.strip()] = int(num.strip())
                    paths.add(name.strip())
                    continue
            paths.add(line.strip())
    return paths, counts


def revision_allowlist_paths(root: str, rev: str):
    """Set of allowlist paths as committed at `rev`, or None if absent."""
    if subprocess.run(
        ["git", "cat-file", "-e", f"{rev}:{ALLOWLIST_NAME}"],
        cwd=root, capture_output=True,
    ).returncode != 0:
        return None  # revision or path absent
    out = subprocess.check_output(
        ["git", "show", f"{rev}:{ALLOWLIST_NAME}"], cwd=root, text=True
    )
    paths = set()
    for line in out.splitlines():
        line = line.strip()
        if line and not line.startswith("#"):
            paths.add(line.rpartition("\t")[0].strip() if "\t" in line else line)
    return paths


def base_allowlist_paths(root: str):
    """Baseline path set for the remove-only ratchet.

    Local mode (working-tree allowlist differs from HEAD's): compare against
    HEAD, so uncommitted edits are judged against the last committed baseline.
    CI mode (working tree == HEAD, checked out with fetch-depth >= 2): compare
    against HEAD~1, the revision before the change. Bootstrap (allowlist new
    to every reachable revision): no baseline.
    """
    head_paths = revision_allowlist_paths(root, "HEAD")
    if head_paths is None:
        return None, None
    working = load_allowlist(os.path.join(root, ALLOWLIST_NAME))
    if working != head_paths:
        return head_paths, "HEAD"
    prev = revision_allowlist_paths(root, "HEAD~1")
    if prev is None:
        return None, None
    return prev, "HEAD~1"


def main() -> int:
    update = "--update-allowlist" in sys.argv[1:]
    root = repo_root()
    names = tracked_files(root)
    bad, non_utf8, counts = offenders_in(root, names)
    allowlist_path = os.path.join(root, ALLOWLIST_NAME)
    allowed, allowed_counts = load_allowlist(allowlist_path)

    if update:
        with open(allowlist_path, "w", encoding="utf-8") as fh:
            fh.write(
                "# Files still containing non-Latin text. Ratchet: entries may\n"
                "# only be removed. Regenerating is only valid when the count\n"
                "# shrinks (the gate compares against the HEAD version).\n"
            )
            for name in bad:
                fh.write(f"{name}\t{counts[name]}\n")
        print(f"allowlist updated: {len(bad)} entries -> {ALLOWLIST_NAME}")
        return 0

    unlisted = [name for name in bad if name not in allowed]
    regrown = [
        name for name, n in sorted(counts.items())
        if name in allowed_counts and n > allowed_counts[name]
    ]
    stale = sorted(
        name for name in allowed
        if name not in bad or name not in set(names)
    )

    base_paths, base_rev = base_allowlist_paths(root)
    print(f"ratchet baseline: {base_rev if base_rev else 'none (bootstrap)'}")
    added = sorted(allowed - base_paths) if base_paths is not None else []

    if non_utf8:
        print("NOTE: files that are not valid UTF-8 were decoded as GBK (verify encoding):")
        for name in non_utf8:
            print("  " + name)
    print(f"scanned {len(names)} tracked files; {len(bad)} still contain non-Latin text")
    if unlisted:
        print("FAIL: non-Latin text in files missing from the allowlist:")
        for name in unlisted:
            print("  " + name)
    if regrown:
        print("FAIL: allowlisted files gained non-Latin text (regenerate the list only via real cleanup):")
        for name in regrown:
            print(f"  {name}: {allowed_counts[name]} -> {counts[name]}")
    if stale:
        print("FAIL: stale allowlist entries (file is clean or deleted -- remove the entry):")
        for name in stale:
            print("  " + name)
    if added:
        print(
            f"FAIL: new allowlist entries at {base_rev} (the ratchet is remove-only; "
            "substitutions do not count):"
        )
        for name in added:
            print("  " + name)
        base_count = len(base_paths)
        print(
            f"       ({len(allowed)} entries vs {base_count} at {base_rev})"
        )
    if unlisted or regrown or stale or added:
        print(
            "\nTranslate the file to English, or express intentional unicode "
            "test input as \\uXXXX escapes. See MAINTAINING.md (English-only policy)."
        )
        return 1
    print("OK: every offending file is allowlisted; allowlist mirrors reality")
    return 0


if __name__ == "__main__":
    sys.exit(main())
