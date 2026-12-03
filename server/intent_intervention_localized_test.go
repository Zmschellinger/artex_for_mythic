package server

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// Regression guard keeping the Worker-intervention API error responses of
// intent_intervention.go English-only. The English judgment reuses
// assertEnglishError (no Hangul, no Han) from F3a.

// TestIntentInterventionErrorConstantsLocalized asserts all eleven response
// constants are English. The lifecycle/intent-state paths need s.engine and a
// Store, so they cannot run to the end on this host without a DB; those
// messages are pinned as constants (following the conversations.go precedent).
// The four input-validation paths are checked down to the response body by the
// HTTP test below.
func TestIntentInterventionErrorConstantsLocalized(t *testing.T) {
	cases := []struct {
		name string
		msg  string
	}{
		{"request_too_large", errIntentRequestTooLarge},
		{"message_empty", errIntentMessageEmpty},
		{"message_too_long", errIntentMessageTooLong},
		{"bad_request_id", errIntentBadRequestID},
		{"task_deleting", errIntentTaskDeleting},
		{"task_paused", errIntentTaskPaused},
		{"task_queued", errIntentTaskQueued},
		{"task_terminal", errIntentTaskTerminal},
		{"task_settling", errIntentTaskSettling},
		{"inherited_readonly", errIntentInheritedReadonly},
		{"not_paused", errIntentNotPaused},
	}
	for _, c := range cases {
		assertEnglishError(t, c.name, c.msg)
	}
}

// TestSendWorkerMessageInputValidationEnglish drives the four input-validation
// paths all the way to the real HTTP response body, asserting the English
// catalog values (writeErr → trMsg). These four sendWorkerMessage paths only
// look at s.m.Task (a map lookup) and the request body, never touching
// s.engine, Store, or the DB, so a Manager holding one task runs them without
// a DB.
func TestSendWorkerMessageInputValidationEnglish(t *testing.T) {
	s := &Server{m: &Manager{tasks: map[string]*Task{"t1": {ID: "t1"}}}}

	call := func(body string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(http.MethodPost, "/api/tasks/t1/intents/1/message", strings.NewReader(body))
		req.SetPathValue("id", "t1")
		req.SetPathValue("iid", "1")
		rec := httptest.NewRecorder()
		s.sendWorkerMessage(rec, req)
		return rec
	}
	errBody := func(t *testing.T, rec *httptest.ResponseRecorder) string {
		t.Helper()
		var resp struct {
			Error string `json:"error"`
		}
		if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
			t.Fatalf("failed to parse response JSON: %v (body %q)", err, rec.Body.String())
		}
		return resp.Error
	}

	cases := []struct {
		name string
		body string
		code int
		want string
	}{
		// A valid JSON body past the 64KB cap. MaxBytesReader reports the limit mid-read.
		{"request_too_large", `{"message":"` + strings.Repeat("a", maxWorkerMessageBytes+1024) + `"}`, http.StatusRequestEntityTooLarge, "The request body is too large"},
		{"message_empty", `{"message":"  "}`, http.StatusBadRequest, "The message cannot be empty"},
		{"message_too_long", `{"message":"` + strings.Repeat("\uac00", 4001) + `"}`, http.StatusBadRequest, "A message cannot exceed 4000 characters"},
		{"bad_request_id", `{"message":"hello","request_id":"has space"}`, http.StatusBadRequest, "request_id may contain only 1–128 characters: letters, digits, -, _, ., and :"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			rec := call(c.body)
			if rec.Code != c.code {
				t.Fatalf("status code = %d, want = %d (body %q)", rec.Code, c.code, rec.Body.String())
			}
			got := errBody(t, rec)
			if got != c.want {
				t.Fatalf("response message = %q, want = %q", got, c.want)
			}
			assertEnglishError(t, c.name, got)
		})
	}
}
