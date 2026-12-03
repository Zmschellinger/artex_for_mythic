# Upstream Sync and the English-Only Policy (Maintainer Guide)

This document lays out the procedure a **maintainer** follows to keep up with changes in the
upstream repository [Autumn-27/ARTEX](https://github.com/Autumn-27/ARTEX) (currently unreachable, checked 2026-10) while maintaining the
English-only edition. Contribution scope, legal responsibility, and the language policy live in
[CONTRIBUTING.md](CONTRIBUTING.md); user-facing guidance lives in [README.md](README.md).
This document therefore focuses solely on **how that policy is actually enforced**.

**Policy change, 2026-11-25.** This repository was previously a multilingual fork that deliberately
kept the upstream Chinese "brain" (reasoning prompts, wire tokens, seeds, detection indicators) and
translated only the user-facing surface. That model is **retired**: the repository is now
deliberately English-only end to end — prompts, wire-format tokens, DB seeds, detection indicators,
docs, comments, and tests. Translating the brain was accepted as a one-time behavior change for this
fork; upstream syncs now land with everything translated to English. The old "preserve the original
for benchmark fidelity" rule no longer applies. What still stays verbatim — because it is data, not
prose — is listed in section 2.

---

## 1. The structure at a glance

This repository **forks** upstream ARTEX and stacks English-only conversion commits on top of its
history. Every commit on upstream `main` is contained in this repository's history, with the
conversion commits added above them. Bringing in an upstream change therefore becomes a matter of
"inspecting the difference against upstream `main`, then separating what to keep verbatim from what
to translate into English and applying each accordingly."

The deliverables fall into three groups.

- **Data kept verbatim** (section 2): commands, payloads, URLs, identifiers, log originals, and
  recorded evidence artifacts. Translating these breaks analysis or falsifies records.
- **Output language fixed in code.** The system prompts (now English, including their output-language
  directives) instruct agents to write all user-facing output in English.
- **All prose in English.** UI strings live in `web/messages/en.json` (the only catalog); the
  server's user-facing response strings live as English named constants in each Go file; comments,
  docs, seeds, and detection-indicator prose are English.

---

## 2. Assets kept verbatim (do not translate)

The following keep their exact bytes and are not translated. When an upstream change touches these,
**apply it as is**.

- **Command, payload, code, URL, identifier, and log originals.** These are the evidence and
  analysis surface; translating them falsifies records.
- **Recorded validation artifacts.** `sidequestion/validation-2026-09-10.json` and similar recorded
  evidence keep quoted model output verbatim (including non-English text); these files are the
  documented exceptions in `scripts/english-allowlist.txt`.
- **Unicode test input.** Tests that deliberately exercise CJK input express it as `\uXXXX` escapes
  so the repository contains no literal non-Latin text while the coverage remains real.

---

## 3. The upstream tracking base

The upstream remote must be configured as follows. If it is missing, add it.

```bash
git remote add upstream https://github.com/Autumn-27/ARTEX
git remote -v   # check that upstream shows up
```

The upstream base commit that the localization has finished applying is:

- **Base = `d003372`** (upstream `main`, 2026-10-03, merge of PR #189 `fix/sse-same-origin`).

This value means "every upstream change up to this commit is already folded into this repository."
Each time you apply a new upstream change, update this base using the method in section 7.

---

## 4. The procedure for bringing in upstream changes

### 4.1 Fetch upstream and inspect the difference

```bash
git fetch upstream
git rev-list --count d003372..upstream/main        # number of unapplied upstream commits
git log --oneline d003372..upstream/main           # list of unapplied commits
```

`git fetch` only updates upstream's remote-tracking branch, so it leaves the working tree and `HEAD`
untouched. If the count of unapplied commits is 0, you are in sync with upstream and there is nothing
more to do.

### 4.2 Classify the changed files

See which files the unapplied commits touched, and split them into the preserved assets of section 2
and the translation targets.

```bash
git log --name-status --oneline d003372..upstream/main
```

The classification criteria are as follows.

- If the verbatim-data assets of section 2 changed → **apply as is**.
- If Go backend logic (`db/`, `llmrec/`, `server/`, and so on) changed → apply the logic, and
  translate any **newly introduced user-facing strings** (`writeErr`, and the like) into English
  constants.
- If the UI (`web/src/**`) changed and introduced **new screen strings** → do not hard-code them;
  add them to `web/messages/en.json` (the only catalog).
- If prompts, wire tokens, seeds, or comments arrive in Chinese from upstream → **translate them
  into English as part of the sync** (this is the policy change of 2026-11-25; the old
  apply-without-translating rule for the "brain" is retired). Preserve template variables exactly.
- If **indicators pinned by the detection rules** changed (the prober User-Agent in
  `enrich/enrich.go`, the self-update User-Agent in `selfupdate/`, the audit marker in
  `guard/guard.go`, the destructive-command deny list in `db/db.go`, the default listen and
  recording-proxy ports in `cmd/artex/main.go`) → bring the Sigma/Suricata rules and the ATT&CK layer
  in `detections/`, as well as the values in `detections/indicators/artex_indicators.csv`, in line
  with the new values. These indicators are not translation targets but the **basis of detection**,
  so when upstream changes a value, the rules silently go stale. The indicator-match test in 5.4
  catches that mismatch automatically.

### 4.3 Apply

Merge or cherry-pick feature by feature, then translate everything you separated out in 4.2 into
English. During the merge it is easy for upstream Chinese to leak into a user-facing slot or a
comment, so always run the checks in section 5 right after applying.

> **Example (unapplied commits as of 2026-10-05).** The `git fetch upstream` result showed upstream
> `main` ahead at `b55ceb1`, with 2 commits (`86729b6`, the model-fallback approval-token metering
> feature, plus the merge commit `b55ceb1`) unapplied relative to base `d003372`. These commits touch
> Go logic such as `db/llm_usage.go`, `llmrec/llmrec.go`, `server/intercept.go`, and `server/server.go`,
> and `web/src/app/(main)/system/intercept/page.tsx`, `web/src/lib/api.ts`, `web/src/lib/mock/handler.ts`,
> and `web/src/lib/types.ts`. The maintainer therefore applies the Go logic, extracts the new screen
> strings from the intercept settings page into `en.json` keys, and translates any new comments or
> literals into English. (These two commits had not yet been applied at the time this example was
> written, so the base stayed at `d003372`.)

---

## 5. Translation-symmetry and drift checks

After applying an upstream change or doing translation work, verify the following three things.

### 5.1 The repo-wide English-only ratchet gate

`scripts/check-repo-english.py` scans every tracked file for Han, Hangul, Kana, CJK punctuation,
and full-width forms (with a GBK fallback for non-UTF-8 text). It enforces three invariants:

1. An offending file missing from `scripts/english-allowlist.txt` fails the check.
2. An allowlist entry whose file is now clean (or deleted) fails as stale — fixing a file and
   removing its entry land in the same commit, so the list always mirrors reality.
3. The allowlist may only shrink relative to the base revision.

It runs as the fast `english-only` job in
[`.github/workflows/ci.yml`](.github/workflows/ci.yml) on every push and PR. Intentional exceptions
(recorded evidence artifacts such as `sidequestion/validation-2026-09-10.json`) stay in the
allowlist with a reason; tests exercising CJK input use `\uXXXX` escapes instead of literals.

### 5.2 Prompt-translation fidelity

The brain is English now, so a bare CJK count can no longer guard it. Two checks do:

- `missingkey=error` template rendering (exercised by the `agent` package tests) catches a
  translation referencing a variable that no longer exists.
- The template structural golden (variable-reference sets and conditional structure snapshotted
  before the 2026-11 translation) catches the opposite error: a translator **deleting** a
  `{{.Var}}` from the template text, which renders successfully but silently loses context.

### 5.3 Make sure no non-English text leaks into the build output

After exporting the UI statically, non-English text appearing in the prerendered HTML means a
missing translation. `scripts/check-web-cjk.py` guards the exported `out/**/*.html` (including RSC
flight data); the repo-wide gate in 5.1 guards the source.

```bash
cd web && npm ci && npm run build:static   # generates out/
python3 -I ../scripts/check-web-cjk.py     # 0 non-Latin characters allowed in out HTML
```

### 5.4 Make sure the detection indicators still match the upstream source

The rules in `detections/` are based on the strings that upstream actually emits (prober User-Agent,
self-update User-Agent, audit marker, destructive-command deny list). When an upstream re-sync changes
these values, the translation checks all pass while only the shipped rules silently stop matching. The
test below verifies bidirectionally that each indicator is still present in both the upstream source
and the rules, so run it after a re-sync.

```bash
detections/tests/indicators/run.sh   # runs in isolation under Docker; RESULT: PASS means a match
```

On failure it prints which indicator is out of sync and in which direction (whether the upstream
source changed or the rule changed), so bring the rules and the layer in line with the new values per
the last classification criterion of 4.2. This test also runs automatically in the repository CI
([`.github/workflows/detections.yml`](.github/workflows/detections.yml)) on every push/PR that changes
the rule tree or the upstream source files above, catching re-sync drift at the merge gate.

If you add a new indicator and in doing so **pin a new upstream source file** (as when adding the port
indicator from `cmd/artex/main.go`, for example), you must also add that file to the `push` and
`pull_request` `paths` filters of the workflow above. If you miss it, a PR that changes only that
source will not trigger the indicator test, and the drift will silently pass the merge gate. The
indicator test checks this synchronization itself (its fifth check, "CI triggers this test when any
pinned source changes"): if any non-`detections/` source the test reads is not listed in both `paths`
blocks, the test fails, so source pinning and CI trigger conditions cannot be merged out of sync.

### 5.5 When bumping the detection-test tool pins

The detection tests run `sigma-cli`, the SigmaHQ validator plugin (`pySigma-validators-sigmahq`), and
the Suricata image at fixed versions (the defaults in each `run.sh`, overridable via environment
variables). Bumping these pins can introduce **tool-side drift** rather than upstream-source drift. In
particular, the SigmaHQ validator adds new convention checks with each release, so
`detections/tests/sigma_lint/run.sh` may surface new issues in red. When that happens, bring the rules
in line with the new convention, or — if the convention does not fit a standalone rule set — record
the reason and add it to the exclusion list in
[`detections/tests/sigma_lint/validators.yml`](detections/tests/sigma_lint/validators.yml). If a
backend plugin changes its support, the `sigma_backends` test gives the same signal.

---

## 6. Finishing with build and test verification

After applying and translating, verify the backend and frontend per the
[development environment procedure in CONTRIBUTING.md](CONTRIBUTING.md#development-environment).
If you do not have Go locally, you can run the same thing under Docker.

```bash
docker run --rm -v "$PWD":/src -w /src \
  -v artexko-gomod:/go/pkg/mod -v artexko-gocache:/root/.cache/go-build \
  golang:1.26 sh -c 'go build ./... && go vet ./... && go test ./... -count=1'
```

When you translate a user-facing string, keep (or add) a regression test that asserts the English
string, so that if a later upstream change pulls Chinese back in, the test catches it. Always do
translation verification with a capable (frontier-class) model. Low-cost, small models can revert
their output to the original language, so you must not judge whether a translation applied from
their output alone.

---

## 7. Base-update record

Once you have applied an upstream change and finished verifying it, **update the base commit value in
section 3 of this document to the new upstream commit** and include that change in the same commit or
a following one. Doing so lets the next maintainer confirm "how far things have been applied" in this
one place.

Commit messages follow the [commit-message rules in CONTRIBUTING.md](CONTRIBUTING.md#commit-messages)
and are written in English. For example, an upstream-sync commit is written like this:

```
chore(upstream): apply d003372..b55ceb1 (intercept token metering) + translate new UI strings
```

---

## 8. Review and verification rules of thumb (common pitfalls)

Here are two pitfalls maintainers repeatedly fall into when checking upstream applies, translations,
and documentation improvements. Both are cases where "the checking method itself is wrong, so you
mistake something healthy for broken," so they are fixed here as rules of thumb to prevent unnecessary
reverts.

### 8.1 Check the repository's CI status by specifying the repository

This repository is a fork of upstream ARTEX, so the local `git remote` has both `origin`
(jiwoochris/artex-global) and `upstream` (Autumn-27/ARTEX) registered (see section 3). In this state, if
you do not specify a repository in a `gh` command, `gh` **picks the upstream repository as the
default** and shows you run results from upstream, which does not have our workflows. You can then see
upstream CI green and **mistakenly think our CI passed**, or judge our workflows (`ci.yml`,
`detections.yml`) as "HTTP 404 ... not found" by mistake.

So when checking CI, always name the repository explicitly.

```bash
gh run list -R jiwoochris/artex-global --workflow ci.yml --limit 5
gh run list -R jiwoochris/artex-global --workflow detections.yml --limit 5
```

Once set, you can make `gh` default to our repository even when you omit `-R`. Note, however, that
this setting is a **local gh setting** and is not committed to the repository, so you must set it
again on a new machine or a new checkout.

```bash
gh repo set-default jiwoochris/artex-global
gh repo set-default --view   # check that jiwoochris/artex-global shows up
```

### 8.2 Check external links in documents with GET, like a browser

Section 7 of the defense guide ([`docs/defense.md`](docs/defense.md) ·
[`docs/defense.md`](docs/defense.md)) carries links to Korean official channels (boho.or.kr,
fsec.or.kr, pipc.go.kr). When checking whether these links are alive, using only `curl -I` (a HEAD
request) or the default User-Agent will **mistake a healthy link for a broken one**. Korean public and
security agency sites refuse a simple check for three reasons.

- **They reject HEAD requests.** For example, fsec.or.kr returns 400 to `curl -I` (HEAD).
- **They block the default `curl` User-Agent.** fsec.or.kr and pipc.go.kr return 400 even to GET
  requests sent with the default UA (they return 200 when sent with a browser UA).
- **They redirect to a different address.** pipc.go.kr redirects twice, from `www.pipc.go.kr` to
  `pipc.go.kr/np/`, so if you do not follow redirects you miss the final status.

So check links **with a browser User-Agent, with GET, following redirects**.

```bash
UA='Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/140.0 Safari/537.36'
for u in https://www.boho.or.kr https://www.fsec.or.kr https://www.pipc.go.kr; do
  curl -sS -L -A "$UA" -o /dev/null -w "$u -> %{http_code} %{url_effective}\n" "$u"
done
```

A final status code of 200 means the link is valid. If the status code comes back 400 or 403, first
suspect that the link is not broken but that **your checking method was blocked by the server's access
policy**, and re-check by eliminating factors one at a time: HEAD, the default UA, and not following
redirects. (As of the 2026-10-06 check, all three links return 200 with the method above, with
pipc.go.kr returning 200 after two redirects.)

This manual procedure is automated as-is by `scripts/check-external-links.py`. It gathers the external
links outside code fences and inline code from every tracked `.md` (excluding reserved and placeholder
hosts), checks their status with a browser UA, GET, and redirect-following as above, and retries on
network errors, 5xx, and 429 to separate transient flakes from real outages. It sorts results into four
classes: OK (2xx/3xx) · RESTRICTED (401/403/405/429 — the host is alive, only the checking method is
blocked) · ALLOWED (a known upstream-inherited dead link we cannot fix, listed in
`scripts/external-links-allowlist.txt`) · DOWN (404/410/5xx/connection error — likely broken).

- Preview the targets without the network: `python3 -I scripts/check-external-links.py --list`
- Release/periodic check (exits non-zero on a newly broken link): `python3 -I scripts/check-external-links.py --strict`

External-link liveness is flaky, so it is **not a merge gate**. Instead the non-blocking
[`external-links`](.github/workflows/external-links.yml) workflow runs `--strict` every Monday and on
manual dispatch, turning red when a DOWN not on the allowlist newly appears. Dead links inherited by
upstream-inherited content (for example a vanished contributor account credited by the upstream changelog) are
ones we cannot fix, so they go on the allowlist with a reason and are excluded from the strict check.

---

## 9. The release pipeline

Pushing a version tag (`v*`) makes [`.github/workflows/release.yml`](.github/workflows/release.yml)
build binaries for five platforms and, when a condition is met, a multi-architecture Docker image.
This fork has published stable release tags (`v0.3.15-global.1`, `v0.3.15-ko.1`), so this workflow has run. This section records
what the pipeline assumes and produces, and whether those assumptions match the current repository
structure. Because pushing a tag creates a GitHub Release on the public repository, cut a release only
after the publishing decision is made.

### 9.1 How to cut a release

Pushing a tag that starts with `v` fires the workflow.

```bash
git tag v0.3.15
git push origin v0.3.15
```

### 9.2 What the pipeline does

The workflow is split into four jobs.

- **frontend.** Statically exports the frontend once (`web/out`) and uploads that output as the
  `web-dist` artifact. The binaries job below downloads and reuses this output per target.
- **binaries.** Cross-compiles five targets (linux amd64/arm64, darwin amd64/arm64, windows amd64) and
  packages a zip per target. On the linux amd64 binary it runs an `artex -h` smoke test to confirm the
  binary actually runs.
- **release.** Gathers all zips, generates a `SHA256SUMS` checksum file, and creates a GitHub Release
  with the zips and the checksum attached.
- **docker.** Takes the linux binaries cross-compiled by binaries, builds a multi-architecture
  (amd64/arm64) image, and pushes it to GitHub Container Registry as `ghcr.io/jiwoochris/artex-global`
  with the release tag and `latest`. It logs in with the workflow's built-in `GITHUB_TOKEN` (job
  permission `packages: write`), so no extra secrets are needed.

### 9.3 Do the build assumptions match the repository structure

The pipeline runs on the following three assumptions, and all three were confirmed to match the
current repository structure by reproducing the binaries job locally.

- **Frontend embed.** The binaries job receives the `web-dist` (the contents of `web/out`) uploaded by
  the frontend job into `server/webui/dist`, and `//go:embed all:webui/dist` in `server/webui_embed.go`
  embeds that location into the binary. The binaries job therefore does not rebuild the frontend; it
  calls [`build.sh`](build.sh) with `ARTEX_SKIP_FRONTEND=1`.
- **Binary and package paths.** `build.sh --target <os>/<arch>` produces the `dist/artex-<os>-<arch>/artex`
  binary and a zip package under `dist/`. The zip contains the binary together with a start script
  (`start.sh` on Linux/macOS, `start.bat` on Windows), `skills/`, `config.example.json`, and
  `README.md`.
- **Copying the binary into the Docker image.** The binaries job uploads the linux binary separately as
  the `bin-linux-<arch>` artifact, and the docker job receives it as `dist/<arch>/artex`. The
  `COPY dist/${TARGETARCH}/artex` in [`Dockerfile`](Dockerfile) picks up that path via the `TARGETARCH`
  that buildx fills in per platform during a multi-architecture build. [`.dockerignore`](.dockerignore)
  does not exclude `dist/`, so the binary is included in the build context.

### 9.4 The Docker image namespace

Images are published to `ghcr.io/jiwoochris/artex-global`, a namespace this fork owns, and
`docker-compose.yml` pulls that image (decided 2026-10-11, `work/DECISIONS-FOR-JIWOO.md`, item 8).
Upstream's `autumn27/artex` has been taken down from Docker Hub and this fork has no push access to
it, so it is no longer used. A GHCR package may be created as private on its first publish, so after
the first release check in the package settings that it is public; if it is private,
`docker compose pull` fails with an authentication error.

### 9.5 Verifying locally without a tag

To check only the pipeline assumptions without cutting a public release, reproduce the binaries job
locally. If you do not have Go locally, you can run the same thing under Docker.

```bash
# 1) Static frontend export (corresponds to the frontend job in release.yml)
cd web && npm ci && npm run build:static && cd ..
# 2) Place it where the binaries job receives the artifact
rm -rf server/webui/dist && mkdir -p server/webui/dist && cp -a web/out/. server/webui/dist/
# 3) Build one target with the same environment as the binaries job
docker run --rm -v "$PWD":/app -w /app \
  -e ARTEX_SKIP_FRONTEND=1 -e ARTEX_SKIP_NPM_CI=1 \
  -e ARTEX_COMPRESS=0 -e ARTEX_PACKAGE=1 -e ARTEX_PACKAGE_DIR=dist \
  -e ARTEX_BUILD_VERSION=v0.0.0-local \
  golang:1.26 bash -c 'apt-get update && apt-get install -y zip && ./build.sh --target linux/amd64'
# 4) Confirm the outputs: dist/artex-linux-amd64/artex · dist/*.zip · dist/SHA256SUMS
```

`dist/artex-linux-amd64/artex` is a statically linked ELF, and given `-h` it prints usage and exits
with code 0. This is the behavior the binaries job's smoke test confirms. Build outputs
(`dist/`, `server/webui/dist/`) are not committed to the repository (they are excluded by
`.gitignore`).
