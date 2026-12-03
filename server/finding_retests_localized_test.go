package server

import "testing"

// Regression guard keeping the user-facing HTTP error responses of
// finding_retests.go English-only. The English judgment reuses
// assertEnglishError (no Hangul, no Han) from F3a. The startFindingRetest
// handler that returns these four messages passes the s.pg(w) (DB) gate at the
// very front, so it cannot run to the end on this host without a DB and the
// constants themselves are pinned (same approach as the DB-gated paths of
// finding_traffic, goals_api, and notify_api). Reverting any literal to Korean
// or Chinese fails this test.
//
// The tool descriptions (get_finding_retest_context,
// record_finding_retest_result), the parameter descriptions, the actool.Errorf
// round-not-linked notice, and the seedFindingRetester DB seed agent
// name/profile/note are agent-facing brain input or seed data, deliberately
// excluded from this assertion (see the finding_retests.go constant-block
// comment).
func TestFindingRetestErrorsLocalized(t *testing.T) {
	for _, c := range []struct {
		label, msg string
	}{
		{"notes_too_long", errFindingRetestNotesTooLong},
		{"agent_missing", errFindingRetestAgentMissing},
		{"tool_required", errFindingRetestToolRequired},
		{"service_stopping", errFindingRetestServiceStopping},
	} {
		assertEnglishError(t, c.label, c.msg)
	}
}
