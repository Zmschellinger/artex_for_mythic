#!/usr/bin/env python3
"""Checks internal link, image, and anchor reference integrity in repository markdown docs.

Walks every tracked `.md` document and verifies two things.

1. Relative-path links (`[text](path)`) and image references (`![alt](path)`,
   `<img src="path">`) pointing at other files in the repository resolve to
   files that exist.
2. Document anchor links (`[text](#heading)`, `[text](other.md#heading)`)
   point at headings that actually exist in the target `.md`. Anchor slugs
   are generated with a standard-library reproduction of GitHub's rules
   (lowercase -> keep only `\\p{Word}`, hyphens, and spaces -> spaces become
   hyphens; duplicate slugs get `-1`, `-2` suffixes in order of appearance).

Exits 1 if any reference is broken, so it works directly as a CI merge gate
(`.github/workflows/docs.yml`) and for contributor-local verification.

Out of scope:
- External URLs (`http://`, `https://`, `mailto:`, `tel:`, `data:`): they
  depend on the network and would be flaky in this deterministic gate.
  External link liveness is checked separately.
- Fragments after `#` on links to non-`.md` files (e.g. source-code line
  numbers): not heading anchors, so only file existence is checked.
- `#` fragments on image references: heading anchors are meaningless for
  images.
- Example links and heading-shaped comments inside fenced code blocks
  (``` or ~~~): skipped as code examples, not real references.

Uses only the standard library and touches no network. Run: `python3 -I scripts/check-doc-links.py`
"""
import os
import re
import subprocess
import sys
import unicodedata
from collections import defaultdict

# [text](path) links that are not images (`![...]`). Path runs to whitespace (title "..." excluded).
MD_LINK = re.compile(r"(?<!\!)\[[^\]]*\]\(([^)\s]+)")
# ![alt](path) image links.
MD_IMAGE = re.compile(r"!\[[^\]]*\]\(([^)\s]+)")
# <img ... src="path" ...> HTML images.
HTML_IMAGE = re.compile(r"<img[^>]*\bsrc=[\"']([^\"']+)[\"']", re.IGNORECASE)

# Network and non-file schemes. The anchor (`#`) is a same-document reference, so it is not listed here.
EXTERNAL_PREFIXES = ("http://", "https://", "mailto:", "tel:", "data:")

ATX_HEADING = re.compile(r"^(#{1,6})\s+(.*?)\s*#*\s*$")
# Strips inline markdown from heading text, leaving plain text only.
MD_INLINE_LINK = re.compile(r"\[([^\]]*)\]\([^)]*\)")


def is_external(target: str) -> bool:
    return target.startswith(EXTERNAL_PREFIXES)


def _is_word_char(ch: str) -> bool:
    """Decides whether a character is one GitHub's anchor-slug rules keep (`\\p{Word}`).

    The Ruby regex `\\p{Word}` = Letter(L*) + Mark(M*) + Decimal_Number(Nd)
    + Connector_Punctuation(Pc) + Join_Control(U+200C, U+200D). Hangul, Han,
    underscores, and emoji variation selectors (Mn) are all kept as-is.
    """
    if ch == "_":
        return True
    if ch in ("‌", "‍"):
        return True
    category = unicodedata.category(ch)
    if category[0] in ("L", "M"):
        return True
    return category in ("Nd", "Pc")


def slugify(text: str) -> str:
    """Converts heading text to a GitHub anchor slug (duplicate suffixes excluded)."""
    text = text.strip().lower()
    out = []
    for ch in text:
        if ch == " ":
            out.append("-")
        elif ch == "-" or _is_word_char(ch):
            out.append(ch)
    return "".join(out)


