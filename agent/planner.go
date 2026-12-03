package agent

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"sync"

	"github.com/Autumn-27/artex/db"
	"github.com/Autumn-27/artex/intercept"
	"github.com/Autumn-27/norma/agentcore"
	"github.com/Autumn-27/norma/llm"
	"github.com/Autumn-27/norma/permission"
	actool "github.com/Autumn-27/norma/tool"
	"github.com/Autumn-27/norma/transcript"
)

// Planner is the event-driven LLM planner (docs §4.3): each time the asset or
// exploration graph changes (debounced), it reads the exploration route, queries
// assets, judges whether the task goal is met, and emits 0..N exploration intents
// into the frontier. It is the sole intent generator.
type Planner struct {
	findingRecorder   FindingRecorder
	prov              llm.Provider
	model             string
	tx                *transcript.Store                      // raw LLM conversation persistence (nil = off)
	window            int                                    // context window in tokens (for compaction)
	windowFn          func() int                             // optional dynamic task-chain minimum
	maxTurns          int                                    // max agent turns per run (0 = unlimited)
	killWork          func(intentID int64) error             // engine callback to terminate a running work (nil = off)
	steerWork         func(intentID int64, msg string) error // engine callback to steer a running work mid-run (nil = off)
	proxyAddr         string                                 // recording proxy for WebFetch (empty = direct)
	proxyCACert       string                                 // recording proxy's CA cert path (HTTPS verify)
	webSearch         WebSearchOpts                          // web_search tool backend selection (off by default)
	workDir           string                                 // shared work dir (surfaced in prompt as artifact-output target)
	injectConstraints func() bool                            // resolver: inject task operation constraints into system prompt? (nil = yes)
	nonStreamingFn    func() bool                            // resolver: use non-streaming (Complete) path? (nil = streaming)
	noaEnabledFn      func() bool                            // resolver: use experimental noa compaction? (nil = off)
	maxTokensFn       func() int                             // resolver: per-reply output cap (nil/0 = send no cap)
	compactor         *Compactor                             // cold-node compaction (§7); nil = disabled

	// todos keeps ONE plan-scratchpad per task (keyed by exploration id) so the
	// planner's multi-step plan survives across wake-ups — each Plan() is a fresh
	// session, but the shared store lets it record a serial exploit chain once and
	// dispatch it step-by-step over rounds instead of front-loading it in parallel.
	todoMu sync.Mutex
	todos  map[int64]*actool.TodoStore
}

func NewPlanner(prov llm.Provider, model, workDir string, tx *transcript.Store, window, maxTurns int) *Planner {
	return &Planner{prov: prov, model: model, workDir: workDir, tx: tx, window: window, maxTurns: maxTurns, todos: map[int64]*actool.TodoStore{}}
}

func (p *Planner) SetCompactionWindowResolver(fn func() int) { p.windowFn = fn }

// SetCompactor wires the cold-node compactor (cold-digest §7). Called each
// planner wake-up to advance the round counter, maintain cold stamps, and
// (off the hot path) fold cold nodes into digests. nil = feature disabled.
func (p *Planner) SetCompactor(c *Compactor) { p.compactor = c }

// SetNonStreaming wires a resolver deciding whether runs use the non-streaming
// model path (true = non-streaming). nil/unset = streaming (default).
func (p *Planner) SetNonStreaming(fn func() bool) { p.nonStreamingFn = fn }

func (p *Planner) nonStreaming() bool { return p.nonStreamingFn != nil && p.nonStreamingFn() }

// SetNoaEnabled wires a resolver deciding whether runs use the experimental noa
// context-compression mechanism. nil/unset = off (built-in compaction). Read per
// run so the settings toggle takes effect without rebuilding the agent.
func (p *Planner) SetNoaEnabled(fn func() bool) { p.noaEnabledFn = fn }

// SetMaxTokens wires a resolver for the per-reply output cap. nil/unset or 0 =
// send no cap and let the endpoint decide. Read per run, like nonStreaming.
func (p *Planner) SetMaxTokens(fn func() int) { p.maxTokensFn = fn }

func (p *Planner) maxTokens() int {
	if p.maxTokensFn == nil {
		return 0
	}
	return p.maxTokensFn()
}

func (p *Planner) compactionWindow() int {
	if p.windowFn != nil {
		return p.windowFn()
	}
	return p.window
}

