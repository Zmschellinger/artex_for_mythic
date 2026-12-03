#!/usr/bin/env python3
"""Checks that the external links (http/https) referenced by tracked markdown docs are still alive.

The sister script `check-doc-links.py` covers only in-repo links and anchors; it skips
external URLs by design (they depend on the network and are flaky, so the merge gate
does not handle them). This script is that "separate check". External links that the
top of the README, the defense guides, and the detections README point visitors and
defenders at (incident-reporting portals boho.or.kr, privacy.go.kr, pipc.go.kr,
fsec.or.kr; CISA KEV; OWASP, SigmaHQ, Suricata, MITRE, MISP; the original demo
artex-demo.vercel.app; GitHub badges; and more) can be repurposed, moved, or shut down
and then quietly sit there broken — this script catches that periodically and on demand.

Rules for picking which URLs to check
- Walk every tracked `.md`, but skip URLs inside fenced code blocks (``` or ~~~) and
  inline code spans (`` `...` ``). URLs there are command examples, config values, or
  quoted external assets (e.g. `id.redhaze.top` in the side-question verification doc),
  not "reference links a reader would follow".
- Collect http/https addresses from markdown links and images (`[text](url)`,
  `![alt](url)`), autolinks (`<url>`), and bare URLs left in prose.
- Exclude reserved and placeholder hosts: localhost, private/loopback IPs (127., 10.,
  192.168., 169.254., 172.16-31., 0.0.0.0, ::1), RFC 2606/6761 reservations
  (example.com/org/net/edu, `*.example.*`, `.test`, `.invalid`, `.local`, `.tld`), and
  dotless names that are not FQDNs (e.g. `target`).

How liveness is verified (the lesson of MAINTAINING.md 8.2, turned into code)
Korean public-sector and security-agency sites reject HEAD requests and default
User-Agents, or redirect repeatedly, so a naive check mistakes healthy links for broken
ones. This script therefore checks **with a browser User-Agent, via GET, following
redirects**. It sorts results into three states.
- OK: final status 2xx or 3xx. The link is valid.
- RESTRICTED: 401, 403, 405, 429. The host is alive; only the check itself was blocked
  by the server's access policy (bot blocking, method denial, rate limiting). Not a
  broken link. Reported, but not counted as a failure.
- DOWN: 404, 410, 5xx (even after retries), DNS/connection/timeout/SSL errors (even
  after retries). Probably genuinely broken.

Network errors, 5xx, and 429 are retried with short delays to tell transient blips from
real outages. Only the standard library is used. This script sends GETs only to
reference URLs the repository's **public docs already point to**, purely to confirm
they are alive; it does not scan or probe anything else.

Known exceptions (allowlist)
A URL listed in `scripts/external-links-allowlist.txt` that comes back DOWN is sorted
separately as "ALLOWED" and kept out of the strict exit code. Dead links inherited by
upstream-preservation files we do not own and therefore cannot fix (e.g. upstream
CHANGELOG.zh.md) are recorded transparently, so the periodic strict check does not stay
red forever over that one link — it goes red **only when a newly broken link appears**.

Usage
- Default (report only, exit code 0): `python3 -I scripts/check-external-links.py`
- Periodic/release check, not a merge gate (red only when a link is newly broken):
  `--strict` (exit code 1 if any DOWN is missing from the allowlist). RESTRICTED and
  ALLOWED are never counted as failures, even under `--strict`.
- Preview just the extracted set, with no network access: `--list` (prints the URLs to
  check and where they came from, without making any requests).
"""
import argparse
import http.client
import os
import re
import socket
import ssl
import subprocess
import sys
import time
import urllib.error
import urllib.request
from collections import defaultdict
from urllib.parse import urlsplit

# [text](url) body links (not images) and ![alt](url) images. Path runs up to
# whitespace or a closing paren.
MD_LINK = re.compile(r"(?<!\!)\[[^\]]*\]\(([^)\s]+)")
MD_IMAGE = re.compile(r"!\[[^\]]*\]\(([^)\s]+)")
# <https://...> autolinks.
AUTOLINK = re.compile(r"<(https?://[^>\s]+)>")
# Bare URLs in prose. Trailing punctuation is stripped later.
BARE_URL = re.compile(r"https?://[^\s)>\]\"'`]+")
# Inline code span `...` (single backticks). Blanked out before extraction.
INLINE_CODE = re.compile(r"`[^`]*`")
# Punctuation commonly trailing a prose URL.
TRAILING_PUNCT = ".,;:!?\"'»)]}>"

