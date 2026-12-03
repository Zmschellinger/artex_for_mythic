package server

import (
	"bytes"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"testing"
)

// Regression guard keeping the chat-attachment upload API error responses of
// chatupload.go English-only. The English judgment uses assertEnglishError (no
// Hangul, no Han) from F3a; the response-body extraction reuses decodeErrorField
// from the task_categories test (same package server).

// TestChatUploadErrorConstantsLocalized asserts all seven response constants are
// English. Three of them are prefix constants that get err.Error() appended
// (ending in ": "), but the constant half alone is what gets pinned here.
func TestChatUploadErrorConstantsLocalized(t *testing.T) {
	cases := map[string]string{
		"scope_invalid": errChatUploadScopeInvalid,
		"bad_id":        errChatUploadBadID,
		"task_deleting": errChatUploadTaskDeleting,
		"mkdir":         errChatUploadMkdir,
		"parse":         errChatUploadParse,
		"no_file":       errChatUploadNoFile,
		"save_failed":   errChatUploadSaveFailed,
	}
	for label, msg := range cases {
		assertEnglishError(t, label, msg)
	}
}

// TestChatUploadHandlerResponsesEnglish drives the chatUpload paths that finish
// without touching the DB all the way to the real HTTP response body, asserting
// the English catalog values (writeErr → trMsg). The scope/id validation
// returns before the Manager is touched; no-file finishes with only a temp dir
// because scope=session is not a task; task-deleting 409s on the same
// engine.deleting barrier as the goals test.
func TestChatUploadHandlerResponsesEnglish(t *testing.T) {
	// A multipart body with only fields and no "file" — ParseMultipartForm
	// succeeds but yields zero files.
	noFileBody := func() (*bytes.Buffer, string) {
		var buf bytes.Buffer
		mw := multipart.NewWriter(&buf)
		_ = mw.WriteField("other", "x")
		_ = mw.Close()
		return &buf, mw.FormDataContentType()
	}

	t.Run("scope-invalid", func(t *testing.T) {
		s := &Server{}
		req := httptest.NewRequest(http.MethodPost, "/api/chat/upload?scope=bogus&id=x", nil)
		rec := httptest.NewRecorder()
		s.chatUpload(rec, req)
		if rec.Code != http.StatusBadRequest {
			t.Fatalf("status code = %d, want = 400 (body %q)", rec.Code, rec.Body.String())
		}
		got := decodeErrorField(t, rec.Body.Bytes())
		if want := "The scope value must be one of task, session, or staging"; got != want {
			t.Fatalf("response message = %q, want = %q", got, want)
		}
		assertEnglishError(t, "scope-invalid", got)
	})

	t.Run("bad-id", func(t *testing.T) {
		s := &Server{}
		// scope=session (not a task), so the id validation returns before the
		// Manager is touched.
		req := httptest.NewRequest(http.MethodPost, "/api/chat/upload?scope=session&id=../evil", nil)
		rec := httptest.NewRecorder()
		s.chatUpload(rec, req)
		if rec.Code != http.StatusBadRequest {
			t.Fatalf("status code = %d, want = 400 (body %q)", rec.Code, rec.Body.String())
		}
		got := decodeErrorField(t, rec.Body.Bytes())
		if want := "Invalid id"; got != want {
			t.Fatalf("response message = %q, want = %q", got, want)
		}
		assertEnglishError(t, "bad-id", got)
	})

	t.Run("no-file", func(t *testing.T) {
		s := &Server{m: &Manager{dir: t.TempDir()}}
		body, ctype := noFileBody()
		req := httptest.NewRequest(http.MethodPost, "/api/chat/upload?scope=session&id=sess1", body)
		req.Header.Set("Content-Type", ctype)
		rec := httptest.NewRecorder()
		s.chatUpload(rec, req)
		if rec.Code != http.StatusBadRequest {
			t.Fatalf("status code = %d, want = 400 (body %q)", rec.Code, rec.Body.String())
		}
		got := decodeErrorField(t, rec.Body.Bytes())
		if want := "There is no file to upload (form field file)"; got != want {
			t.Fatalf("response message = %q, want = %q", got, want)
		}
		assertEnglishError(t, "no-file", got)
	})

	t.Run("task-deleting", func(t *testing.T) {
		s := &Server{m: &Manager{tasks: map[string]*Task{"t1": {ID: "t1"}}}, engine: &Engine{}}
		s.engine.deleting.Store("t1", true)
		req := httptest.NewRequest(http.MethodPost, "/api/chat/upload?scope=task&id=t1", nil)
		rec := httptest.NewRecorder()
		s.chatUpload(rec, req)
		if rec.Code != http.StatusConflict {
			t.Fatalf("status code = %d, want = 409 (body %q)", rec.Code, rec.Body.String())
		}
		got := decodeErrorField(t, rec.Body.Bytes())
		if want := "The task is being deleted, so attachments cannot be uploaded"; got != want {
			t.Fatalf("response message = %q, want = %q", got, want)
		}
		assertEnglishError(t, "task-deleting", got)
	})
}
