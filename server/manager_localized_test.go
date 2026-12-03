package server

import "testing"

// Regression guard keeping the work-agent count validation error message of
// manager.go English-only. The English judgment reuses assertEnglishError (no
// Hangul, no Han) from F3a. The SetWorkers(n<=0) branch returns before
// m.pg.SetSetting, so an empty Manager drives it for real on this host without
// a DB. Reverting this literal to Korean or Chinese fails this test.
//
// Call-graph verdict (see the errWorkersPositive constant comment): the
// message is user-only, exposed solely through the settings PUT handler
// (server.go:3512 → writeErr 400); there is no agent-tool (actool) path, so it
// is not brain input. The startup-recovery error at line 384 of the same file
// is operator startup log material, outside F3b scope (original wording
// preserved) and not covered by this test.
func TestSetWorkersErrorLocalized(t *testing.T) {
	err := (&Manager{}).SetWorkers(0)
	if err == nil {
		t.Fatal("a work-agent count of 0 must be rejected")
	}
	assertEnglishError(t, "set_workers_nonpositive", err.Error())
}
