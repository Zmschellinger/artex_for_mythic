package server

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// Regression guard keeping the task-metadata edit API error responses of
// task_metadata.go English-only. The English judgment reuses assertEnglishError
// (no Hangul, no Han) from F3a.

// TestTaskMetadataErrorConstantsLocalized asserts all four response constants
// are English. Reverting any one of them to Korean or Chinese fails this test.
func TestTaskMetadataErrorConstantsLocalized(t *testing.T) {
	cases := map[string]string{
		"errTaskMetaRequestTooLarge": errTaskMetaRequestTooLarge,
		"errTaskMetaNoFields":        errTaskMetaNoFields,
		"errTaskMetaNameEmpty":       errTaskMetaNameEmpty,
		"errTaskMetaNameTooLongFmt":  fmt.Sprintf(errTaskMetaNameTooLongFmt, maxTaskNameRunes),
	}
	for label, msg := range cases {
		assertEnglishError(t, label, msg)
	}
}

// TestUpdateTaskMetadataResponsesEnglish drives the four input-validation paths
// (body too large, no fields, blank name, name too long) all the way to the
// real HTTP response body. Each returns after only s.m.Task (a map lookup) and
// the request body, before s.m.UpdateTaskMetadata (DB), so a Manager holding
// one task runs them without a DB. writeErr translates the constants to their
// English catalog values.
func TestUpdateTaskMetadataResponsesEnglish(t *testing.T) {
	s := &Server{m: &Manager{tasks: map[string]*Task{"t1": {ID: "t1"}}}}

	call := func(body string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(http.MethodPatch, "/api/tasks/t1/metadata", strings.NewReader(body))
		req.SetPathValue("id", "t1")
		rec := httptest.NewRecorder()
		s.updateTaskMetadata(rec, req)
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
		// A valid JSON body past the 16KB cap. MaxBytesReader reports the limit mid-read.
		{"request_too_large", `{"name":"` + strings.Repeat("a", maxTaskMetadataRequestSize+1024) + `"}`, http.StatusRequestEntityTooLarge, "The request body is too large"},
		// Omitting both name and pinned leaves nothing to update.
		{"no_fields", `{}`, http.StatusBadRequest, "You must provide either name or pinned"},
		{"name_empty", `{"name":"  "}`, http.StatusBadRequest, "The task name cannot be empty"},
		{"name_too_long", `{"name":"` + strings.Repeat("\uac00", maxTaskNameRunes+1) + `"}`, http.StatusBadRequest, "A task name can be at most 200 characters"},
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
