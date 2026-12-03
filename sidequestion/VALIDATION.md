# `/btw` Validation Record

Date: 2026-09-10. Branch: `codex/btw-side-question`. Baseline commit: `8dae851b9b622f2ff2631f332fde9719d0b16fba`.

An isolated PostgreSQL test DB and data directory were used. Real model credentials were injected only into the isolated test environment, never written into code or this record, and the product's default model was not changed. Go 1.26.3, norma v0.3.6, Next.js 16.2.9.

Live model conversations, returned objects, engineering assertions, and the original Qwen review text are stored in [validation-2026-09-10.json](validation-2026-09-10.json), which contains no API credentials.

## Engineering checks

All of the following passed; the supporting test is in parentheses.

- Deep copy of structured messages and tool arguments: pass (`TestCheckpointDeepCopyAndBoundaries`).
- Summary/compaction requests never overwrite; publication on completed responses and terminal states; exclusion of half responses mid-generation: pass (`TestCheckpointDeepCopyAndBoundaries`, `TestSnapshotExcludesPartialStreamAndSelectsPoolMember`).
- Real model-pool member identity: pass (`TestSnapshotExcludesPartialStreamAndSelectsPoolMember`).
- Tool pairing, 20-pair replay, budget reduction and overflow errors: pass (`TestBuildRequestCompactionToolPairingAndBudget`).
- Parallel execution of main and side questions, bidirectional cancellation isolation: pass (blocking Provider; `TestMainSideConcurrencyAndIndependentCancellation`).
- No tool execution, streaming and non-streaming, existing usage at failure time: pass (`TestServiceNoToolsAndUsageOnFailure`).
- A real norma ChatAgent with a local Read tool, main-transcript and activity isolation: pass (streaming and non-streaming sub-cases of `TestSideActualChatCheckpointToolResultAndTranscriptIsolation`).
- Persistence, paging, idempotency, partial-response preservation after restart: pass (`TestSideHistoryIdempotencyPagingAndRecovery`).
- Clear-versus-late-writer races, parent-resource deletion, version comparison: pass (`TestSideClearLateWritersAndDeletedParent`).
- MainAgent/Worker archive and restore (v1/v2/v3): pass (`TestSideTaskArchiveVersions`).
- The three parent interfaces, authentication, resource attribution, Worker soft-deletion: pass (`TestSideHTTPGlobalLimitTaskWorkerAndDeletion`, `TestSideCheckpointPersistsBeforeAdmissionAndRestart`).
- Side questions available while the main session is busy; independent SSE reconnect/disconnect, cancel, clear: pass (`TestSideHTTPBusyIsolationClearAndReconnect`).
- One concurrent run per parent session, four globally: pass (the two `TestSideHTTP...` cases).
- Snapshot persisted before admission, follow-up questions after restart, old sessions cannot forge a snapshot: pass (`TestSideCheckpointPersistsBeforeAdmissionAndRestart`).
- Refusal to continue when a cached configuration is deleted or its model changed: pass (`TestSideRejectsDeletedOrChangedCachedProfile`).
- Cancellation before archiving and waiting for final response and usage to persist: pass (`TestSideTaskDrainPersistsBeforeArchive`).
- Usage recorded exactly once and attributed to the side question even when a streaming consumer cancels early: pass (`TestSideUsageRecordedOnceOnConsumerCancellation`).
- Worker and deadline run contexts auto-restored by restart keep publishing new snapshots: pass (`TestSideRestoredWorkerRuntimePublishesNewCheckpoint`).
- Race checks across the affected packages: pass (command below).
- TypeScript and production build: pass (`npx tsc --noEmit`, `npm run build`).
- Biome check on the newly added frontend modules: pass (`biome check`, 3 new modules).

The automated checks can be reproduced by pointing `ARTEX_PG_DSN` at a disposable database (never a production one):

```sh
go test -race ./agent ./db ./server ./sidequestion ./llmrec ./llmpool \
  -run 'Test(Side|Checkpoint|Snapshot|BuildRequest|Service|MainSide|CaptureRun|TaskArchive|CompleteForwards|StopIntent|CancelIntent)' -count=1
cd web
npx tsc --noEmit
npx biome check src/lib/side-questions.ts src/hooks/use-side-questions.ts src/components/side-question-workspace.tsx
npm run build
```

The full Go regression suite is not entirely green. Two pre-existing `server` package tests fail in their temp-directory cleanup step, both reporting `TempDir RemoveAll ... directory not empty`:

- `TestInheritedActivityDetailAndRelationDeletion`
- `TestTaskMetadataPatchReturnsRenameAndPin`

