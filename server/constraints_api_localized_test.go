package server

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// Regression guard keeping the constraint-management API error responses of
// constraints_api.go English-only. The English judgment uses assertEnglishError
// (no Hangul, no Han) from F3a; the response-body extraction reuses
// decodeErrorField from the task_categories test (same package server).

// TestConstraintErrorConstantsLocalized asserts all five response constants are
// English.
func TestConstraintErrorConstantsLocalized(t *testing.T) {
	cases := map[string]string{
		"task_deleting_add":    errConstraintTaskDeletingAdd,
		"task_deleting_edit":   errConstraintTaskDeletingEdit,
		"task_deleting_delete": errConstraintTaskDeletingDelete,
		"text_empty":           errConstraintTextEmpty,
		"kind_invalid":         errConstraintKindInvalid,
	}
	for label, msg := range cases {
		assertEnglishError(t, label, msg)
	}
}

// TestConstraintHandlersResponsesEnglish drives the handler paths that finish
// without touching the DB all the way to the real HTTP response body, asserting
// the English catalog values (writeErr → trMsg). All three handlers go
// s.m.Task (map lookup) → s.engine.beginTaskOperation (sync.Map deleting
// barrier) → request body/field validation, so a Manager holding one task and
// an empty Engine run them without Store or DB.
func TestConstraintHandlersResponsesEnglish(t *testing.T) {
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

	newReq := func(body, cid string) *http.Request {
		req := httptest.NewRequest(http.MethodPost, "/api/tasks/t1/constraints", strings.NewReader(body))
		req.SetPathValue("id", "t1")
		if cid != "" {
			req.SetPathValue("cid", cid)
		}
		return req
	}

	cases := []struct {
		name    string
		handler func(*Server) http.HandlerFunc
		server  func() *Server
		body    string
		cid     string
		code    int
		want    string
	}{
		{
			name:    "add/task-deleting",
			handler: func(s *Server) http.HandlerFunc { return s.addConstraint },
			server:  deletingServer,
			body:    `{"text":"only test the current port","kind":"allow"}`,
			code:    http.StatusConflict,
			want:    "A constraint cannot be added because the task is being deleted",
		},
		{
			name:    "add/text-empty",
			handler: func(s *Server) http.HandlerFunc { return s.addConstraint },
			server:  liveServer,
			body:    `{"text":"   ","kind":"allow"}`,
			code:    http.StatusBadRequest,
			want:    "The constraint content cannot be empty",
		},
		{
			name:    "add/kind-invalid",
			handler: func(s *Server) http.HandlerFunc { return s.addConstraint },
			server:  liveServer,
			body:    `{"text":"no scanning of other ports","kind":"maybe"}`,
			code:    http.StatusBadRequest,
			want:    "The kind value must be either allow or deny",
		},
		{
			name:    "edit/task-deleting",
			handler: func(s *Server) http.HandlerFunc { return s.editConstraint },
			server:  deletingServer,
			body:    `{"text":"edited constraint","kind":"deny"}`,
			cid:     "5",
			code:    http.StatusConflict,
			want:    "The task is being deleted, so constraints cannot be modified",
		},
		{
			name:    "edit/text-empty",
			handler: func(s *Server) http.HandlerFunc { return s.editConstraint },
			server:  liveServer,
			body:    `{"text":"  ","kind":"deny"}`,
			cid:     "5",
			code:    http.StatusBadRequest,
			want:    "The constraint content cannot be empty",
		},
		{
			name:    "edit/kind-invalid",
			handler: func(s *Server) http.HandlerFunc { return s.editConstraint },
			server:  liveServer,
			body:    `{"text":"edited constraint","kind":"nope"}`,
			cid:     "5",
			code:    http.StatusBadRequest,
			want:    "The kind value must be either allow or deny",
		},
		{
			name:    "delete/task-deleting",
			handler: func(s *Server) http.HandlerFunc { return s.deleteConstraint },
			server:  deletingServer,
			body:    ``,
			cid:     "5",
			code:    http.StatusConflict,
			want:    "Cannot delete the constraint while the task is being deleted",
		},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			s := c.server()
			rec := httptest.NewRecorder()
			c.handler(s)(rec, newReq(c.body, c.cid))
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
