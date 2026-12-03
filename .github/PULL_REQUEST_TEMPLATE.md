<!--
  This PR template is specific to artex-global (the ARTEX global edition).
  Please read CONTRIBUTING.md first for the contribution policy and the localization principles.
-->

## Summary

<!-- Describe what you are changing and why, in one or two sentences. -->

## Change type

<!-- Put an x in the items that apply. -->

- [ ] Bug fix (`fix`)
- [ ] Feature (`feat`)
- [ ] Documentation (`docs`)
- [ ] Localization / translation (`i18n`)
- [ ] Refactoring / cleanup (`refactor` / `chore`)
- [ ] Other:

## Related issues

<!-- e.g. Closes #123 -->

## How you verified it

<!-- Describe what you ran yourself, and with which command, to confirm the change. Attaching the result logs helps. -->

- [ ] Go changes: `go build ./...` · `go vet ./agent/` · `go test ./agent/` pass
- [ ] web changes: `npm run check` · `npm run build` pass
- [ ] UI changes: screenshot attached

## Language checklist

<!-- This repository is English-only end to end (policy change 2026-11-25; see MAINTAINING.md). -->

- [ ] All prose (comments, prompts, seeds, docs, UI strings, test descriptions) is in English; the repo-wide gate `python3 -I scripts/check-repo-english.py` passes, and any change to `scripts/english-allowlist.txt` only removes entries.
- [ ] Commands, payloads, code, URLs, and log originals stay verbatim; deliberate unicode test input is expressed as `\uXXXX` escapes.
- [ ] UI strings are not hard-coded; I added them under the same key to every `web/messages/*.json` locale file (the catalogs collapse to `en.json` later in the conversion).

## Authorized-use confirmation

- [ ] This change does not encourage use beyond the [authorized scope](../README.md)
      or applicable law. I performed verification only on targets I own or am
      authorized to test, or in a local isolated environment.
- [ ] I did not include test or scan output in the commit.
