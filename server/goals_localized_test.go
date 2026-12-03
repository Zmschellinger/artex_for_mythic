package server

import "testing"

// Regression guard keeping the task-resume (admitPausedTask) precondition
// validation error messages of goals.go English-only. The English judgment
// reuses assertEnglishError (no Hangul, no Han) from F3a. The
// admitTaskWhen(requirePaused=true) path that returns these two messages goes
// through the s.concMu lock and then the s.m.Task() / s.engine.IsDeleting() /
// beginTaskOperation() engine gates, so it cannot run to the end on this host
// without DB or engine and the constants themselves are pinned (same approach
// as the gated paths of finding_retests and finding_traffic). Reverting these
// literals to Korean or Chinese fails this test.
//
// Call-graph verdict (see the goals.go constant-block comment): the two
// messages are user-only, exposed solely as the single-task (server.go:1194 →
// writeErr 409) and batch (task_control.go:298 → items[].error) control
// responses. The orchestrator path (orchestration.go:343) pins action="pause"
// and never reaches the resume validation, so they are not brain input.
func TestGoalResumeErrorsLocalized(t *testing.T) {
	for _, c := range []struct {
		label, msg string
	}{
		{"resume_terminal", errGoalResumeTerminal},
		{"resume_not_paused", errGoalResumeNotPaused},
	} {
		assertEnglishError(t, c.label, c.msg)
	}
}
