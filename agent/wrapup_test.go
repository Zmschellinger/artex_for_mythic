package agent

import (
	"strings"
	"testing"
	"unicode"
)

// A2: English-only wording of the wrap-up / settlement prompts.
//
// These constants are injected during the settlement phase when a run or task
// ends on its turn/time budget, and they directly instruct the final summary
// that is shown to the user as-is. Therefore (1) they must be written in
// English, (2) they must contain no Korean (Hangul) or Chinese (CJK Han)
// residue, and (3) tool names and instructions like "a single plain-text
// sentence" must be preserved.
//
// The DB seed leaves wrapup_prompt / task_timeout_wrapup_prompt empty (the
// builtin-agent INSERT in db/db.go does not fill these columns), and empty
// falls back to these constants. In other words, these constants are the sole
// source of the wrap-up wording.
func TestWrapupPromptsLocalizedToEnglish(t *testing.T) {
	all := map[string]string{
		"settleWrapUpPrompt":        settleWrapUpPrompt,
		"plannerWrapUpDefault":      plannerWrapUpDefault,
		"mainAgentWrapUpDefault":    mainAgentWrapUpDefault,
		"genericWrapUpDefault":      genericWrapUpDefault,
		"workerTaskTimeoutDefault":  workerTaskTimeoutDefault,
		"plannerTaskTimeoutDefault": plannerTaskTimeoutDefault,
	}

	hasScript := func(s string, table *unicode.RangeTable) bool {
		for _, r := range s {
			if unicode.Is(table, r) {
				return true
			}
		}
		return false
	}

	for name, p := range all {
		if hasScript(p, unicode.Hangul) {
			t.Errorf("%s: Korean Hangul remains, not localized to English: %q", name, p)
		}
		// Tool names are ASCII, so a finished translation must contain no CJK
		// Han characters either.
		if hasScript(p, unicode.Han) {
			t.Errorf("%s: CJK Han residue left, translation incomplete: %q", name, p)
		}
	}

	// Tool names are identifiers: they must be preserved untranslated. The
	// worker family (per-run and task-timeout) keeps the instruction to write
	// conclusions via record_fact, vulnerabilities via report_finding, and end
	// with a one-line plain-text summary.
	mustContain := func(name, p string, subs ...string) {
		for _, s := range subs {
			if !strings.Contains(p, s) {
				t.Errorf("%s: the instruction meaning %q must be preserved but is missing", name, s)
			}
		}
	}
	mustContain("settleWrapUpPrompt", settleWrapUpPrompt,
		"insert_assets", "record_fact", "report_finding", "a single plain-text sentence")
	mustContain("workerTaskTimeoutDefault", workerTaskTimeoutDefault,
		"insert_assets", "record_fact", "report_finding", "a single plain-text sentence")
	mustContain("genericWrapUpDefault", genericWrapUpDefault, "a single plain-text sentence")
	mustContain("mainAgentWrapUpDefault", mainAgentWrapUpDefault, "a single plain-text sentence")
	// planner emits no summary sentence (it only rules and ends) and keeps the intent/goal/todo tools.
	mustContain("plannerWrapUpDefault", plannerWrapUpDefault, "add_intent", "prove_goal", "TodoWrite")
	mustContain("plannerTaskTimeoutDefault", plannerTaskTimeoutDefault, "prove_goal")
}

// per-run and task-timeout must differ in meaning (especially for planner):
// per-run means "only this round ends" while task-timeout means "the whole
// task ends". The constant mapping must not get mixed up.
func TestWrapupDefaultsRouting(t *testing.T) {
	if WrapupDefault("worker") != settleWrapUpPrompt {
		t.Error("the worker per-run default is not settleWrapUpPrompt")
	}
	if WrapupDefault("planner") != plannerWrapUpDefault {
		t.Error("the planner per-run default is not plannerWrapUpDefault")
	}
	if WrapupDefault("mainagent") != mainAgentWrapUpDefault {
		t.Error("the mainagent per-run default is not mainAgentWrapUpDefault")
	}
	// Unregistered keys (custom agents) fall back to generic.
	if WrapupDefault("unknown-agent") != genericWrapUpDefault {
		t.Error("an unregistered key does not fall back to genericWrapUpDefault")
	}
	// task-timeout exists only for worker/planner; others get the empty string (the caller falls back to per-run).
	if TaskTimeoutWrapupDefault("worker") != workerTaskTimeoutDefault {
		t.Error("the worker task-timeout default is not workerTaskTimeoutDefault")
	}
	if TaskTimeoutWrapupDefault("planner") != plannerTaskTimeoutDefault {
		t.Error("the planner task-timeout default is not plannerTaskTimeoutDefault")
	}
	if TaskTimeoutWrapupDefault("mainagent") != "" {
		t.Error("mainagent must have no task-timeout wording (empty string)")
	}
	// If the per-run and task-timeout wordings are identical, the semantic distinction is gone.
	if workerTaskTimeoutDefault == settleWrapUpPrompt {
		t.Error("the worker per-run and task-timeout wordings are identical")
	}
	if plannerTaskTimeoutDefault == plannerWrapUpDefault {
		t.Error("the planner per-run and task-timeout wordings are identical")
	}
}