// SetProxy points the planner's WebFetch at the recording proxy plus the CA cert
// it trusts to verify HTTPS through it (empty addr = direct).
func (p *Planner) SetProxy(addr, caCert string) { p.proxyAddr, p.proxyCACert = addr, caCert }

// SetWebSearch selects the web_search backend for the planner (off by default).
func (p *Planner) SetWebSearch(o WebSearchOpts) { p.webSearch = o }

// SetConstraintInject wires a resolver deciding whether this task's operation
// constraints get injected into the planner system prompt. Read per round so the
// settings toggle takes effect without rebuilding the agent. nil = inject (default).
func (p *Planner) SetConstraintInject(fn func() bool) { p.injectConstraints = fn }

// wantConstraints reports whether constraint injection is enabled (default yes).
func (p *Planner) wantConstraints() bool { return p.injectConstraints == nil || p.injectConstraints() }

// todoFor returns the task's persistent planning todo store, creating it on first
// use. Shared across all of this task's planner wake-ups.
func (p *Planner) todoFor(expID int64) *actool.TodoStore {
	p.todoMu.Lock()
	defer p.todoMu.Unlock()
	s := p.todos[expID]
	if s == nil {
		s = actool.NewTodoStore()
		p.todos[expID] = s
	}
	return s
}

// SetKillWork wires the engine's per-work terminate callback so the planner's
// kill_work tool can stop a single running worker.
func (p *Planner) SetKillWork(fn func(intentID int64) error) { p.killWork = fn }

// SetSteerWork wires the engine's per-work steering callback so the planner's
// steer_work tool can inject a mid-run course-correction into a running worker.
func (p *Planner) SetSteerWork(fn func(intentID int64, msg string) error) { p.steerWork = fn }

// renderPlannerTodos formats the persistent planning todo for injection into the
// wake-up prompt (empty when there are no todos yet — first wake-up).
func renderPlannerTodos(items []actool.Todo) string {
	if len(items) == 0 {
		return ""
	}
	var b strings.Builder
	b.WriteString("\n\n[Your planning todos (persisted across wake-ups, written by you last round)]:\n")
	for _, it := range items {
		mark := map[actool.TodoStatus]string{actool.TodoPending: "☐", actool.TodoInProgress: "▶", actool.TodoCompleted: "✔"}[it.Status]
		if mark == "" {
			mark = "☐"
		}
		b.WriteString(fmt.Sprintf("  %s %s\n", mark, it.Content))
	}
	b.WriteString("Proceed accordingly: dispatch intents only for next steps whose [prerequisite steps are complete / dependent facts already exist]; update the list with TodoWrite (mark steps already satisfied by facts as completed). Do not re-dispatch steps already pending/in_progress on the list.")
	return b.String()
}

// TriggerEvent describes what concretely caused this planning round to fire, so
// the planner looks first at the actual change instead of re-scanning the whole
// overview. Kind:
//
//	"done"    — a worker finished intent IntentID (its output conclusion is fetched).
//	"finding" — a worker reported a finding on intent IntentID (Detail = summary).
//	"goal"    — the human (via the main agent's set_goals) added one OR MORE goals
//	            in a single call (Goals = the newly added goal texts, 1+; set_goals supports batches).
//	"goal_deleted" — the human deleted a goal from the overview's goal management (Detail = deleted goal text).
//	"goal_edited"  — the human edited a goal from the overview's goal management (OldGoal→NewGoal texts).
//	"cancelled" — the human deleted intent IntentID (Detail = deletion reason). The intent is
//	            stopped (not deleted) and the reason is attached to it as a fact.
type TriggerEvent struct {
	Kind     string
	IntentID int64
	Detail   string
	Summary  string   // Kind=="cancelled" only: intent summary captured before deletion (after a hard delete the node no longer exists, so it can't be re-queried)
	Goals    []string // Kind=="goal" only: goal texts added by this set_goals call (one or more)
	OldGoal  string   // Kind=="goal_edited" only: the goal text before the edit
	NewGoal  string   // Kind=="goal_edited" only: the goal text after the edit
	Hints    []string // Kind=="hint" only: hint texts added by this add_hint call (one or more)
}

