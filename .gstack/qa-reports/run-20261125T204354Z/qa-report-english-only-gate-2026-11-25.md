# QA Report — i18n/english-comments-docs (functional, Standard tier)
Date: 2026-11-25T20:44:05Z | Surface: functional-only (diff is machine-verified comment-only on 207 Go/TS files; no browser-visible change)

| # | Contract | Command | Expected | Outcome |
|---|---|---|---|---|
| 1 | go build ./... && go vet ./... | exit 0 | PASS |
| 2 | go test ./... -count=1 | all packages ok (DB tests skip) | PASS |
| 3 | cd web && npm run test -- --run | 6 files / 19 tests pass | PASS |
| 4 | cd web && npm run check | biome exit 0 (warnings allowed) | PASS |
| 5 | /tmp/gateqa-venv/bin/python -m pytest scripts/test_check_repo_english.py -q | 8/8 gate self-tests pass | PASS |
| 7 | python3 -I scripts/check-doc-links.py | 0 broken references | PASS |
| 6b | cd /Users/thomasr/Army/CCRT/Artex/artex-global && python3 -I scripts/check-repo-english.py | exit 0; allowlist mirrors reality | PASS (after fix QA-1) |
| 8b | cd /Users/thomasr/Army/CCRT/Artex/artex-global && for f in .github/workflows/ci.yml .github/workflows/detections.yml .github/workflows/web.yml .github/workflows/docs.yml .github/workflows/release.yml .github/workflows/external-links.yml docker-compose.yml docker-compose.bench.yml .pre-commit-config.yaml; do ruby -ryaml -e "YAML.safe_load(File.read('$f'))" || exit 1; done && python3 -I -c 'import json; json.load(open("config.example.json"))' | all YAML+JSON parse | PASS |
| 9b | cd /Users/thomasr/Army/CCRT/Artex/artex-global && bash -n dev.sh && bash -n install.sh && bash -n start.sh && bash -n update.sh && bash -n reset-password.sh && bash -n build-cloud.sh && bash -n start-cloud.sh | syntax OK | PASS |
## Summary
9/9 contracts PASS after harness correction (probes 6/8/9 initially recorded FAIL from
QA-harness artifacts — cwd drift after the web probes and two malformed probe commands —
not product defects; corrected rows 6b/8b/9b prove the contracts).

**Issues found: 1. Fixes: 1 (verified). Deferred: 0.**

### QA-1 (medium, fixed): redirect stubs tripped the english-only gate
The three redirect stubs added for old deep links (README.zh.md, CHANGELOG.zh.md,
docs/defense-ko.md) contained CJK headings, making them unlisted offenders under the
gate they coexist with. Fixed by rewriting the stub titles in English (pure ASCII);
gate now exits 0 with zero allowlist changes.
Functional contract outcomes: 9 passing, 0 failing, 0 blocked, 0 not-run.
No browser surface (diff is machine-verified comment-only; UI strings byte-identical).

PR Summary: QA found 1 issue (redirect-stub gate violation), fixed and verified; 9/9 functional contracts pass.
