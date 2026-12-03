package server

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/Autumn-27/artex/db"
)

// Regression guard keeping the task/intent control API error responses of
// task_control.go English-only. The English judgment uses assertEnglishError
// (no Hangul, no Han) from F3a; the response-body extraction reuses
// decodeErrorField from the task_categories test (same package server).

// TestTaskControlErrorConstantsLocalized asserts all ten control response
// constants are English. The intent-control paths (applyIntentControl) must
// first pass t.Store.GetNode (DB), which this host does not have, so those six
// are asserted as constants (intent_intervention / goals_api precedent). The
// task-control and batch paths are verified by the two tests below down to the
// real function run and HTTP response body.
func TestTaskControlErrorConstantsLocalized(t *testing.T) {
	cases := map[string]string{
		"task_deleting":          errTaskCtrlDeleting,
		"task_terminal_pause":    errTaskCtrlTerminalPause,
		"task_already_paused":    errTaskCtrlAlreadyPaused,
		"batch_size":             errTaskCtrlBatchSizeFmt,
		"intent_inherited":       errIntentCtrlInheritedReadonly,
		"intent_only_running":    errIntentCtrlOnlyRunningPause,
		"intent_only_paused":     errIntentCtrlOnlyPausedResume,
		"intent_state_conflict":  errIntentCtrlStateConflictFmt,
		"intent_only_deletable":  errIntentCtrlOnlyDeletable,
		"intent_reason_required": errIntentCtrlReasonRequired,
	}
	for label, msg := range cases {
		assertEnglishError(t, label, msg)
	}
}

// TestTaskControlApplyResponsesLocalized runs the pause-control paths that
// finish without any DB or engine state through applyTaskControl, confirming
// the constants actually land on the returned errors. All three branches only
// walk s.m.Task (map lookup) → deleting barrier → t.lifecycleSnapshot() (a
// direct read of the in-memory Status/Paused fields), so a tasks map with one
// task and an empty Engine runs them without Store or DB. The success path (an
// actual pause) goes through ApplyTaskPause (DB) and is not driven here — the
// error branches all return before it.
func TestTaskControlApplyResponsesLocalized(t *testing.T) {
	// A terminal task: the isTerminalStatus(done) branch.
	terminalServer := func() (*Server, *Task) {
		tk := &Task{ID: "1", Status: "done"}
		return &Server{m: &Manager{tasks: map[string]*Task{"1": tk}}, engine: &Engine{}}, tk
	}
	// A running task already paused: the lifecycle.Paused branch.
	pausedServer := func() (*Server, *Task) {
		tk := &Task{ID: "1", Status: "running", Paused: true}
		return &Server{m: &Manager{tasks: map[string]*Task{"1": tk}}, engine: &Engine{}}, tk
	}
	// A task with the deleting barrier up: the IsDeleting branch.
	deletingServer := func() (*Server, *Task) {
		tk := &Task{ID: "1", Status: "running"}
		s := &Server{m: &Manager{tasks: map[string]*Task{"1": tk}}, engine: &Engine{}}
		s.engine.deleting.Store("1", true)
		return s, tk
	}

	cases := []struct {
		name  string
		setup func() (*Server, *Task)
		want  string
	}{
		{"terminal", terminalServer, errTaskCtrlTerminalPause},
		{"already-paused", pausedServer, errTaskCtrlAlreadyPaused},
		{"deleting", deletingServer, errTaskCtrlDeleting},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			s, tk := c.setup()
			_, err := s.applyTaskControl(tk, "pause")
			if err == nil {
				t.Fatal("expected an error but got nil")
			}
			if err.Error() != c.want {
				t.Fatalf("returned error = %q, want = %q", err.Error(), c.want)
			}
			assertEnglishError(t, c.name, err.Error())
		})
	}
}

// TestControlTasksBatchResponsesEnglish drives the batch control endpoint's
// response body over real HTTP. ① An empty task_ids is rejected via writeErr
// (400 + size error) before s.m is touched, so &Server{} reaches it. ② Pausing
// one terminal task surfaces the task-control error verbatim in 200
// items[].error, proving applyTaskControl errors propagate into the batch JSON.
// The top-level writeErr body is the English catalog value; the per-item
// errors go through writeJSON (no trMsg) and keep the source constants.
func TestControlTasksBatchResponsesEnglish(t *testing.T) {
	t.Run("size-error", func(t *testing.T) {
		s := &Server{}
		req := httptest.NewRequest(http.MethodPost, "/api/tasks/control",
			strings.NewReader(`{"task_ids":[],"action":"pause"}`))
		rec := httptest.NewRecorder()
		s.controlTasksBatch(rec, req)
		if rec.Code != http.StatusBadRequest {
			t.Fatalf("status code = %d, want = 400 (body %q)", rec.Code, rec.Body.String())
		}
		got := decodeErrorField(t, rec.Body.Bytes())
		const want = "The number of task_ids must be between 1 and 100"
		if got != want {
			t.Fatalf("response message = %q, want = %q", got, want)
		}
		if !strings.Contains(got, "100") {
			t.Fatalf("size cap 100 is not reflected in the message: %q", got)
		}
		assertEnglishError(t, "size-error", got)
	})

	t.Run("item-error-surfaces", func(t *testing.T) {
		tk := &Task{ID: "1", Status: "done"}
		s := &Server{m: &Manager{tasks: map[string]*Task{"1": tk}}, engine: &Engine{}}
		req := httptest.NewRequest(http.MethodPost, "/api/tasks/control",
			strings.NewReader(`{"task_ids":["1"],"action":"pause"}`))
		rec := httptest.NewRecorder()
		s.controlTasksBatch(rec, req)
		if rec.Code != http.StatusOK {
			t.Fatalf("status code = %d, want = 200 (body %q)", rec.Code, rec.Body.String())
		}
		var out struct {
			Items []struct {
				ID    string `json:"id"`
				OK    bool   `json:"ok"`
				Error string `json:"error"`
			} `json:"items"`
		}
		if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
			t.Fatalf("failed to parse response JSON: %v (body %q)", err, rec.Body.String())
		}
		if len(out.Items) != 1 {
			t.Fatalf("items count = %d, want = 1", len(out.Items))
		}
		if out.Items[0].OK || out.Items[0].Error != errTaskCtrlTerminalPause {
			t.Fatalf("items[0] = %+v, error want = %q", out.Items[0], errTaskCtrlTerminalPause)
		}
		assertEnglishError(t, "item-error", out.Items[0].Error)
	})
}

// TestIntentStateConflictWrapsSentinel checks that the intent state-conflict
// message is English while still wrapping db.ErrIntentStateConflict with %w,
// so errors.Is identification keeps working. The enum value "paused" must be
// preserved verbatim.
func TestIntentStateConflictWrapsSentinel(t *testing.T) {
	err := fmt.Errorf(errIntentCtrlStateConflictFmt, db.ErrIntentStateConflict)
	if !errors.Is(err, db.ErrIntentStateConflict) {
		t.Fatalf("errors.Is(.., ErrIntentStateConflict) = false, the %%w wrapping is broken: %q", err.Error())
	}
	if !strings.Contains(err.Error(), "paused") {
		t.Fatalf("the enum paused is not preserved in the message: %q", err.Error())
	}
	assertEnglishError(t, "state-conflict", err.Error())
}