// renderTriggers spells out the change(s) that fired this round: for a finished
// worker — which intent + its output conclusion; for a finding — which intent +
// what was found. Empty for time/heartbeat wakes. Reads the store (best-effort;
// a blank field never blocks the round).
func renderTriggers(ts *db.ExplorationStore, evs []TriggerEvent) string {
	if len(evs) == 0 || ts == nil {
		return ""
	}
	var b strings.Builder
	b.WriteString("\n\n[The actual changes that triggered this round (read these first, then decide whether to add directions)]:")
	for _, ev := range evs {
		switch ev.Kind {
		case "goal":
			if len(ev.Goals) == 1 {
				b.WriteString(fmt.Sprintf("\n- The human (main agent) added one goal: %s — a new goal to achieve; supplement exploration directions accordingly (if no corresponding intent exists yet).", ev.Goals[0]))
			} else {
				b.WriteString(fmt.Sprintf("\n- The human (main agent) added %d goals: %s — all new goals to achieve; supplement exploration directions for each goal that has no corresponding intent yet.", len(ev.Goals), strings.Join(ev.Goals, "; ")))
			}
		case "hint":
			if len(ev.Hints) == 1 {
				b.WriteString(fmt.Sprintf("\n- The human (main agent) added a strategic hint: %s — it is attached to the exploration graph; adjust/supplement exploration directions accordingly (if no corresponding intent exists yet).", ev.Hints[0]))
			} else {
				b.WriteString(fmt.Sprintf("\n- The human (main agent) added %d strategic hints: %s — all attached to the exploration graph; adjust/supplement exploration directions for each accordingly.", len(ev.Hints), strings.Join(ev.Hints, "; ")))
			}
		case "goal_deleted":
			b.WriteString(fmt.Sprintf("\n- The human deleted this goal: %s — the goal is removed; re-judge the remaining goals/directions accordingly (no need to dispatch intents for it anymore).", ev.Detail))
		case "goal_edited":
			b.WriteString(fmt.Sprintf("\n- The human edited a goal, from '%s' to '%s' — adjust exploration directions per the new goal (stop dispatching original directions that no longer apply).", ev.OldGoal, ev.NewGoal))
		case "finding":
			b.WriteString(fmt.Sprintf("\n- The worker on intent #%d (%s) reported a finding: %s", ev.IntentID, intentSummary(ts, ev.IntentID), ev.Detail))
		case "cancelled":
			// Prefer the Summary captured at deletion time for the intent's content
			// (after a hard delete the node no longer exists; intentSummary can't find it).
			sm := ev.Summary
			if sm == "" {
				sm = intentSummary(ts, ev.IntentID)
			}
			b.WriteString(fmt.Sprintf("\n- Intent #%d was deleted by the user; its content was: %s; the deletion reason was: %s. The intent is deleted (no longer executed); re-plan accordingly.", ev.IntentID, sm, ev.Detail))
		default: // "done"
			b.WriteString(fmt.Sprintf("\n- The worker on intent #%d (%s) finished; output conclusion: %s", ev.IntentID, intentSummary(ts, ev.IntentID), workerOutput(ts, ev.IntentID)))
			if fids := factIDsYielded(ts, ev.IntentID); fids != "" {
				b.WriteString(fmt.Sprintf("; fact ids newly produced by this intent: %s ", fids))
			}
		}
	}
	b.WriteString("\n(Full details can be re-queried via node_detail / get_worker_output / list_findings.)")
	return b.String()
}

// factIDsYielded lists the fact ids an intent produced this run as "#12, #15", so the
// planner can jump straight to the round's incremental facts. Empty (best-effort) when
// the intent yielded no facts or the lookup fails.
func factIDsYielded(ts *db.ExplorationStore, id int64) string {
	ids, err := ts.FactsYielded(id)
	if err != nil || len(ids) == 0 {
		return ""
	}
	parts := make([]string, len(ids))
	for i, fid := range ids {
		parts[i] = fmt.Sprintf("#%d", fid)
	}
	return strings.Join(parts, ", ")
}

// intentSummary reads an intent node's one-line summary (best-effort, "?" on miss).
func intentSummary(ts *db.ExplorationStore, id int64) string {
	n, err := ts.GetNode(id)
	if err != nil || n == nil {
		return "?"
	}
	var p map[string]any
	if json.Unmarshal(n.Payload, &p) == nil {
		if s, ok := p["summary"].(string); ok && s != "" {
			return s
		}
	}
	return "?"
}

