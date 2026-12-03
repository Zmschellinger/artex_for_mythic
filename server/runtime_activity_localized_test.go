package server

import (
	"fmt"
	"strings"
	"testing"
)

// Regression guard keeping the "display-only" runtime activity summary
// constants of engine.go / engine_timeout.go / goals.go English. These
// summaries appear in the dashboard activity transcript but carry no node_id
// (they are task-scoped), so no agent context ever re-reads them — the
// feedback paths (planner.workerOutput, the get_worker_output tool) only pick
// 'result'/'text' activities within an intent scope (node_id). Localizing them
// therefore never touches brain input (BRIEF boundary #1). Conversely,
// summaries that ARE fed back into the brain (the seed intent summary, the
// default description, etc.) keep their original wording and are out of scope
// here. The English judgment reuses assertEnglishError (no Hangul, no Han;
// intercept_archive_localized_test.go). [[G132]]
func TestRuntimeActivitySummariesLocalized(t *testing.T) {
	// Fixed summaries without format arguments: must be English as-is.
	plain := map[string]string{
		"goalless_task_done": goallessTaskDoneSummary,
		"goal_breakdown_r0":  goalBreakdownRound0Summary,
		"queued_no_llm":      queuedNoLLMSummary,
		"queued_fifo":        queuedFIFOSummary,
	}
	for label, msg := range plain {
		assertEnglishError(t, label, msg)
	}

	// %d format strings: the format verb must survive, the formatted result
	// must be English, and the number must actually land in it.
	fmtCases := map[string]string{
		"planner_round":       plannerRoundSummaryFmt,
		"timeout_final_round": timeoutFinalRoundSummaryFmt,
		"queued_conc_limit":   queuedConcurrencyLimitSummaryFmt,
	}
	for label, f := range fmtCases {
		if !strings.Contains(f, "%d") {
			t.Fatalf("%s: the %%d format verb disappeared: %q", label, f)
		}
		got := fmt.Sprintf(f, 7)
		assertEnglishError(t, label, got)
		if !strings.Contains(got, "7") {
			t.Fatalf("%s: the format argument is not reflected in the result: %q", label, got)
		}
	}
}