# IPv4 private/loopback/link-local ranges (172.16-31. gets its own pattern).
PRIVATE_IPV4 = re.compile(r"^(127\.|10\.|192\.168\.|169\.254\.|0\.0\.0\.0$)")
PRIVATE_IPV4_172 = re.compile(r"^172\.(1[6-9]|2\d|3[01])\.")

BROWSER_UA = (
    "Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7) "
    "AppleWebKit/537.36 (KHTML, like Gecko) Chrome/140.0 Safari/537.36"
)

# Status codes where the host is alive but the check method is blocked by server
# policy (not broken).
RESTRICTED_CODES = {401, 403, 405, 429}

ALLOWLIST_PATH = os.path.join("scripts", "external-links-allowlist.txt")


def load_allowlist(root: str) -> set:
    """Reads the set of known DOWN URLs we cannot fix (empty set if the file is absent).

    One URL per line. Anything after `#` is a comment; blank and comment-only lines
    are ignored.
    """
    path = os.path.join(root, ALLOWLIST_PATH)
    allow = set()
    if not os.path.exists(path):
        return allow
    with open(path, encoding="utf-8") as fh:
        for line in fh:
            line = line.split("#", 1)[0].strip()
            if line:
                allow.add(line)
    return allow


def strip_code(line: str) -> str:
    """Strips inline code spans from a line outside fences (URLs inside are not references)."""
    return INLINE_CODE.sub(" ", line)


def is_checkable(url: str) -> bool:
    """Filters out reserved and placeholder hosts, keeping only external URLs worth checking."""
    parts = urlsplit(url)
    if parts.scheme not in ("http", "https"):
        return False
    host = parts.hostname
    if not host:
        return False
    host = host.lower()
    if host == "localhost" or host.endswith(".localhost"):
        return False
    if host == "::1":
        return False
    if PRIVATE_IPV4.match(host) or PRIVATE_IPV4_172.match(host):
        return False
    if host in ("example.com", "example.org", "example.net", "example.edu"):
        return False
    if host.endswith((".example.com", ".example.org", ".example.net", ".example")):
        return False
    if host.endswith((".test", ".invalid", ".local", ".localdomain", ".tld")):
        return False
    if "." not in host:  # bare name, not an FQDN (e.g. target)
        return False
    return True


def extract(root: str, md_files: list) -> dict:
    """Builds a dict from tracked .md files: external URL to check → [(file, line), ...]."""
    found = defaultdict(list)
    for md in md_files:
        with open(os.path.join(root, md), encoding="utf-8", errors="ignore") as fh:
            lines = fh.readlines()
        in_fence = False
        for lineno, raw in enumerate(lines, 1):
            stripped = raw.lstrip()
            if stripped.startswith("```") or stripped.startswith("~~~"):
                in_fence = not in_fence
                continue
            if in_fence:
                continue
            line = strip_code(raw)
            candidates = []
            for pattern in (MD_LINK, MD_IMAGE, AUTOLINK):
                candidates.extend(m.group(1) for m in pattern.finditer(line))
            for m in BARE_URL.finditer(line):
                candidates.append(m.group(0).rstrip(TRAILING_PUNCT))
            for url in candidates:
                url = url.strip().rstrip(TRAILING_PUNCT)
                if is_checkable(url):
                    where = (md, lineno)
                    if where not in found[url]:
                        found[url].append(where)
    return found


