package agent

import (
	"strings"

	"github.com/Autumn-27/norma/harness"
)

// Wrap-up prompt (settlement prompt): when an agent is terminated because its
// [turn budget ran out (MaxTurns)] or it [timed out (run_seconds/MaxDuration)],
// the SDK's settlement phase injects this prompt so the agent first persists
// anything it identified but has not yet written back, then emits a one-line
// summary — avoiding a half-finished run.
//
// Each agent's wrap-up prompt can be overridden in the admin backend (stored in
// agents.wrapup_prompt); empty falls back to the built-in default here. Only
// the [prompt body] is editable; which tools are disabled and how many turns
// the wrap-up itself gets are code-owned policy.

// WrapupOverride, if set, returns the stored wrap-up prompt for an agent key and
// whether a non-empty one exists. Wired by the server to the agents table (like
// PromptOverride for system prompts). nil / empty → the built-in default is used.
var WrapupOverride func(agentKey string) (string, bool)

// WrapupMaxTurnsOverride, if set, returns the admin-configured turn budget for the
// wrap-up phase of an agent and whether a positive one exists. Wired to the agents
// table. nil / ≤0 → the built-in per-agent default (wrapupTurnDefaults) is used.
var WrapupMaxTurnsOverride func(agentKey string) (int, bool)

// Built-in default wrap-up prompts, indexed by agent key. worker reuses the
// historically hardcoded settleWrapUpPrompt (defined in worker.go); planner and
// mainagent each have their own; keys not listed (custom agents) fall back to
// the generic default.
var wrapupDefaults = map[string]string{
	"worker":    settleWrapUpPrompt,
	"planner":   plannerWrapUpDefault,
	"mainagent": mainAgentWrapUpDefault,
}

// wrapupTurnDefaults: built-in defaults for each agent's [own] turn budget in
// the wrap-up phase (overridable from the admin backend with >0). All get 10
// turns so the wrap-up phase has enough steps to persist results. Keys not
// listed use genericWrapupTurns.
var wrapupTurnDefaults = map[string]int{
	"worker":    10,
	"planner":   10,
	"mainagent": 10,
}

const genericWrapupTurns = 10

const plannerWrapUpDefault = "This planning round's turn budget is about to run out. However, only **this round** is ending — the system will wake you again later as circumstances change to continue planning. The task itself is not ending, so there is no need to wrap up the whole plan here. Do apply the conclusions already clearly reached this round so it is not wasted, but **do not fabricate intents just for the sake of wrapping up** (zero intents this round is a perfectly normal outcome). (1) If you have already settled on exploration directions that **must be dispatched right now**, submit them together in a single add_intent call (send what is already decided; do not sit on it). (2) Mark goals already proven achieved by a finding or fact as met with prove_goal (do not miss any). (3) If you identified a serial exploit chain that needs to be broken into steps, record it with TodoWrite so the next wake-up can resume dispatching it. When everything is done, end this round immediately and output no summary text."

const mainAgentWrapUpDefault = "The turn budget is about to run out and this interaction is ending. Do not start any new exploration or actions. Summarize the current progress, key conclusions, and recommended next steps for the user **in a single plain-text sentence only**."

const genericWrapUpDefault = "The budget is exhausted and this run is about to end. First record the results you completed but have not saved yet, then summarize **in a single plain-text sentence only** what you did and the key conclusions you reached (that one sentence is shown as this run's result)."

// WrapupDefault returns the built-in default wrap-up prompt for an agent key —
// used by the admin UI as the "restore default" value and empty-field placeholder.
func WrapupDefault(agentKey string) string {
	if d, ok := wrapupDefaults[agentKey]; ok {
		return d
	}
	return genericWrapUpDefault
}

// WrapupTurnsDefault returns the built-in wrap-up turn budget for an agent key —
// used by the admin UI as the "0 = default N" hint.
func WrapupTurnsDefault(agentKey string) int {
	if n, ok := wrapupTurnDefaults[agentKey]; ok {
		return n
	}
	return genericWrapupTurns
}

// resolveWrapup returns the effective wrap-up prompt: the DB override (if set and
// non-empty) over the built-in default.
func resolveWrapup(agentKey string) string {
	if WrapupOverride != nil {
		if t, ok := WrapupOverride(agentKey); ok && strings.TrimSpace(t) != "" {
			return t
		}
	}
	return WrapupDefault(agentKey)
}

// resolveWrapupTurns returns the effective wrap-up turn budget: a positive DB
// override over the built-in per-agent default.
func resolveWrapupTurns(agentKey string) int {
	if WrapupMaxTurnsOverride != nil {
		if v, ok := WrapupMaxTurnsOverride(agentKey); ok && v > 0 {
			return v
		}
	}
	return WrapupTurnsDefault(agentKey)
}

// wrapupSettlement builds the settlement config for an agent's run. Prompt and the
// turn budget are admin-editable per agent; disabled tools are code-owned policy so
// a user can't edit away the "stop probing" guardrail. Resolved fresh each run
// (reads DB live), so edits apply on the next run without a restart.
func wrapupSettlement(agentKey string, disabledTools []string) *harness.Settlement {
	return &harness.Settlement{
		Prompt:        withWrapupLang(resolveWrapup(agentKey)),
		DisabledTools: disabledTools,
		MaxTurns:      resolveWrapupTurns(agentKey),
	}
}

