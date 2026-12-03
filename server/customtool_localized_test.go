package server

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/Autumn-27/artex/db"
)

// Regression guard keeping the validation error responses that the custom-tool
// CRUD and test-run endpoints of customtool.go return through writeErr
// English-only. The English judgment uses assertEnglishError (no Hangul, no
// Han) from F3a; the response-body extraction reuses decodeErrorField from the
// task_categories test (same package server). The actool.Errorf tool results
// and the tool-schema descriptions the agent reads sit behind the brain
// boundary, are not translation targets, and are not touched here either.

// TestCustomToolErrorConstantsLocalized asserts all eight constants exposed
// through writeErr are English. Two of them (errCustomToolKeyExists,
// errCustomToolEditCustomOnly) are only reachable after the handler passes
// pg.GetTool (DB), so the real HTTP test below never reaches them. They are
// pinned as constants, and "which branch uses which constant" was verified by
// code-path tracing (same verification density as the goals_api / task_control
// DB paths).
func TestCustomToolErrorConstantsLocalized(t *testing.T) {
	for _, c := range []struct{ name, msg string }{
		{"keyFormat", errCustomToolKeyFormat},
		{"kindInvalid", errCustomToolKindInvalid},
		{"httpSchemaRequired", errCustomToolHTTPSchemaRequired},
		{"keyExists", errCustomToolKeyExists},
		{"editCustomOnly", errCustomToolEditCustomOnly},
		{"badBody", errCustomToolBadBody},
		{"shellNoExec", errCustomToolShellNoExec},
		{"unknownKindPrefix", errCustomToolUnknownKindPrefix},
	} {
		assertEnglishError(t, "customtool."+c.name, c.msg)
	}
}

// newCustomToolServer builds a Server that passes the pg gate (s.pg) without a
// real DB connection. &db.DB{} has a nil embedded *sql.DB, but the pointer
// itself is non-nil, so pg() returns it instead of writing a 503. The
// validation branches below all return before any real DB call such as
// pg.GetTool, so the nil DB is never dereferenced (verified by code path).
func newCustomToolServer() *Server {
	return &Server{m: &Manager{pg: &db.DB{}}}
}

// TestCustomToolCreateValidationEnglish drives the three input-validation paths
// of pgCreateCustomTool over real HTTP and asserts the English catalog values
// in the response body. All three return before pg.GetTool (line 68).
func TestCustomToolCreateValidationEnglish(t *testing.T) {
	cases := []struct {
		name, body, want string
	}{
		{"bad-key", `{"key":"BadKey","kind":"command"}`, "key must start with a lowercase letter and may contain only lowercase letters, digits, and underscores"},
		{"bad-kind", `{"key":"goodkey","kind":"bogus"}`, "The kind value must be one of command, script, http, or shell"},
		{"http-no-schema", `{"key":"goodkey","kind":"http"}`, "The http tool requires a parameter JSON Schema (it cannot be empty)"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			s := newCustomToolServer()
			req := httptest.NewRequest(http.MethodPost, "/api/tools/custom", strings.NewReader(c.body))
			rec := httptest.NewRecorder()
			s.pgCreateCustomTool(rec, req)
			if rec.Code != 400 && rec.Code != 409 {
				t.Fatalf("expected a validation error status, got %d (body %q)", rec.Code, rec.Body.String())
			}
			got := decodeErrorField(t, rec.Body.Bytes())
			if got != c.want {
				t.Fatalf("response body mismatch: got %q want %q", got, c.want)
			}
			assertEnglishError(t, "customtool.create."+c.name, got)
		})
	}
}

// TestCustomToolTestRunValidationEnglish drives the input-validation paths of
// pgTestCustomTool over real HTTP. bad-body and shell surface the English
// catalog values; none of the paths makes a DB call.
func TestCustomToolTestRunValidationEnglish(t *testing.T) {
	cases := []struct {
		name, body, want string
	}{
		{"bad-body", `not-json`, "The request body is invalid"},
		{"shell", `{"kind":"shell"}`, "A shell-type tool is a bash environment declaration, so there is nothing to execute"},
		{"unknown-kind", `{"kind":"bogus"}`, "Unknown tool type: bogus"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			s := newCustomToolServer()
			req := httptest.NewRequest(http.MethodPost, "/api/tools/custom/test", strings.NewReader(c.body))
			rec := httptest.NewRecorder()
			s.pgTestCustomTool(rec, req)
			if rec.Code != 400 {
				t.Fatalf("expected status 400, got %d (body %q)", rec.Code, rec.Body.String())
			}
			got := decodeErrorField(t, rec.Body.Bytes())
			if got != c.want {
				t.Fatalf("response body mismatch: got %q want %q", got, c.want)
			}
			assertEnglishError(t, "customtool.test."+c.name, got)
		})
	}
}