def probe(url: str, timeout: float, retries: int, delay: float):
    """Sends a GET to the URL with a browser UA and returns (verdict, detail).

    The verdict is "OK", "RESTRICTED", or "DOWN". Network errors, 5xx, and 429 are
    retried.
    """
    req = urllib.request.Request(
        url,
        method="GET",
        headers={
            "User-Agent": BROWSER_UA,
            "Accept": "*/*",
            "Accept-Language": "ko,en;q=0.8",
        },
    )
    last = ""
    for attempt in range(retries + 1):
        try:
            with urllib.request.urlopen(req, timeout=timeout) as resp:
                code = resp.getcode()
                if code in RESTRICTED_CODES:
                    return "RESTRICTED", f"HTTP {code}"
                return "OK", f"HTTP {code}"
        except urllib.error.HTTPError as exc:
            code = exc.code
            if code in RESTRICTED_CODES:
                return "RESTRICTED", f"HTTP {code}"
            if code >= 500 or code == 408:
                last = f"HTTP {code}"  # possibly transient, retry
            else:
                return "DOWN", f"HTTP {code}"  # 404, 410 etc. are final, no retry needed
        except (
            urllib.error.URLError,
            http.client.HTTPException,
            ssl.SSLError,
            socket.timeout,
            ConnectionError,
            TimeoutError,
            OSError,
        ) as exc:
            reason = getattr(exc, "reason", exc)
            last = f"{type(exc).__name__}: {reason}"
        if attempt < retries:
            time.sleep(delay * (attempt + 1))
    return "DOWN", last


def main() -> int:
    ap = argparse.ArgumentParser(description="Liveness check for external links in tracked markdown")
    ap.add_argument("--strict", action="store_true",
                    help="exit code 1 if any DOWN remains (for periodic/release checks)")
    ap.add_argument("--list", action="store_true",
                    help="print only the URLs to check and their origins, without network calls")
    ap.add_argument("--timeout", type=float, default=15.0, help="request timeout (seconds)")
    ap.add_argument("--retries", type=int, default=2, help="retries for network errors, 5xx, and 429")
    ap.add_argument("--delay", type=float, default=0.5, help="base delay between calls and retries (seconds)")
    args = ap.parse_args()

    root = subprocess.check_output(
        ["git", "rev-parse", "--show-toplevel"], text=True
    ).strip()
    tracked = subprocess.check_output(["git", "ls-files"], cwd=root, text=True).splitlines()
    md_files = [f for f in tracked if f.endswith(".md")]

    allow = load_allowlist(root)
    found = extract(root, md_files)
    urls = sorted(found)
    print(f"Collected {len(urls)} external URLs to check from {len(md_files)} tracked markdown files")

    if args.list:
        for url in urls:
            where = ", ".join(f"{f}:{ln}" for f, ln in found[url])
            tag = " [allowlist]" if url in allow else ""
            print(f"  {url}{tag}  ({where})")
        return 0

    results = {"OK": [], "RESTRICTED": [], "ALLOWED": [], "DOWN": []}
    for i, url in enumerate(urls):
        if i:
            time.sleep(args.delay)  # brief pause between calls (avoids tripping sandbox throttles)
        verdict, detail = probe(url, args.timeout, args.retries, args.delay)
        if verdict == "DOWN" and url in allow:
            verdict = "ALLOWED"  # known upstream-inherited DOWN we cannot fix
        results[verdict].append((url, detail))
        print(f"  [{verdict:10}] {url} — {detail}")

    print(
        f"\nSummary: OK {len(results['OK'])}, RESTRICTED {len(results['RESTRICTED'])}, "
        f"ALLOWED {len(results['ALLOWED'])}, DOWN {len(results['DOWN'])}"
    )
    if results["RESTRICTED"]:
        print("RESTRICTED (host alive, check method blocked — not broken links):")
        for url, detail in results["RESTRICTED"]:
            print(f"  {url} — {detail}")
    if results["ALLOWED"]:
        print("ALLOWED (known DOWN listed in the allowlist — outside our control, excluded from strict):")
        for url, detail in results["ALLOWED"]:
            where = ", ".join(f"{f}:{ln}" for f, ln in found[url])
            print(f"  {url} — {detail}  (referenced at: {where})")
    if results["DOWN"]:
        print("DOWN (likely broken — needs review):")
        for url, detail in results["DOWN"]:
            where = ", ".join(f"{f}:{ln}" for f, ln in found[url])
            print(f"  {url} — {detail}  (referenced at: {where})")

    if args.strict and results["DOWN"]:
        return 1
    return 0


if __name__ == "__main__":
    sys.exit(main())