// withWrapupLang appends the output-language directive (langDirective) after
// the wrap-up prompt. Unlike the system prompt, the wrap-up prompt does not
// get the langDirective tail automatically, so it has to be appended here for
// the final one-line summary shown to the user to follow the English display
// rule. The wrap-up prose itself is an operational instruction the model
// reads (kept language-neutral); the tail only forces, at highest priority, the
// language of user-facing text. Harmless for planner-style agents that emit no
// summary.
func withWrapupLang(prompt string) string {
	if strings.TrimSpace(prompt) == "" {
		return prompt
	}
	return prompt + langDirective()
}

// ---------- Task-level timeout wrap-up prompts (see the task-level timeout and finalization design doc) ----------
//
// A [separate set] from the per-run wrap-up prompt: per-run means "this run's
// budget is used up"; task timeout means "the whole task has reached its
// deadline and is about to end". The semantics are often opposite (especially
// planner: per-run says "don't stop, keep planning"; task timeout says
// "deadline reached — stop planning and make the final verdict"). Configured
// for worker/planner only.

// WrapupTaskTimeoutOverride / …TurnsOverride: DB overrides for the task-timeout
// wrap-up prompt and its turns (wired to agents.task_timeout_wrapup_prompt /
// _max_turns, worker/planner only).
var (
	WrapupTaskTimeoutOverride      func(agentKey string) (string, bool)
	WrapupTaskTimeoutTurnsOverride func(agentKey string) (int, bool)
)

var taskTimeoutWrapupDefaults = map[string]string{
	"worker":  workerTaskTimeoutDefault,
	"planner": plannerTaskTimeoutDefault,
}

const workerTaskTimeoutDefault = "**The whole task has reached its time limit and is about to end** (this is the end of the entire exploration, not this run's budget). This is your last chance. (1) Save **everything** you have identified but not yet recorded: new assets via insert_assets, exploration conclusions and facts via record_fact, confirmed vulnerabilities via report_finding. (2) Do not start any new command or probe. (3) **At the very end, summarize the key conclusions gained from this intent in a single plain-text sentence only**."

const plannerTaskTimeoutDefault = "**The whole task has reached its time limit and is about to end** (the entire task is ending, not just this round). Make the final goal verdict based on **all** facts and findings so far. Mark goals proven achieved by evidence as met with prove_goal (do not miss any). **Do not generate any new intents** (dispatched intents will no longer be executed). Once the verdict is done, end immediately and output no summary text."

// TaskTimeoutWrapupDefault returns an agent's built-in default task-timeout
// wrap-up prompt (used by the admin backend for placeholders / restore-default).
func TaskTimeoutWrapupDefault(agentKey string) string {
	return taskTimeoutWrapupDefaults[agentKey] // unset (mainagent/chat) returns the empty string
}

// resolveTaskTimeoutWrapup: non-empty DB override > built-in default. An empty
// string means the agent has no task-timeout prompt (not worker/planner); the
// caller should then fall back to the per-run prompt.
func resolveTaskTimeoutWrapup(agentKey string) string {
	if WrapupTaskTimeoutOverride != nil {
		if t, ok := WrapupTaskTimeoutOverride(agentKey); ok && strings.TrimSpace(t) != "" {
			return t
		}
	}
	return TaskTimeoutWrapupDefault(agentKey)
}

func resolveTaskTimeoutTurns(agentKey string) int {
	if WrapupTaskTimeoutTurnsOverride != nil {
		if v, ok := WrapupTaskTimeoutTurnsOverride(agentKey); ok && v > 0 {
			return v
		}
	}
	return resolveWrapupTurns(agentKey) // by default, reuse the per-run turn budget
}

// wrapupSettlementForTask builds settlement for a worker/planner run that is aware
// of the task deadline. See §5 of the design doc:
//   - clamped=true  → this run is squeezed by the task deadline: ending for
//     Timeout = the task hit its deadline → task-timeout prompt; ending for
//     MaxTurns = turns ran out inside the clamped window while the task still
//     has a few minutes → fall back to the per-run prompt.
//   - clamped=false → the task deadline is far off: both reasons use the
//     per-run prompt (i.e. degrades to wrapupSettlement).
//
// PromptByReason is handed to the harness and selected at wrap-up time by the
// [actual] reason, so there is no mismatch at build time.
func wrapupSettlementForTask(agentKey string, disabledTools []string, clamped bool) *harness.Settlement {
	perRun := withWrapupLang(resolveWrapup(agentKey))
	st := &harness.Settlement{
		Prompt:        perRun, // fallback (also the value for both reasons when not clamped)
		DisabledTools: disabledTools,
		MaxTurns:      resolveWrapupTurns(agentKey),
	}
	if clamped {
		if tt := resolveTaskTimeoutWrapup(agentKey); tt != "" {
			st.PromptByReason = map[harness.TerminalReason]string{
				harness.ReasonTimeout:  withWrapupLang(tt), // task hit its deadline
				harness.ReasonMaxTurns: perRun,             // turns exhausted first, task time remains
			}
			st.MaxTurns = resolveTaskTimeoutTurns(agentKey)
		}
	}
	return st
}
