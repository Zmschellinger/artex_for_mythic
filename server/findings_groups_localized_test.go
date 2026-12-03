package server

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// Regression guard keeping the user-facing messages of findings_groups.go
// English-only. The English judgment reuses assertEnglishError (no Hangul, no
// Han) from F3a.

// TestDeepenFindingBodyTooLargeEnglish checks over real HTTP that the
// body-too-large (413) response carries the English catalog value. The path
// returns at the MaxBytesReader decode stage, before s.m.pg (DB) is reached,
// so an empty Server runs it to the end.
func TestDeepenFindingBodyTooLargeEnglish(t *testing.T) {
	s := &Server{}
	body := `{"description":"` + strings.Repeat("a", 33<<10) + `"}`
	req := httptest.NewRequest(http.MethodPost, "/api/exploration/findings/1/deepen", strings.NewReader(body))
	req.SetPathValue("id", "1")
	rec := httptest.NewRecorder()
	s.deepenFinding(rec, req)

	if rec.Code != http.StatusRequestEntityTooLarge {
		t.Fatalf("status code = %d, want = %d (body %q)", rec.Code, http.StatusRequestEntityTooLarge, rec.Body.String())
	}
	var resp struct {
		Error string `json:"error"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
		t.Fatalf("failed to parse response JSON: %v (body %q)", err, rec.Body.String())
	}
	const want = "The request body is too large"
	if resp.Error != want {
		t.Fatalf("response message = %q, want = %q", resp.Error, want)
	}
	assertEnglishError(t, "body_too_large", resp.Error)
}

// TestFindingFollowUpAuditSummaryLocalized asserts the follow-up-intent audit
// summary constant is English. AddFindingFollowUpIntent, which stores this
// summary, needs a DB transaction and cannot run to the end on this host
// without one, so the constant itself is pinned. This summary is display-only
// text for the activity timeline, separate from the intent payload the agent
// reads (the user-typed description).
func TestFindingFollowUpAuditSummaryLocalized(t *testing.T) {
	assertEnglishError(t, "follow_up_summary", auditFindingFollowUpSummary)
}