def heading_slugs(root: str, md: str) -> set:
    """Builds the set of GitHub anchor slugs from every ATX heading in a file.

    Duplicate slugs get `-1`, `-2` suffixes in order of appearance, as GitHub does.
    """
    slugs = set()
    counts = defaultdict(int)
    in_fence = False
    with open(os.path.join(root, md), encoding="utf-8", errors="ignore") as fh:
        for line in fh:
            stripped = line.lstrip()
            if stripped.startswith("```") or stripped.startswith("~~~"):
                in_fence = not in_fence
                continue
            if in_fence:
                continue
            match = ATX_HEADING.match(line.rstrip("\n"))
            if not match:
                continue
            raw = match.group(2)
            raw = MD_INLINE_LINK.sub(r"\1", raw)
            raw = raw.replace("`", "").replace("*", "").replace("_", "")
            base = slugify(raw)
            seen = counts[base]
            counts[base] += 1
            slugs.add(base if seen == 0 else f"{base}-{seen}")
    return slugs


def main() -> int:
    root = subprocess.check_output(
        ["git", "rev-parse", "--show-toplevel"], text=True
    ).strip()
    tracked = subprocess.check_output(
        ["git", "ls-files"], cwd=root, text=True
    ).splitlines()
    md_files = [f for f in tracked if f.endswith(".md")]

    slug_cache: dict = {}

    def slugs_of(md_path: str) -> set:
        if md_path not in slug_cache:
            slug_cache[md_path] = heading_slugs(root, md_path)
        return slug_cache[md_path]

    checked_files = 0
    checked_anchors = 0
    broken_files = []
    broken_anchors = []
    for md in md_files:
        with open(os.path.join(root, md), encoding="utf-8", errors="ignore") as fh:
            lines = fh.readlines()
        base_dir = os.path.dirname(md)
        in_fence = False
        for lineno, line in enumerate(lines, 1):
            stripped = line.lstrip()
            if stripped.startswith("```") or stripped.startswith("~~~"):
                in_fence = not in_fence
                continue
            if in_fence:
                continue
            for pattern in (MD_LINK, MD_IMAGE, HTML_IMAGE):
                for match in pattern.finditer(line):
                    target = match.group(1).strip()
                    if is_external(target):
                        continue

                    if target.startswith("#"):
                        file_part, anchor = "", target[1:]
                    elif "#" in target:
                        file_part, anchor = target.split("#", 1)
                    else:
                        file_part, anchor = target, ""
                    file_part = file_part.split("?", 1)[0]
                    anchor = anchor.strip()

                    # The target .md document for anchor checking. For a link
                    # to another file it is that file; for a bare `#anchor`
                    # fragment it is the current document.
                    target_md = None
                    if file_part:
                        checked_files += 1
                        resolved = os.path.normpath(
                            os.path.join(root, base_dir, file_part)
                        )
                        if not os.path.exists(resolved):
                            broken_files.append((md, lineno, target))
                            continue
                        if file_part.endswith(".md"):
                            target_md = os.path.normpath(
                                os.path.join(base_dir, file_part)
                            )
                    else:
                        target_md = md

                    # Anchors are meaningful only on body links (MD_LINK). The
                    # `#` fragment of an image reference is skipped.
                    if anchor and target_md is not None and pattern is MD_LINK:
                        checked_anchors += 1
                        if anchor not in slugs_of(target_md):
                            broken_anchors.append((md, lineno, target, target_md))

    print(
        f"checked {len(md_files)} tracked markdown files · {checked_files} file references · "
        f"{checked_anchors} anchor references"
    )
    if broken_files:
        print(f"{len(broken_files)} broken file references — they point at files missing from the repository:")
        for md, lineno, target in broken_files:
            print(f"  {md}:{lineno} -> {target}")
    if broken_anchors:
        print(f"{len(broken_anchors)} broken anchor references — the target document has no such heading:")
        for md, lineno, target, target_md in broken_anchors:
            print(f"  {md}:{lineno} -> {target}  (target: {target_md})")
    if broken_files or broken_anchors:
        return 1
    print("0 broken references — every internal link, image, and anchor points at a real target.")
    return 0


if __name__ == "__main__":
    sys.exit(main())