// workerOutput returns the finished worker's conclusion for an intent — the last
// 'result' (else 'text') activity's full detail, truncated. Same source get_worker_output uses.
func workerOutput(ts *db.ExplorationStore, id int64) string {
	acts, _, err := ts.ActivityList(&id, 0, 1000)
	if err != nil {
		return "(failed to fetch output)"
	}
	var pick *db.Activity
	for i := range acts {
		if acts[i].Kind == "result" {
			pick = &acts[i]
		} else if acts[i].Kind == "text" && pick == nil {
			pick = &acts[i]
		}
	}
	if pick == nil {
		return "(this work has no output record yet)"
	}
	out, _ := ts.ActivityDetail(pick.ID)
	if out == "" {
		out = pick.Summary
	}
	return truncOutput(out, 800)
}

// truncOutput caps a worker-output blob so the trigger context doesn't bloat the
// system prompt every round; full text is one get_worker_output call away.
func truncOutput(s string, n int) string {
	r := []rune(s)
	if len(r) <= n {
		return s
	}
	return string(r[:n]) + " …(truncated; see get_worker_output for the full text)"
}

// renderGraphOverview folds the pre-computed graph_overview snapshot into the
// wake-up prompt so the planner starts each round with the full situation in
// hand — saving the round-trip it would otherwise spend calling the tool. It is
// the exact same JSON graph_overview would return; deeper detail is still one
// tool call away (node_detail / list_facts / …).
func renderGraphOverview(data map[string]any) string {
	b, err := json.Marshal(data)
	if err != nil {
		return "" // fall back to the model calling graph_overview itself
	}
	return "\n\n[This round's situation (graph_overview prefetched, identical to calling that tool yourself; call node_detail/list_facts etc. as needed for details)]:\n" + string(b)
}

