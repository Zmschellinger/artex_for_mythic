package server

import (
	"context"
	"errors"
	"fmt"
	"testing"

	"github.com/Autumn-27/artex/db"
)

// Regression guard keeping the "user-facing" messages among the task-control
// and intent-intervention errors of engine.go English-only. The English
// judgment reuses assertEnglishError (no Hangul, no Han) from F3a.
//
// Call-graph verdict (see the engine.go constant-block comment):
//   - ControlWork's four errors (no running work, already controlling,
//     settle-wait cancelled, settle-wait timeout) → applyIntentControl
//     (task_control.go) → controlIntent (server.go:1236) → writeErr 409.
//     User-only; never reaches an agent-tool (actool) path.
//   - runDetachedIntent's two errors (Worker not ready, resume CAS conflict) →
//     sendWorkerMessage (intent_intervention.go:147) → writeErr. User-only.
//   - Conversely, SteerWork/KillWork (the steer_work/kill_work tools'
//     actool.Errorf) and transitionIntentState (internal state-transition
//     logs) feed the brain or the logs, keep their original wording, and are
//     out of scope here.

// TestControlWorkNoRunningWorkErrorEnglish drives ControlWork with no running
// work, without any DB or engine state, and asserts the error it actually
// returns is the English catalog value. The run==nil branch only reads the
// e.work map, so NewEngine(nil) reaches the end. The %w wraps the
// errWorkControlConflict sentinel, so the errors.Is relationship is checked
// too. The sentinel prefix ("work control conflict") is an ASCII identifier and
// stays untranslated by design.
func TestControlWorkNoRunningWorkErrorEnglish(t *testing.T) {
	e := NewEngine(nil)
	err := e.ControlWork(context.Background(), 42, "pause")
	if err == nil {
		t.Fatal("ControlWork returned nil despite no running work")
	}
	if !errors.Is(err, errWorkControlConflict) {
		t.Fatalf("errors.Is(err, errWorkControlConflict) = false, err=%v", err)
	}
	const want = "work control conflict: no running Worker for intent 42 (it may have already stopped or not yet been assigned)"
	if err.Error() != want {
		t.Fatalf("control_work_no_running error = %q, want = %q", err.Error(), want)
	}
	assertEnglishError(t, "control_work_no_running", err.Error())
}

// TestEngineUserFacingErrorsLocalized pins the remaining user-facing format
// strings that sit behind engine/DB gates or goroutine timing and are hard to
// drive to the end (same approach as the gated paths of finding_retests and
// finding_traffic). Format strings are judged with representative arguments
// filled in.
func TestEngineUserFacingErrorsLocalized(t *testing.T) {
	for _, c := range []struct {
		label, msg string
	}{
		{"work_control_busy", fmt.Errorf(errWorkControlBusyFmt, errWorkControlConflict, int64(42), "pause").Error()},
		{"work_control_wait", fmt.Errorf(errWorkControlWaitFmt, int64(42), "pause", context.DeadlineExceeded).Error()},
		{"detached_worker_not_ready", errDetachedWorkerNotReady},
		{"detached_state_conflict", fmt.Errorf(errIntentCtrlStateConflictFmt, db.ErrIntentStateConflict).Error()},
	} {
		assertEnglishError(t, c.label, c.msg)
	}
}
