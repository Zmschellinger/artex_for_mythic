# ARTEX `/btw` Side Questions

Regular chat, a task's MainAgent, and Workers spawned directly by the current task each support side questions separated from the main conversation. Typing `/btw <question>` in the main input submits a side question; entering `/btw` with no content, or pressing the "side question" button, opens the side-question history. On desktop it renders as a resizable sidebar; on mobile, as a drawer.

Side-question answers are generated from a snapshot of the agent context taken when the question was submitted, and support streaming display, follow-up questions, stop, and clear. Closing the panel, refreshing the page, or dropping the SSE connection does not cancel the model request. Stop affects only the single side question currently in flight; clear cancels side questions and deletes the side-question history while leaving the main-context snapshot intact.

## Scope of the implementation

Implemented with Go, norma v0.3.7, Next.js, and the existing Markdown, ResizablePanel, Drawer, and AlertDialog components; norma sources were not modified and no dependency was added for side questions. The Planner, Workers inherited from other tasks, and promotion of tool-type subtasks are out of scope.

```mermaid
flowchart LR
    A[Main agent QueryDeps] --> B[Real Provider binding]
    B --> C[Immutable structured snapshot]
    B --> D[Main agent's normal tool loop]
    C --> E[(PostgreSQL latest snapshot)]
    E --> F[Snapshot + recent successful side Q&A + question]
    F --> G[SideQuestionService single Provider request]
    G --> H[(Independent side-question history and usage)]
    H --> I[Accumulated-response SSE / side-question panel]
```

- `capture.go` marks main-loop requests only via `Options.Deps.CallModel` and `CallModelSync`. Provider decorators sit inside the individual model — after the routing pool has chosen a model — so they record the actually selected model. Compaction requests and summary requests never overwrite the snapshot.
- A snapshot is published when a request starts, when the model finishes responding, and when the run reaches a terminal state. Half-finished responses mid-generation are never published. Tool calls keep their pairing through norma's `MessagesForAPI`, and tool results enter the snapshot at the next main model request or at a terminal run state. If streaming is interrupted, the last valid boundary is kept.
- The snapshot preserves structured messages, the system prompt, tool definitions, and generation parameters via a deep JSON copy. Model inference never holds a snapshot lock or a database transaction.
- `SideQuestionService` calls an individual Provider. It first builds a side-question summary when needed, and the final response retries at most once with a reduction, only when the context first exceeds the limit and nothing (text or tool calls) has been emitted yet. It does not create a new agent session, does not touch the tool executor, main transcript, activity stream, or task graph, and does not go through the task's model-failover chain. Responses keep tool definitions for compatibility with the existing structured tool context; summary requests are given no tools. Newly returned tool calls have no execution path.
- At most one in-flight request per parent session, at most four per service process, and a 120-second per-request timeout. Side questions use an independent cancellation context under the service's lifecycle.
- Side-question requests keep a model-configuration reference plus a summary of non-sensitive identifying information, and fetch credentials from the live configuration at request time. If the configuration was deleted or its identifying fields (model, protocol, address, ...) changed, the user is asked to run the main agent first to refresh the snapshot. Tests do not change the product's default model.

## Persistence and recovery

`db/schema.sql` automatically creates the `side_question_sessions` and `side_question_requests` tables. The former stores the parent resource, the latest snapshot, run number, version, and cleanup version; the latter stores the question, accumulated response, status, model, snapshot time, usage, event ordinal, and page ordinal.

The parent session key is either a conversation ID or the triple (task ID, exploration ID, intent ID). Workers do not use reusable run-slot names.

Snapshots are merged per parent session and flushed at most once every 250 ms, and the database compares `(run_id, version)` so an older version can never overwrite a newer one. The selected snapshot is persisted once more immediately before a side question is submitted. On success the large in-memory snapshot is released; on failure, versions not yet recorded are retained. Accumulated response text is written at most once every 250 ms as streaming events arrive, and immediately on terminal states, with a limited number of retries on database errors.

At service start, requests previously left in `running` state are marked `interrupted`; partial responses and usage already stored remain as-is, and requests are never re-executed automatically. The most recently successfully saved context is immediately usable for the next question. If an old session has no snapshot, the user is asked to run the main agent first; the context is never reconstructed from UI activity history.

The clear operation increments the cleanup version and deletes requests, and a conditional update prevents late-arriving callbacks from writing back. Physically deleting a parent resource is left to foreign-key cascades; logically deleting a Worker deletes the side-question data in the same transaction and rejects snapshots that arrive afterwards. Archiving a task first blocks new requests, waits for the main flow to stop, cancels side questions, and waits for the database to reflect that. The archive format is v3, compatible with v1 and v2, which have no side-question tables.

History is stored losslessly and returned newest-first, at most 20 items per page over an ordinal cursor. Model requests re-attach at most the 20 most recent successful raw Q&A pairs, capped to the token budget; older Q&A is kept as a separate rolling summary. When the main context exceeds the budget, only the old portion of the side-question copy is summarized, keeping recent structured tool calls and their results. Summaries, preparation progress, and usage all live inside the same concurrency, cancellation, and 120-second timeout rules. See [CONTEXT_BUDGET.md](CONTEXT_BUDGET.md) for details.

## HTTP contract

The following paths serve as `{parent}`, following the existing authentication and resource validation as-is.

- `/api/conversations/{id}`
- `/api/tasks/{id}/chat`
- `/api/tasks/{id}/intents/{iid}`

Per-request behavior:

- `GET {parent}/side-questions?before={ordinal}` returns `items` sorted newest-first, along with the in-flight run state (`current`), snapshot metadata (`snapshot`), and the next cursor (`next_cursor`). A zero cursor means the newest page or no further pages.
- `POST {parent}/side-questions` takes JSON of the form `{ "question": "...", "client_request_id": "UUID" }`. For a new request it returns 202 with the request object; if the ID and question match an existing one, it returns the existing object with 200.
- `DELETE {parent}/side-questions` cancels and clears the parent session's side-question Q&A.
- `GET /api/side-questions/{requestID}/events` streams `snapshot` SSE events where `id` is an increasing ordinal and `data` is the full accumulated request object. On clear it emits `cleared`.
- `POST /api/side-questions/{requestID}/cancel` explicitly cancels the request; the terminal state can be read from history or SSE.

Questions are limited to 4000 characters. A 409 is returned when no snapshot exists, the model configuration changed, the same parent session has one in flight, or the idempotency ID collides; 429 when the global concurrency cap is hit. SSE connections always send the accumulated state first, so clients never depend on previously received text fragments. The frontend merges responses by request ID and ordinal and discards stale callbacks when switching or clearing the parent session.

## Validation and references

Automated checks, live model usage, and known limitations are documented in [VALIDATION.md](VALIDATION.md).

The independent-request approach references [Grok CLI's side-question.ts (pinned commit)](https://github.com/superagent-ai/grok-cli/blob/fb97af83f06dca873281d60168430f06c8de6324/src/utils/side-question.ts) and the execution isolation references [OpenCode (pinned commit)](https://github.com/anomalyco/opencode/tree/b3f1a96c6dd7adeb28b36dd11add1998fc84d67b). ARTEX uses norma's structured messages for context and does not stitch text together from frontend logs.
