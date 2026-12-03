package server

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
)

// TestWorkspaceErrorConstantsLocalized guards F3b (workspace.go): every user-facing
// error string the workspace file manager hands back must be English (no Hangul,
// no Chinese Han). Reverting any literal to Korean or Chinese fails this test. The
// constants are DB-independent, so this always runs (no postgres needed).
func TestWorkspaceErrorConstantsLocalized(t *testing.T) {
	for label, msg := range map[string]string{
		"illegalPath":      errWsIllegalPath,
		"pathNotFound":     errWsPathNotFound,
		"notDir":           errWsNotDir,
		"fileNotFound":     errWsFileNotFound,
		"isDir":            errWsIsDir,
		"targetIsDir":      errWsTargetIsDir,
		"cannotDeleteRoot": errWsCannotDeleteRoot,
		"uploadDirMissing": errWsUploadDirMissing,
		"uploadParse":      errWsUploadParse,
		"noUploadFile":     errWsNoUploadFile,
	} {
		assertEnglishError(t, label, msg)
	}
}

// wsErrBody pulls the {"error": "..."} string writeErr produces.
func wsErrBody(t *testing.T, rec *httptest.ResponseRecorder) string {
	t.Helper()
	var out struct {
		Error string `json:"error"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
		t.Fatalf("failed to parse response JSON: %v (body %q)", err, rec.Body.String())
	}
	return out.Error
}

// TestWorkspaceHandlerResponsesEnglish drives the workspace file-manager
// handlers over real HTTP. They only touch s.m.dir and the filesystem (never
// s.m.pg), so a temp-dir Manager is enough — no DB. This proves the English
// catalog values of the constants actually land in the HTTP response body
// (writeErr → trMsg, ActiveLanguage "en"), not just that the catalog holds them.
func TestWorkspaceHandlerResponsesEnglish(t *testing.T) {
	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, "sub"), 0o755); err != nil {
		t.Fatal(err)
	}
	s := &Server{m: &Manager{dir: dir}}

	cases := []struct {
		name    string
		handler http.HandlerFunc
		req     *http.Request
		code    int
		want    string
	}{
		{"read-missing", s.wsRead, httptest.NewRequest(http.MethodGet, "/api/workspace/read?path=nope.txt", nil), 404, "The file does not exist"},
		{"read-dir", s.wsRead, httptest.NewRequest(http.MethodGet, "/api/workspace/read?path=sub", nil), 400, "It is a directory, so it cannot be read as a file"},
		{"list-missing", s.wsList, httptest.NewRequest(http.MethodGet, "/api/workspace/list?path=nope", nil), 404, "The path does not exist"},
		{"list-not-dir", s.wsList, nil, 400, "Not a directory"}, // req built below (needs a real file)
		{"delete-root", s.wsDelete, httptest.NewRequest(http.MethodDelete, "/api/workspace/delete?path=", nil), 400, "The workspace root directory cannot be deleted"},
	}

	// list-not-dir needs an actual file to point at.
	if err := os.WriteFile(filepath.Join(dir, "a.txt"), []byte("hi"), 0o644); err != nil {
		t.Fatal(err)
	}
	cases[3].req = httptest.NewRequest(http.MethodGet, "/api/workspace/list?path=a.txt", nil)

	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			rec := httptest.NewRecorder()
			c.handler(rec, c.req)
			if rec.Code != c.code {
				t.Fatalf("status = %d, want %d (body %q)", rec.Code, c.code, rec.Body.String())
			}
			got := wsErrBody(t, rec)
			if got != c.want {
				t.Fatalf("error = %q, want %q", got, c.want)
			}
			assertEnglishError(t, c.name, got)
		})
	}
}