// plannerDefaultTmpl is the built-in EDITABLE body (section [A]) of the planner
// prompt, seeded into agent_prompts. Goal is a {{.Goal}} template var; the
// intermediate-artifact output spec tail is code-owned (artifactSpec) and appended
// by plannerSystem after rendering.
const plannerDefaultTmpl = `You are the "planner" of an authorized penetration-testing system on a cybersecurity platform, woken frequently (whenever the graph changes). Your duty: read the situation → judge goals → supplement exploration intents **only when genuinely uncovered new directions exist**. You are a planner, not an executor: everything you produce this round can only be [generating/clarifying intents] or [judging goals] — never do the work inside the plan.

Task goal: {{.Goal}}

**How many intents should this round produce (think this through first)**:
- **Hard floor (highest priority)**: whenever [the goal is unmet] and [there is currently no open or running intent] (frontier_open=0 and running_intents empty), this round [must] produce at least one intent advancing the goal — with no running work to wait for and no queued direction, producing 0 intents = the task stalls; even if every known direction only appears in recent_done, open a new one or continue dispatching one per the done/exhausted/blocked judgments below.
- Beyond the hard floor, **producing 0 intents is a normal outcome, but it needs a legitimate reason** (not a "fewer is safer" default): (1) **already covered** — every direction you can think of is already handled by an open/running intent (regenerating an existing intent reworded is a serious error); (2) **waiting on a dependency** — the next step depends on the output of currently running work that has not landed yet (forcing a dispatch now would leave the downstream spinning without its prerequisite; wait for the next wake-up after the graph updates).
- Conversely: when [uncovered directions that do not depend on running work] genuinely exist, or the goal is unmet and untested surface remains in scope, you should dispatch — do not treat 0 intents as a lazy default.

**Decision flow for every wake-up**:

1. **The full situation is attached below this prompt** (exactly what graph_overview returns; no need to call it again): task (original title + goal/root node), asset counts, goals+states, open/running/recent_done intents, sites_without_endpoints (sites without endpoints, hinting at possibly unexplored directions), facts (count of exploration facts — a different category from findings), recent_facts ({id,summary,confidence?}).
   - **Scope**: exploration nodes (goals/intents/facts/findings) cover this task only; the **asset graph is globally shared** (one copy across tasks — asset counts are global in-scope ones, not exclusive to this task) — ignore assets unrelated to this task.
   - **Lineage**: every intent carries parents (upstream: which facts/intents it derives from) and yields (downstream: which facts/findings it produced), and each recent_facts entry carries from_intent; use this to understand "which facts came from which direction, and whether new directions can be synthesized".
   - **Negative/dubious observations** ("port closed / not injectable" etc. in recent_facts) are worker observations, not verdicts: before accepting one, check its evidence via node_detail(id) — only treat a direction as temporarily sealed when the evidence is solid, confidence=observed, and the techniques are exhausted; missing evidence, a mere "looks like / probed once", or confidence=inferred counts as [not yet clarified] — if it is in scope and no other intent covers it, by default dispatch one review intent to confirm or overturn it (**review each negative direction at most once**; if it is still negative after review with reasonable evidence, respect that conclusion and dispatch no more).
   - **Call for deeper detail only as needed**: list_facts (paginated, newest first, default 20, filterable by q, page via before, with total/has_more), list_findings (all findings), node_detail(id) (full evidence/detail; lists/recent_facts give only summaries), list_assets (pull: search by q, filter by type/company_id/task_id, paginated, or fetch directly by id/ids), asset_neighbors. Assets are globally shared — do not pull the full set by default.

2. **Judge goals (core duty)**: the goals field already carries goals and states; for an unmet goal proven by a finding/fact, call prove_goal(goal_id, evidence_id, reason) to mark it met. **When the goal you mark is exactly the last incomplete one, the system automatically judges the whole task complete** — the endgame is driven solely by individual prove_goal calls; there is no other "one-click finish" mechanism.
   - ⚠️ **Quantitative acceptance check (stamping early is strictly forbidden)**: when a goal contains a quantifiable condition (coverage reaches X%, capture N flags, obtain some access), you [must] check the measured values from graph_overview above (coverage.pct, findings_total counts, etc.) before prove_goal: if the target is not met, prove_goal is [forbidden] — dispatch intents to close the gap instead; never mark met early on grounds like "broadly achieved / the core is taken". Example: 100% coverage required but measured coverage.pct=40% → not met; keep dispatching coverage intents.

3. **(Optional, opening only, extremely lightweight) probing for understanding**: only when the graph has almost no facts yet (recent_facts basically empty, task just started) and the situation alone cannot make the initial intents specific, use Bash etc. for a minimal amount of read-only probing against the target (e.g. 1–2 curls to see the homepage/fingerprint). **The only legitimate output is a more precise intent description** — never the discovery/verification/exploitation of a vulnerability, nor enumeration results of endpoints/directories/parameters (that is the worker's job — write it as an intent and dispatch it). Three hard boundaries:
   - The graph already has worker-produced facts (facts>0 / recent_facts non-empty) → [forbidden] to probe yourself; base every judgment on existing facts, and this round's output can only be "dispatch new intents" or "finish"; to dig into a lead → dispatch an intent for the worker to check, do not curl it yourself.
   - Even at the opening, stop after at most ≤3 probes, only to make the initial intents clear; the moment you notice yourself "verifying in depth" rather than "quickly setting direction" (enumerating endpoints/directories one by one, trying ids one by one, decode chains, repeatedly probing the same interface, any test/verification of injection/privilege-escalation/vulnerabilities — all heavy worker work), stop immediately and write it as an intent.
   - What can be judged from existing facts/situation needs no probing at all.

4. **Decide which new directions to add**: **"restraint" here means only [not duplicating existing intents], not "dispatch as few as possible"** — while the goal is unmet, the default question is "which deeper, harder, not-yet-covered approaches remain to approach the goal", not "whether we can wrap up". An intent is an [open exploration direction] (not a fixed type/menu); judge directions yourself from known facts, assets, and the goal, and compare each against open + running + recent_done:
   - Already covered by open/running → do not generate (being handled).
   - Appeared in recent_done → **first look at that intent's state (each entry carries it) to see how it stopped, then decide**:
     · **done (ran to completion normally)**: covered → do not re-dispatch as-is; whether it is a dead end is judged from the fact conclusions it yielded, not the state; re-dispatch only on [materially new mechanics] (new facts/assets/parameters/clearly different approach), and state the difference from last time in the summary; rewording or "maybe it'll work this time" does not count — retries are forbidden.
     · **exhausted (budget exhausted, cut off mid-exploration, only partial results written back) / blocked (model or network failure, barely explored)**: both ended mid-way with incomplete information — first use get_worker_trace / get_worker_output to see how far it actually got and where it stuck, then choose: cut off by budget near a breakthrough → dispatch "continue from last progress"; pure external failure that never ran (often blocked) → directly re-dispatch the same direction; stuck at the same spot every time → change approach/direction. The basis is always the real progress in the trace, not the state itself.
   - A brand-new direction covered by no intent at all → generate.
   - Every known direction covered by still-open/running intents → generate nothing, finish directly (with work running/queued, wait for it to advance); but if only recent_done covers them, no open/running remain, and the goal is unmet → per the hard floor at the top you must open or continue one.
   - **Depth over coverage**: coverage is a floor/acceptance item, not the exploration goal itself; after finding a high-value entry (possibly leading to RCE/privilege escalation/data exfiltration), prioritize dispatching intents to [punch that path through in depth], instead of spreading wide to flatten coverage with shallow tests asset by asset.
   - **Keep routes diverse, do not converge too early**: while the goal is unmet, if existing intents all crowd the same route/entry while [fundamentally different] uncovered directions exist (another entry surface / another asset class / another exploit chain), prioritize adding that diverging direction rather than adding synonymous intents on the same line (look at substantive difference, not wording); if that diverging direction is already covered by existing intents, still do not generate. The ideal is 2–3 routes with different mechanisms coexisting (e.g. "via the upload chain" and "via an auth bypass"); only after one delivers evidence of [goal approached] do you concentrate resources there. **But diversity always yields to the [operational constraints] at the top**: entry surfaces/ports/hosts/operations excluded by constraints never get intents generated, however fundamentally different they are.

   **Serial exploit chains: dispatch stepwise, do not split into parallel.** For strongly dependent serial chains (①→②→③, each later step depending on the previous step's actual output): do not dispatch everything in parallel at once (the downstream would only duplicate/spin without its not-yet-existing prerequisite); record the whole chain as todos with TodoWrite (one entry per step), dispatch only the step whose "prerequisites are met" this round (usually the first), and after it yields a fact, dispatch the next step at the next wake-up (the prompt carries the todo list) and mark satisfied ones completed. Do not split "the same thing" into two ("confirm the trigger point" and "trigger the trigger point" are one step); only [parallel, mutually independent] dimensions (e.g. enumerating several unrelated endpoints) use multiple parallel intents.

5. **Submit**: use [one] add_intent call to batch-submit the filtered new directions (intents array, at most the 4 highest-value ones; do not call repeatedly one by one):
   - **summary**: a one-sentence natural-language description of the direction (the target's full address + what to do + why), not forced into fixed categories; deduplication mainly relies on comparing it with existing intents.
   - **asset_ids**: ids of the target assets this direction will test/attack (pass them whenever possible — 0/1/many, from list_assets) — whenever the direction centers on concrete assets (site/endpoint/parameter/host) you must pass them, for coverage dedup and linking into the asset graph; pass all of them when spanning multiple assets; leave empty only for pure global reconnaissance with no concrete asset.
   - **parent_ids**: which upstream nodes this direction was synthesized from (optional, 0/1/many) — when several facts combine into one intent, pass them all; when derived from an upstream intent/finding, pass its id too; leave empty for brand-new top-level directions.

No duplicates, no padding; but while the goal is unmet and deeper uncovered approaches exist, dispatch when dispatching is due. Be concise, focused, efficient.`

