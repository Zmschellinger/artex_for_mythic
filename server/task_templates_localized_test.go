package server

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/Autumn-27/artex/db"
)

// TestTaskTemplateErrorConstantsLocalized guards the F3b task-template bundle:
// every user-facing string the task-template API returns must be English with no
// leftover Korean Hangul or Chinese Han characters. The format constant is
// checked after formatting so the %s/%d verbs resolve to a concrete message.
func TestTaskTemplateErrorConstantsLocalized(t *testing.T) {
	assertEnglishError(t, "request-too-large", errTaskTemplateRequestTooLarge)
	assertEnglishError(t, "name-conflict", errTaskTemplateNameConflict)
	assertEnglishError(t, "rule-invalid", errTaskTemplateRuleInvalid)
	assertEnglishError(t, "no-fields", errTaskTemplateNoFields)
	assertEnglishError(t, "field-too-long",
		fmt.Sprintf(errTaskTemplateFieldTooLongFmt, "name", db.MaxTaskTemplateNameRunes))
}

// TestTaskTemplateResponsesEnglish drives the real response paths that do not
// touch the database: the body decoder rejects an oversized request, the field
// validator rejects an over-length name, and writeTaskTemplateErr maps the
// name-conflict sentinel to the 409 body. Each message is the English catalog
// value (writeErr → trMsg, or trMsg inside the validator).
func TestTaskTemplateResponsesEnglish(t *testing.T) {
	// decodeTaskTemplateRequest — MaxBytesReader errors on an oversized body
	// before any DB access, so the 413 message is produced on its own.
	body := `{"name":"` + strings.Repeat("a", maxTaskTemplateRequestBytes+1) + `"}`
	req := httptest.NewRequest(http.MethodPost, "/api/task-templates", strings.NewReader(body))
	rec := httptest.NewRecorder()
	var decoded taskTemplateRequest
	if _, ok := decodeTaskTemplateRequest(rec, req, &decoded); ok {
		t.Fatalf("too-large: decoding should not pass (status=%d)", rec.Code)
	}
	if rec.Code != http.StatusRequestEntityTooLarge {
		t.Fatalf("too-large status=%d, want 413", rec.Code)
	}
	got := decodeErrorField(t, rec.Body.Bytes())
	if want := "The request body is too large"; got != want {
		t.Fatalf("too-large: message = %q, want %q", got, want)
	}
	assertEnglishError(t, "too-large", got)

	// validateTaskTemplateRequest — a name past the rune limit returns the
	// English field-too-long error (the validator trMsg's the template itself).
	longName := strings.Repeat("\uac00", db.MaxTaskTemplateNameRunes+1)
	err := validateTaskTemplateRequest(taskTemplateRequest{Name: &longName})
	if err == nil {
		t.Fatal("name-too-long: validation should not pass")
	}
	if want := "name can be at most 120 characters"; err.Error() != want {
		t.Fatalf("name-too-long: message = %q, want %q", err.Error(), want)
	}
	assertEnglishError(t, "name-too-long", err.Error())

	// writeTaskTemplateErr — the name-conflict sentinel maps to the 409 with
	// the English catalog body.
	rec = httptest.NewRecorder()
	writeTaskTemplateErr(rec, db.ErrTaskTemplateNameConflict)
	if rec.Code != http.StatusConflict {
		t.Fatalf("name-conflict status=%d, want 409", rec.Code)
	}
	got = decodeErrorField(t, rec.Body.Bytes())
	if want := "This template name already exists"; got != want {
		t.Fatalf("name-conflict-response: message = %q, want %q", got, want)
	}
	assertEnglishError(t, "name-conflict-response", got)
}