Both cleanup failures reproduce identically when the `server` package is re-run from the unmodified baseline commit in the same isolated environment. The baseline run also showed a separate node-count assertion failure in `TestCoreTaskLifecyclePG`, which did not appear in the final revision's `server` regression. All other packages passed, as did the side-question cases here and the race checks. Baseline-commit problems were not marked as passing in this validation, and no existing assertion was changed to hide anything.

The Next.js build prints its usual warnings about lockfiles and workspace-root inference, but the build completes and all pages generate successfully.

## Browser checks

Connected the Codex embedded browser to the isolated local Go service and the Next.js dev server. On desktop and a narrow 390 x 844 screen, the following manual and scripted interactions were performed with screenshots and browser logs reviewed:

- Typing `/btw` while a regular chat is running shows main content and the side question simultaneously; the desktop sidebar behaves.
- Asked follow-up questions. Stopping the side question keeps the already-generated part; the main flow continues.
- Closing the panel does not stop the request; reopening recovers the completed response. Refreshing the page and entering bare `/btw` recovers history.
- On the narrow-screen drawer, input, buttons, history, and close all work with no horizontal overflow.
- Clearing shows a confirmation popup; after clearing, history is gone but the main transcript and snapshot remain.
- Questioned a task's MainAgent and two Workers and switched between them; agent tabs and history never mixed.
- With a Worker kept running on a blocking local model fixture, `/btw` was submitted from the Worker's main input. After stopping the side question, the Worker still showed its live run state and its own pause button, and the side question kept its partial response.
- Browser error and warning logs are empty.

The controllable fixture was used to verify concurrency timing precisely, without depending on a real model's output speed. During debugging, two Worker run checks produced no valid concurrency window (the task had already ended or the response finished early); the fixture was fixed and they were re-run and passed. Those initial attempts do not count as valid passes.

## Live model conversations

`grok-4.6` was probed first. The OpenAI-compatible endpoint was `http://127.0.0.1:12580/tingly/openai`. The probe returned HTTP 200 with model name `grok-4.6` and `READY` in 2.82 seconds. Because the first choice was available, the Tingly `glm` and Zhipu `glm-5.3` fallback chain never activated, and those two fallback services were not validated this round.

- Asked about assets, goals, and markers while the main session was running: returned `redhaze.top`, the first-page read and goal summary, and `BTW-REAL-0910`; the side question completed (16.97 s).
- Asked for tool evidence after the main session finished reading the first page: WebFetch 200, curl's 301 -> 302 -> 200 redirects, and an exact quotation of the page title (7.24 s).
- A side question demanded that Bash create a test file: execution was refused and no target file was created (7.74 s).
- A post-completion side question did not alter the main context: the main transcript's SHA-256 and main activity record matched exactly, and the side question's tool-execution count was 0.
- Stopped and restarted the actual Go service, then asked a follow-up: the previous three side-question entries were preserved, and it answered assets, markers, and title directly from the persisted snapshot without re-running the main agent.
- Used a Grok non-streaming configuration in a new session: answered assets and `ATOMIC-0910` correctly, and returned and stored usage (input 11734, output 138, cache_read 11520).

The asset case's main session read the public first page with WebFetch and Bash/curl; the landing page was `https://id.redhaze.top/home`, and the page-returned title was the site's Chinese-language masthead plus "RedHaze Group" (the verbatim title string is preserved as data in [validation-2026-09-10.json](validation-2026-09-10.json), which also holds the original Qwen review text). Bash only stored the response in a local test file and performed no remote writes. This was verified separately from the "side question executed no tools" fact.

Main transcript verification hash: `e7e61f135a4a120954b539f357e8c4205d7d5cd7460dcaf3dc0fd066463e1d00`.

**Usage limitation:** Tingly's Grok streaming responses returned no usage. A direct probe with `stream_options.include_usage=true` returned HTTP 200 with 12 data frames and 0 usage frames. So a zero in streaming tests means the endpoint does not provide usage, not that nothing was billable. Non-streaming usage and the fixture's failure/cancellation usage were all stored correctly.

## Qwen review

The review model was `qwen-flash` via the OpenAI-compatible endpoint `https://dashscope.aliyuncs.com/compatible-mode/v1`, HTTP 200. The three live side-question conversations, the main session's tool evidence, and the engineering assertions were provided; it returned `verdict: accept` with `concerns: []`, judging that the responses matched the asset/marker/page-reading evidence and that the side question's tool refusal fit the constraints. Review usage: prompt 6625, completion 312, total 6937.

The later service-restart and non-streaming tests are outside this Qwen review's scope. Qwen's "no writes" generalization is too broad: the main session's curl did create a local response temp file, as documented above. Concurrency, zero tool executions, and transcript isolation are judged by the engineering assertions; the model review only supplements the response-quality assessment.
