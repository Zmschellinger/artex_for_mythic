package server

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// Regression guard keeping the goal-management API error responses of
// goals_api.go English-only. The English judgment uses assertEnglishError (no
// Hangul, no Han) from F3a; the response-body extraction reuses decodeErrorField
// from the task_categories test (same package server).

// TestGoalErrorConstantsLocalized asserts all seven response constants are
// English. Goal lookup/save (not-found, read failure) only happens through the
// Store and DB, which this host does not have, so those messages are pinned as
// constants (following the intent_intervention precedent). The input-validation
// and deleting-barrier paths are checked down to the response body by the HTTP
// test below.
func TestGoalErrorConstantsLocalized(t *testing.T) {
	cases := map[string]string{
		"task_deleting_add":    errGoalTaskDeletingAdd,
		"task_deleting_edit":   errGoalTaskDeletingEdit,
		"task_deleting_delete": errGoalTaskDeletingDelete,
		"text_empty":           errGoalTextEmpty,
		"not_found":            errGoalNotFound,
		"read_after_add":       errGoalReadAfterAdd,
		"read_after_edit":      errGoalReadAfterEdit,
	}
	for label, msg := range cases {
		assertEnglishError(t, label, msg)
	}
}

// TestGoalHandlersResponsesEnglish drives the handler paths that finish
// without touching the DB all the way to the real HTTP response body, asserting
// the English catalog values (writeErr → trMsg). All three handlers go
// s.m.Task (map lookup) → s.engine.beginTaskOperation (sync.Map deleting
// barrier) → request body validation, so a Manager holding one task and an
// empty Engine run them without Store or DB.
func TestGoalHandlersResponsesEnglish(t *testing.T) {
	// Server with the deleting barrier up: beginTaskOperation returns false → 409.
	deletingServer := func() *Server {
		s := &Server{m: &Manager{tasks: map[string]*Task{"t1": {ID: "t1"}}}, engine: &Engine{}}
		s.engine.deleting.Store("t1", true)
		return s
	}
	// Server with no barrier: beginTaskOperation returns true → input validation.
	liveServer := func() *Server {
		return &Server{m: &Manager{tasks: map[string]*Task{"t1": {ID: "t1"}}}, engine: &Engine{}}
	}

	newReq := func(body, gid string) *http.Request {
		req := httptest.NewRequest(http.MethodPost, "/api/tasks/t1/goals", strings.NewReader(body))
		req.SetPathValue("id", "t1")
		if gid != "" {
			req.SetPathValue("gid", gid)
		}
		return req
	}

	cases := []struct {
		name    string
		handler func(*Server) http.HandlerFunc
		server  func() *Server
		body    string
		gid     string
		code    int
		want    string
	}{
		{
			name:    "add/task-deleting",
			handler: func(s *Server) http.HandlerFunc { return s.addGoal },
			server:  deletingServer,
			body:    `{"text":"prove the SQL injection"}`,
			code:    http.StatusConflict,
			want:    "The task is being deleted, so no goal can be added",
		},
		{
			name:    "add/text-empty",
			handler: func(s *Server) http.HandlerFunc { return s.addGoal },
			server:  liveServer,
			body:    `{"text":"   "}`,
			code:    http.StatusBadRequest,
			want:    "The goal content cannot be empty",
		},
		{
			name:    "edit/task-deleting",
			handler: func(s *Server) http.HandlerFunc { return s.editGoal },
			server:  deletingServer,
			body:    `{"text":"edited goal"}`,
			gid:     "5",
			code:    http.StatusConflict,
			want:    "Cannot modify the goal while the task is being deleted",
		},
		{
			name:    "edit/text-empty",
			handler: func(s *Server) http.HandlerFunc { return s.editGoal },
			server:  liveServer,
			body:    `{"text":"  "}`,
			gid:     "5",
			code:    http.StatusBadRequest,
			want:    "The goal content cannot be empty",
		},
		{
			name:    "delete/task-deleting",
			handler: func(s *Server) http.HandlerFunc { return s.deleteGoal },
			server:  deletingServer,
			body:    ``,
			gid:     "5",
			code:    http.StatusConflict,
			want:    "The goal cannot be deleted because the task is being deleted",
		},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			s := c.server()
			rec := httptest.NewRecorder()
			c.handler(s)(rec, newReq(c.body, c.gid))
			if rec.Code != c.code {
				t.Fatalf("status code = %d, want = %d (body %q)", rec.Code, c.code, rec.Body.String())
			}
			got := decodeErrorField(t, rec.Body.Bytes())
			if got != c.want {
				t.Fatalf("response message = %q, want = %q", got, c.want)
			}
			assertEnglishError(t, c.name, got)
		})
	}
}
