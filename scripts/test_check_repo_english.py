"""Tests for the english-only ratchet gate (scripts/check-repo-english.py).

Builds throwaway git repositories in tmp_path and drives the gate's own
functions (and once, the CLI) against them. Run with:

    python3 -m pytest scripts/test_check_repo_english.py -q
"""
import importlib.util
import os
import subprocess
import sys

import pytest

HERE = os.path.dirname(os.path.abspath(__file__))
SCRIPT = os.path.join(HERE, "check-repo-english.py")

spec = importlib.util.spec_from_file_location("cre", SCRIPT)
cre = importlib.util.module_from_spec(spec)
spec.loader.exec_module(cre)


def sh(*args, cwd):
    subprocess.run(args, cwd=str(cwd), check=True, capture_output=True)


@pytest.fixture()
def repo(tmp_path):
    """A repo with the gate, one committed offender, and a committed baseline.

    The baseline allowlist (notes.md with 2 non-Latin chars) is committed in
    the FIRST commit and a second commit follows, so HEAD~1 exists and holds
    the same baseline -- mirroring the real repository, where the ratchet is
    only ever asked about changes AFTER a committed baseline exists.
    """
    sh("git", "init", "-q", ".", cwd=tmp_path)
    sh("git", "config", "user.email", "t@t", cwd=tmp_path)
    sh("git", "config", "user.name", "t", cwd=tmp_path)
    scripts = tmp_path / "scripts"
    scripts.mkdir()
    (scripts / "check-repo-english.py").write_text(
        open(SCRIPT, encoding="utf-8").read(), encoding="utf-8"
    )
    (scripts / "english-allowlist.txt").write_text("notes.md\t2\n", encoding="utf-8")
    (tmp_path / "readme.md").write_text("plain english\n", encoding="utf-8")
    (tmp_path / "notes.md").write_text("some \u6c49\u5b57 text\n", encoding="utf-8")
    sh("git", "add", "-A", cwd=tmp_path)
    sh("git", "commit", "-qm", "init", cwd=tmp_path)
    (tmp_path / "pad.txt").write_text("x\n", encoding="utf-8")
    sh("git", "add", "-A", cwd=tmp_path)
    sh("git", "commit", "-qm", "pad", cwd=tmp_path)
    return tmp_path


def write_allowlist(repo, entries):
    (repo / "scripts" / "english-allowlist.txt").write_text(
        "".join(f"{name}\t{n}\n" for name, n in entries), encoding="utf-8"
    )


def run_gate(repo):
    return subprocess.run(
        [sys.executable, "-I", "scripts/check-repo-english.py"],
        cwd=str(repo), capture_output=True, text=True,
    )


def test_unlisted_offender_fails(repo):
    (repo / "extra.md").write_text("more \u6c49\u5b57\n", encoding="utf-8")
    sh("git", "add", "-A", cwd=repo)
    result = run_gate(repo)
    assert result.returncode == 1
    assert "extra.md" in result.stdout


def test_allowlisted_offender_passes_and_count_ratchet_trips_on_growth(repo):
    (repo / "notes.md").write_text("some \u6c49\u5b57 text\n", encoding="utf-8")
    sh("git", "add", "-A", cwd=repo)
    write_allowlist(repo, [("notes.md", 2)])
    assert run_gate(repo).returncode == 0
    (repo / "notes.md").write_text("more \u6c49\u5b57 \u6c49\u5b57 \u6c49\u5b57 here\n", encoding="utf-8")
    result = run_gate(repo)
    assert result.returncode == 1
    assert "gained non-Latin text" in result.stdout


def test_stale_entry_fails(repo):
    (repo / "notes.md").write_text("fully english now\n", encoding="utf-8")
    result = run_gate(repo)
    assert result.returncode == 1
    assert "stale" in result.stdout


def test_update_allowlist_round_trip(repo):
    (repo / "notes.md").write_text("only one \u6c49 now\n", encoding="utf-8")
    sh("git", "add", "-A", cwd=repo)
    subprocess.run(
        [sys.executable, "-I", "scripts/check-repo-english.py", "--update-allowlist"],
        cwd=str(repo), check=True, capture_output=True,
    )
    listed = (repo / "scripts" / "english-allowlist.txt").read_text(encoding="utf-8")
    assert "notes.md\t1" in listed  # shrunk count recorded
    # committing the regeneration (plus a pad commit so HEAD~1 holds it) -> green
    sh("git", "add", "-A", cwd=repo)
    sh("git", "commit", "-qm", "shrink", cwd=repo)
    (repo / "pad.txt").write_text("xx\n", encoding="utf-8")
    sh("git", "add", "-A", cwd=repo)
    sh("git", "commit", "-qm", "pad2", cwd=repo)
    assert run_gate(repo).returncode == 0


def test_binary_file_skipped(repo):
    (repo / "image.png").write_bytes(b"\x89PNG\r\n\x1a\n\x00\x00\x00rest")
    sh("git", "add", "-A", cwd=repo)
    assert run_gate(repo).returncode == 0


def test_utf16_file_detected(repo):
    (repo / "unicode.md").write_bytes("\u6c49\u5b57\u5185\u5bb9\n".encode("utf-16"))
    sh("git", "add", "-A", cwd=repo)
    result = run_gate(repo)
    assert result.returncode == 1
    assert "unicode.md" in result.stdout


def test_gate_regex_covers_edge_ranges():
    for ch in ["\uff76", "\uff61", "\u2e80", "\u3105", "\u31ff", "\u31c0",
               "\ua960", "\ud7b0", "\U00030000", "\u3190", "\U0001b000"]:
        assert cre.NON_LATIN.search(ch), f"gate misses U+{ord(ch):04X}"
    for sample in ["\u6c49\u5b57", "\ud55c\uad6d\uc5b4", "\u3072\u3089\u304c\u306a", "\u30ab\u30bf\u30ab\u30ca", "\uff11\uff12\uff13"]:
        assert cre.NON_LATIN.search(sample)
    assert not cre.NON_LATIN.search("plain ascii -- ok")


def test_latin1_accents_flagged_as_non_utf8_not_silent(repo):
    # A Latin-1 accented file must surface in the NOTE list, not silently pass
    # or silently fail: it is reported, and the GBK mojibake can additionally
    # trip the offender list -- the point is the gate never hides it.
    (repo / "accents.txt").write_bytes("caf\xe9 r\xe9sum\xe9\n".encode("latin-1"))
    sh("git", "add", "-A", cwd=repo)
    result = run_gate(repo)
    assert "not valid UTF-8" in result.stdout
    assert "accents.txt" in result.stdout