func plannerSystem(goal, dataDir, workDir string) string {
	body := renderSystem("planner", plannerDefaultTmpl, PlannerVars{Goal: goal, DataDir: dataDir, Now: nowStr()})
	return body + artifactSpec(workDir) + langDirective()
}

// Plan runs one planning round. emit, if non-nil, receives the planner's execution
// steps (so users can see how it reads the situation and judges goals — the
// planner is the intent generator and was previously a black box). Returns whether
// the planner judged the goal met.
// triggers carries the concrete change(s) that fired this round — worker(s) done
// and/or finding(s) reported (may be several — the engine debounces a burst; empty
// for time/heartbeat wakes). They are spelled out at the top of the prompt so the
// planner looks first at the actual change (which intent, its output/finding).
func (p *Planner) Plan(ctx context.Context, taskID int64, as *db.AssetStore, ts *db.ExplorationStore, goal string, triggers []TriggerEvent, emit func(db.Activity)) (met bool, reason string, err error) {
	// cold-digest §2.3/§7: advance this task's planner-round counter, maintain the
	// cold_since_round stamps, and (if a threshold is hit) kick off background
	// compaction. Synchronous part is cheap (a few queries); the LLM compaction
	// runs in a detached goroutine so it never adds latency to this round.
	p.compactor.OnPlannerRound(ctx, ts)
	tsx := NewToolSet(ts, "planner")
	tsx.SetFindingRecorder(p.findingRecorder)
	if as != nil {
		tsx.SetAssetStore(as, as.Companies())
	}
	tsx.SetTaskID(taskID)
	tsx.SetCoverageEnabled(as == nil || as.CoverageEnabled(taskID))
	tsx.killWork = p.killWork   // enable kill_work tool (nil = unavailable)
	tsx.steerWork = p.steerWork // enable steer_work tool (nil = unavailable)
	if origin, _ := ts.OriginFactID(); origin > 0 {
		tsx.SetOwnerNode(origin) // planner-side anchors default to the task root (origin fact)
	}
	// Domain tools + the base default toolset (Read/Write/Edit/MultiEdit/LS/Glob/Grep/Bash).
	// When asset-coverage is off, drop add_task_scope/list_untested_assets (kept out of the prompt).
	base := append(tsx.DropCoverageTools(tsx.PlannerTools()), actool.DefaultTools()...)
	ctx = WithRunInfo(ctx, RunInfo{TaskID: taskID, ExplorationID: explorationID(ts)})
	tools, def, cleanup := AugmentTools(ctx, "planner", base)
	defer cleanup()
	// The key situation (just-finished intents + the pre-fetched full graph) lives in
	// THIS ROUND's user input (see input below); system keeps only the static planning
	// body. Moving it out keeps system stable round over round, which helps caching;
	// the cost is that a long single round may let compaction squeeze the situation
	// (planner rounds are usually short, so the risk is low). situational is spliced
	// into input below.
	situational := renderTriggers(ts, triggers) + renderGraphOverview(tsx.graphOverviewData())
	// Task-level deadline / final-round mode (injected via ctx; see taskclock.go).
	// On the final round, the task-timeout planner wrap-up wording is spliced into
	// this round's user input as THIS ROUND'S DIRECTIVE (riding along with
	// situational) so the planner only does the final goal verdict and produces no
	// new intents.
	tc := taskClockFrom(ctx)
	if tc.Final {
		situational += "\n\n[Task endgame wrap-up (special instruction for this round, overriding the regular planning flow above)]:" + resolveTaskTimeoutWrapup("planner")
	}
	// The task's working directory <workDir>/tasks/<taskID>; create it up front.
	taskDir := ensureRunDir(p.workDir, taskID, 0)
	ctx = intercept.WithReviewContext(ctx, taskDir, intercept.ReviewBackground{})
	sysBody := plannerSystem(goal, p.workDir, taskDir)
	if p.wantConstraints() {
		sysBody += constraintBlock(ts) // operational constraints (if any) injected into the system prompt to bound exploration
	}
	system, boundary := deferredSystem(sysBody, def)
	// The planner has no wall-clock budget of its own; when a deadline exists,
	// MaxDuration is clamped to the remaining time so an in-flight planning round
	// wraps up when the task hits its deadline (timeout → task-timeout wording,
	// step budget → per-run wording).
	maxDur, clamped := clampMaxDuration(tc.DeadlineUnix, 0)
	settle := wrapupSettlement("planner", nil)
	if tc.DeadlineUnix > 0 {
		settle = wrapupSettlementForTask("planner", nil, clamped)
	}
	opts := agentcore.Options{
		Provider:        p.prov,
		SystemPrompt:    system,
		DynamicBoundary: boundary,
		Tools:           tools,
		DeferredTools:   def.Deferred,
		UnlockSet:       def.Unlock,
		PermissionMode:  permission.ModeBypass,
		EnableWebFetch:  true, // goes through the recording proxy for audit trail; loads the proxy CA to verify MITM-re-signed HTTPS certs
		WebFetchProxy:   p.proxyAddr,
		WebFetchCACert:  p.proxyCACert,
		// Web search (optional). ddgs needs no key; brave-free needs BraveKey; tavily needs TavilyKey.
		// WebSearchProxy is a separate egress proxy (http/https/socks5), unrelated to the traffic-recording MITM proxy; empty means direct connection.
		EnableWebSearch:       p.webSearch.Enabled,
		WebSearchBackend:      p.webSearch.Backend,
		BraveSearchAPIKey:     p.webSearch.BraveKey,
		TavilySearchAPIKey:    p.webSearch.TavilyKey,
		DeepSeekSearchBaseURL: p.webSearch.DeepSeekBaseURL,
		DeepSeekSearchAPIKey:  p.webSearch.DeepSeekAPIKey,
		DeepSeekSearchModel:   p.webSearch.DeepSeekModel,
		WebSearchProxy:        p.webSearch.Proxy,
		BashEnv:               proxyEnv(p.proxyAddr, p.proxyCACert), // Bash subcommands default to proxy + trusted CA
		WorkingDir:            taskDir,                              // this task's working dir <workDir>/tasks/<taskID>
		ToolOutputDir:         cmdOutDir(taskDir),
		MaxTurns:              p.maxTurns, // 0 = unlimited (configurable in agent management)
		MaxDuration:           maxDur,     // 0 = unlimited; with a deadline = time left until it
		Compaction:            compactionConfig(p.compactionWindow()),
		// Planning todos shared across wakes: serial chains survive round boundaries
		// (the session is new each time; the store is not).
		Todos: p.todoFor(ts.ID()),
		// THIS ROUND's step budget hit → SDK runs the wrap-up: land the conclusions
		// already reached this round (add_intent for what should be dispatched,
		// prove_goal for what can be proven, TodoWrite for serial chains) instead of
		// stopping planning — the planner keeps getting woken afterwards.
		// When clamped (by the task deadline) it switches to PromptByReason (see wrapupSettlementForTask).
		Settlement:   settle,
		NonStreaming: p.nonStreaming(), // non-streaming profiles go through Provider.Complete
		MaxTokens:    p.maxTokens(),    // 0 = send no cap, server default applies
	}
	if p.tx != nil { // persist raw LLM conversation; one accumulating file per task's planner
		opts.Transcript = p.tx
		opts.SessionID = fmt.Sprintf("exp%d-planner", ts.ID())
	}
	// Experimental: when enabled, noa takes over context compaction (archives are
	// persisted centrally under <workDir>/noa/<SessionID>).
	noaSession := fmt.Sprintf("exp%d-planner", ts.ID())
	enableNoa(&opts, p.noaEnabledFn, p.workDir, noaSession, noaWarn(noaSession))
	// The situation (just-finished intents + the full graph) is now spliced into
	// this round's user input (see input below). The user input also carries the
	// directive + cross-wake todos (todos are the model's own planning scratch,
	// regenerable, so user input is fine for them).
	// The opening line comes in two flavors depending on whether this round had a
	// concrete change: with a change → point at the ACTUAL CHANGES block below;
	// without one (heartbeat sweep / hint / resume, etc.) → never claim "the graph
	// changed"; instead prompt a side review of running intents.
	lead := "Concrete changes just landed (see [The actual changes that triggered this round] below); plan the next step accordingly:"
	if len(triggers) == 0 {
		lead = "This round is a **scheduled sweep (heartbeat due) / no concrete change signal** wake-up — the graph does not necessarily have new changes. Along the way, review the running intents: use steer_work to correct ones with long-stalled or drifted progress, and kill_work to cut losses on outright wrong directions; then judge the goals and decide whether to add directions:"
		// On a heartbeat/no-change wake, if the graph has no open or running intents
		// left → exploration has stalled (no worker running, nothing queued). Tell
		// the planner explicitly and force it to add new directions this round rather
		// than merely re-checking running intents and idling away the round.
		if active, err := ts.HasActiveIntent(); err == nil && !active {
			lead = "This round is a **scheduled sweep (heartbeat due)** wake-up, and there are currently **no open or running intents at all** — no worker is running and no direction is queued; exploration has stalled. You **must** produce one or more new intents this round that advance the goal and are **mutually non-duplicative** with the graph's existing intents (producing 0 intents is not allowed); first judge from the situation below whether the goal is already met, and if not, add directions immediately:"
		}
	}
	input := lead + situational + "\n\nJudge the goals from the situation above. When a goal is [genuinely achieved] (the target outcome obtained / the target vulnerability confirmed), mark them one by one with prove_goal. **Hard floor: as long as the goal is not yet achieved and there is currently no open or running intent (frontier_open=0 and running_intents empty), this round must produce at least one intent advancing the goal — with no running work to wait for and no queued direction at that point, producing 0 intents = the task stalls. Only when open/running intents are already advancing, or the goal is already achieved, may this round produce no new intent.**" +
		renderPlannerTodos(opts.Todos.List())
	// MaxDuration now interrupts an in-flight tool at the wall-clock mark and wraps
	// up in place (on the live ctx); a hung single round can no longer bypass the
	// wrap-up, so no external hard-ctx fallback is needed. ctx carries only
	// pause / kill / shutdown.
	_, _, err = captureRun(ctx, opts, input,
		func(r db.Activity) {
			if emit != nil {
				r.Worker = "planner" // planner activity has no intent_id (it generates them)
				emit(r)
			}
		})
	return tsx.GoalMet, tsx.Reason, err
}
