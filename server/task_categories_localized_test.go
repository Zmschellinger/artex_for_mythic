package server

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/Autumn-27/artex/db"
)

// decodeErrorField pulls the "error" string out of a writeErr JSON body so the
// English-ness of the user-facing message can be asserted.
func decodeErrorField(t *testing.T, body []byte) string {
	t.Helper()
	var resp struct {
		Error string `json:"error"`
	}
	if err := json.Unmarshal(body, &resp); err != nil {
		t.Fatalf("failed to parse response JSON: %v (body %s)", err, body)
	}
	return resp.Error
}

// TestTaskCategoryErrorConstantsLocalized pins that every user-facing error
// literal in task_categories.go is English (no Hangul, no Chinese Han). If
// anyone reverts one to Korean or Chinese, this fails.
func TestTaskCategoryErrorConstantsLocalized(t *testing.T) {
	cases := map[string]string{
		"errTaskCatRequestTooLarge": errTaskCatRequestTooLarge,
		"errTaskCatNameEmpty":       errTaskCatNameEmpty,
		"errTaskCatNameTooLong":     errTaskCatNameTooLong,
		"errTaskCatNameConflict":    errTaskCatNameConflict,
		"errTaskCatInvalidID":       errTaskCatInvalidID,
		"errTaskCatBatchSizeFmt":    fmt.Sprintf(errTaskCatBatchSizeFmt, db.MaxTaskCategoryBatchSize),
	}
	for label, msg := range cases {
		assertEnglishError(t, label, msg)
	}
}

// TestTaskCategoryResponsesEnglish drives the validators that never touch the
// database and confirms the English catalog value actually lands in the HTTP
// body (writeErr → trMsg, ActiveLanguage "en"). The request decoder and id
// parser work on the body alone, writeTaskCategoryError maps a db sentinel, and
// the batch-size guard returns before s.m is read.
func TestTaskCategoryResponsesEnglish(t *testing.T) {
	// decodeTaskCategoryRequest — body-only validation, no DB.
	decodeCase := func(name, body, want string) {
		t.Helper()
		req := httptest.NewRequest(http.MethodPost, "/api/task-categories", strings.NewReader(body))
		rec := httptest.NewRecorder()
		if _, ok := decodeTaskCategoryRequest(rec, req); ok {
			t.Fatalf("%s: validation should not pass (status=%d)", name, rec.Code)
		}
		got := decodeErrorField(t, rec.Body.Bytes())
		if got != want {
			t.Fatalf("%s: message = %q, want %q", name, got, want)
		}
		assertEnglishError(t, name, got)
	}
	decodeCase("name-empty", `{"name":"   "}`, "The category name cannot be empty")
	decodeCase("name-too-long",
		`{"name":"`+strings.Repeat("\uac00", db.MaxTaskCategoryNameRunes+1)+`"}`,
		"The category name can be at most 80 characters")
	// The body exceeds maxTaskCategoryRequestBytes, so MaxBytesReader errors mid-decode.
	decodeCase("too-large",
		`{"name":"`+strings.Repeat("a", maxTaskCategoryRequestBytes+1)+`"}`,
		"The request body is too large")

	// parseCategoryIDField — a zero/negative category_id is rejected.
	rec := httptest.NewRecorder()
	if _, ok := parseCategoryIDField(rec, json.RawMessage("0")); ok {
		t.Fatal("invalid id should not pass")
	}
	got := decodeErrorField(t, rec.Body.Bytes())
	if want := "The task category id is invalid"; got != want {
		t.Fatalf("invalid-id: message = %q, want %q", got, want)
	}
	assertEnglishError(t, "invalid-id", got)

	// writeTaskCategoryError — the name-conflict sentinel maps to the 409 with
	// the English catalog body.
	rec = httptest.NewRecorder()
	writeTaskCategoryError(rec, db.ErrTaskCategoryNameConflict)
	if rec.Code != http.StatusConflict {
		t.Fatalf("conflict status=%d, want 409", rec.Code)
	}
	got = decodeErrorField(t, rec.Body.Bytes())
	if want := "The category name already exists"; got != want {
		t.Fatalf("name-conflict: message = %q, want %q", got, want)
	}
	assertEnglishError(t, "name-conflict", got)

	// Batch move — an empty selection is rejected before any DB access, so a
	// zero-value Server reaches the guard without dereferencing s.m.
	req := httptest.NewRequest(http.MethodPost, "/api/tasks/category/batch",
		strings.NewReader(`{"task_ids":[],"category_id":null}`))
	rec = httptest.NewRecorder()
	(&Server{}).updateTasksCategoryBatch(rec, req)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("empty batch status=%d, want 400 (body %s)", rec.Code, rec.Body.String())
	}
	got = decodeErrorField(t, rec.Body.Bytes())
	if want := "The number of task_ids must be between 1 and 100"; got != want {
		t.Fatalf("batch-size: message = %q, want %q", got, want)
	}
	assertEnglishError(t, "batch-size", got)
}
