# Side-question long conversations and the context budget

Revised 2026-09-11. The previous implementation treated the request JSON's character count as the token count and inherited the main task's 32K output reservation, so contexts rich in HTML, JS, and tool results could reject legitimate side questions up front.

## Comparison with open-source implementations

- [Grok CLI side-question context](https://github.com/superagent-ai/grok-cli/blob/fb97af83f06dca873281d60168430f06c8de6324/src/agent/agent.ts#L739): excerpts fragments from the most recent user/assistant text, with a character budget of about 2000 characters and at most 400 characters per item. This path keeps no continuous side-question Q&A history.
- [Grok CLI independent request](https://github.com/superagent-ai/grok-cli/blob/fb97af83f06dca873281d60168430f06c8de6324/src/utils/side-question.ts): a separate cancellation signal. When the model supports it, the output cap is 2048 tokens. No tools are provided.
- [Grok CLI main-session compaction](https://github.com/superagent-ai/grok-cli/blob/fb97af83f06dca873281d60168430f06c8de6324/src/agent/compaction.ts): estimates tokens, keeps recent content, folds new content into the previous summary, and handles truncation across turn boundaries.
- [OpenCode session compaction](https://github.com/anomalyco/opencode/blob/b3f1a96c6dd7adeb28b36dd11add1998fc84d67b/packages/core/src/session/compaction.ts): estimates the whole request, reserves output and buffers, adds a rolling summary over recent content, and sends a tool-less summary request. This implementation defaults to a recent-content budget of 8000 and a summary output cap of 4096 tokens.
- [OpenCode overflow recovery](https://github.com/anomalyco/opencode/blob/b3f1a96c6dd7adeb28b36dd11add1998fc84d67b/packages/core/src/session/runner/llm.ts): attempts overflow recovery only when assistant output has not started yet, and a post-recovery call never re-enters the same overflow-recovery path.

ARTEX took from these the independent output budget, recent content plus rolling summary, and bounded recovery. norma v0.3.6's structured messages and tool pairing are kept as-is; Grok's text-excerpt approach was not adopted, and OpenCode's main-session compaction events are not recorded into the ARTEX main transcript.

## Request budget and execution

- Messages estimate UTF-8 bytes per content block the way norma does, plus a 4/3 safety factor. The system prompt, tool schemas, and message-wrapping overhead are added on top. This estimate is not the model's exact token count.
- Side-question output is capped at 8192 tokens by default and never exceeds an output limit already set in the main configuration. The service environment variable `ARTEX_BTW_MAX_OUTPUT_TOKENS` can set the cap in the 256-32768 range; it changes neither the product's default model nor the main task's parameters.
- The input budget is the context window minus the output cap and a safety margin, defaulting to the platform default of 200K when the window size is unknown. The safety margin is 5% of the window, with a floor of 128 and a ceiling of 8192 tokens.
- Successful Q&A is replayed in ascending ordinal order, at most 20 pairs at a time. Raw text is kept for at most 20 pairs, with a token budget of at most 1/4 of the input budget and never more than 16K.
- Q&A beyond the budget is folded into a rolling summary. The summary carries provenance and the context point-in-time. Past assistant answers are not the same as fresh tool evidence, so on conflict the newest main snapshot wins.
- If the main context is still too long, only the copy's older messages are summarized and recent content up to 8K tokens is kept. The cut point never splits a tool call from its result. A single pair that is too large goes into the summary whole.
- Summary input is split safely by UTF-8 against the window actually remaining, with an output cap of 2048 tokens. Empty summaries, truncated responses, tool calls, and summary-budget overruns are never written to the cache. A single side question makes at most 12 summary calls, all under the same 120-second timeout. On reaching the cap it fails explicitly rather than looping.
- When the model returns a context overflow for the first time and nothing (text or tool calls) has been emitted yet, it retries at most once after reducing further. If the estimated size does not shrink, recovery stops immediately. Any other model error or partially streamed output does not trigger this recovery.
- All usage already metered — including summaries, failed attempts, and the point of cancellation — accumulates onto the same side-question request. When the Provider returns no usage, only a zero is recorded; estimates are never dressed up as actual usage.

## Persistence and UI

`side_question_sessions.memory` stores the old Q&A summary, the applied ordinal, and the main-context summary cached per snapshot identity. `side_question_requests.context_info` stores the preparation stage, the number of pairs actually re-attached, summary usage, and budget estimates.

A summary is stored only when the original request is still running and the cleanup version matches. Clearing wipes the cache too, and late writes cannot resurrect already-cleaned data. A new snapshot does not reuse the previous snapshot's summary. Summary fields are stored with v3 task archives; restoring an older v3 missing the fields fills them with empty objects, and v1/v2 stay compatible.

POST accepts and returns the request first; preparation and compaction run in the background and hold no admission lock or database transaction. SSE and the history view show the preparation, Q&A replay, copy-compaction, and response stages. A compaction failure is stored as that side-question request's failed terminal state. The frontend keeps the error, restores the draft of the failed question, and does not cover the input with a persistent notification. History polling no longer clears submission errors.

## Validation record

- Replay of 19/20/21/50 pairs, preservation of old conclusions beyond 20 pairs, and summary-cache reuse after restart: automated pass.
- Very long Chinese answers and code contexts, request budget splitting, tool pairing, snapshot immutability, and cache invalidation on new snapshots: automated pass.
- Summary failure/cancellation/truncation/over-length/tool returns, clear races, call caps, exactly-one overflow recovery, and no partial-stream retry: automated pass.
- Pagination on a standalone PostgreSQL, restarts, v1/v2/v3 archives, archive restore of the summary cache and budget metadata, older v3 without the new fields, and 20 parent sessions sharing four concurrency slots: pass.
- Go candidate-service build, frontend TypeScript check, Biome check on the modified components, and a Next.js production build in an isolated directory: pass.
- Verified Q&A cleanup stages, summary-scope notice, draft recovery after failure, absence of persistent error notifications, absence of horizontal overflow, and absence of console errors at 1280x720 and 390x844 using a standalone UI fixture in the embedded browser. Temporary fixtures were removed.
- Replaying an existing local Worker snapshot read-only, the new budget checks passed. For example, Worker #3's 293085-character snapshot is no longer wrongly rejected by local character counting. This item involved no external model calls.
- A live conversation test attempted this round — sending a private Worker snapshot to Grok — was declined by the automatic approval review and never ran, so it does not count as a pass.
- At the user's request the local backend was restarted at 2026-09-11 00:37, using the original database, data directory, and login settings. The SHA-256 of the executable and the candidate binary matched, and `/api/health` on both the backend and the frontend proxy returned healthy.

Validation commands (isolated test DB only):

```sh
go test -race ./sidequestion ./db ./server -run 'TestSide|TestCheckpoint|TestSnapshot|TestBuildRequest|TestService|TestMainSide|TestTaskArchive' -count=1
go build ./cmd/artex
npx tsc --noEmit
npm run build -- --webpack
```

The frontend production build used an isolated copy so the in-progress preview's `.next` was not overwritten. The candidate service lived at `/private/tmp/artex-btw-budget-candidate` and was copied to `/private/tmp/artex-btw-preview/artex` to run. The original binary was backed up as `artex.before-context-budget` in the same directory.
