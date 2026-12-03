package server

import "testing"

// Regression guard keeping the user-facing HTTP error responses of
// finding_traffic.go English-only. The English judgment reuses
// assertEnglishError (no Hangul, no Han) from F3a. The paths that return these
// four messages (findingTrafficAccess, bindFindingTraffic, editFindingTraffic)
// all sit behind the s.m.pg.GetFinding (DB) gate, so they cannot run to the end
// on this host without a DB and the constants themselves are pinned (same
// approach as the DB-gated paths of goals_api and notify_api). Reverting any
// literal to Korean or Chinese fails this test.
//
// The readEvidencePreview validation errors (errors.New for offset/length),
// the binary-body placeholder, and the roTool("get_finding_traffic") tool
// description are brain input fed back as agent tool results, deliberately
// excluded from this assertion.
func TestFindingTrafficErrorsLocalized(t *testing.T) {
	for _, c := range []struct {
		label, msg string
	}{
		{"inherited_readonly", errFindingTrafficInheritedReadonly},
		{"select_required", errFindingTrafficSelectRequired},
		{"version_required", errFindingTrafficVersionRequired},
		{"binding_ids_required", errFindingTrafficBindingIDsRequired},
	} {
		assertEnglishError(t, c.label, c.msg)
	}
}
