package server

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// Regression guard for the user-facing responses of server.go (F3b-server.go +
// F34) under the 2026-11-25 English-only runtime. Handler responses go through
// writeErr → trMsg, so the HTTP-level tests below pin the English catalog
// values (assertEnglishError: no Hangul, no Han). The response body extraction
// reuses decodeErrorField from the task_categories test (same package server).
// Scope: (1) F3b: 24 writeErr sites + the two fmt.Errorf messages
// validateTaskProfileIDs exposes via writeErr, (2) F34: five user-facing sites
// that bypass writeErr (the three chatUnavailableReason returns + the testLLM
// and web-search probe writeJSON errors), (3) F34(d): the three rule-mode chat
// fallbackChat responses (two acks + the status summary); the multi-language
// trigger aliases (intent/hint in Korean or Chinese) are input parsing and are
// covered separately below. Prompts, tool descriptions, seed intent summaries,
// the default title, and logs are deliberately kept in the source language and
// are out of scope here.

// TestServerErrorConstantsLocalized asserts every response constant is English
// (trMsg is the identity under the English-only runtime). Format-string
// constants (%d) are also checked after formatting with representative
// arguments.
func TestServerErrorConstantsLocalized(t *testing.T) {
	plain := map[string]string{
		"intent_control":        errTaskDeletingIntentControl,
		"intent_rerun":          errTaskDeletingIntentRerun,
		"intent_not_rerunnable": errIntentNotRerunnable,
		"source_invalid":        errCreateTaskSourceInvalid,
		"intercept_rules":       errCreateTaskInterceptRules,
		"category_invalid":      errCreateTaskCategoryInvalid,
		"company_invalid":       errCreateTaskCompanyInvalid,
		"llm_profile_invalid":   errLLMProfileInvalid,
		"asset_store_disabled":  errAssetStoreDisabled,
		"asset_id_required":     errAssetIDRequired,
		"python_not_detected":   errPythonNotDetected,
		"notify_base_url":       errNotifyBaseURLScheme,
		"notify_digest":         errNotifyDigestRange,
		"new_session":           errTaskDeletingNewSession,
		"new_message":           errTaskDeletingNewMessage,
		"main_agent_busy":       errMainAgentBusy,
		// F34: user-facing responses that bypass writeErr.
		"chat_no_profile":       errChatNoLLMProfile,
		"chat_no_active":        errChatNoActiveLLMProfile,
		"chat_not_ready":        errChatLLMNotReady,
		"llm_test_no_api_key":   errLLMTestNoAPIKey,
		"web_search_no_results": errWebSearchProbeNoResults,
		// F34(d): the two rule-mode fallbackChat acks (the input text is appended).
		"fallback_intent": fallbackIntentInjected,
		"fallback_hint":   fallbackHintRecorded,
	}
	for label, msg := range plain {
		assertEnglishError(t, label, msg)
	}

	formatted := map[string]string{
		"source_limit":     fmt.Sprintf(errCreateTaskSourceLimit, 8),
		"source_not_found": fmt.Sprintf(errCreateTaskSourceNotFound, 999),
		"company_limit":    fmt.Sprintf(errCreateTaskCompanyLimit, 32),
		"llm_profile_404":  fmt.Sprintf(errLLMProfileNotFound, 7),
		// F34(d): rule-mode status summary (asset / pending-intent / confirmed-finding counts substituted).
		"fallback_status": fmt.Sprintf(fallbackChatStatus, 3, 2, 1),
	}
	for label, msg := range formatted {
		assertEnglishError(t, label, msg)
	}
}

// TestServerHandlersResponsesEnglish drives the handler paths that finish
// without touching the DB all the way to the real HTTP response body, checking
// that the cataloged constants actually land in the response as their English
// values (writeErr runs trMsg, and ActiveLanguage is "en" since the 2026-11-25
// English-only conversion). Paths that would need DB/engine/asset-store state
// (invalid category/company, missing LLM config, python probe, notify settings,
// main-agent busy) are pinned by the constants test above instead.
func TestServerHandlersResponsesEnglish(t *testing.T) {
	// Server with the deleting barrier up: beginTaskOperation / IsDeleting
	// report "being deleted".
	deletingServer := func() *Server {
		s := &Server{m: &Manager{tasks: map[string]*Task{"t1": {ID: "t1"}}}, engine: &Engine{}}
		s.engine.deleting.Store("t1", true)
		return s
	}
	// Server with no barrier: proceeds into input validation.
	liveServer := func() *Server {
		return &Server{m: &Manager{tasks: map[string]*Task{"t1": {ID: "t1"}}}, engine: &Engine{}}
	}

	cases := []struct {
		name    string
		req     func() *http.Request
		handler func(*Server) http.HandlerFunc
		server  func() *Server
		code    int
		want    string
	}{
		{
			name: "controlIntent/task-deleting",
			req: func() *http.Request {
				r := httptest.NewRequest(http.MethodPost, "/api/tasks/t1/intents/5/control", strings.NewReader(`{"action":"pause"}`))
				r.SetPathValue("id", "t1")
				r.SetPathValue("iid", "5")
				return r
			},
			handler: func(s *Server) http.HandlerFunc { return s.controlIntent },
			server:  deletingServer,
			code:    http.StatusConflict,
			want:    "The intent cannot be controlled because the task is being deleted",
		},
		{
			name: "rerunIntent/task-deleting",
			req: func() *http.Request {
				r := httptest.NewRequest(http.MethodPost, "/api/tasks/t1/intents/5/rerun", nil)
				r.SetPathValue("id", "t1")
				r.SetPathValue("iid", "5")
				return r
			},
			handler: func(s *Server) http.HandlerFunc { return s.rerunIntent },
			server:  deletingServer,
			code:    http.StatusConflict,
			want:    "The task is being deleted, so the intent cannot be re-run",
		},
		{
			name: "rerunBlocked/task-deleting",
			req: func() *http.Request {
				r := httptest.NewRequest(http.MethodPost, "/api/tasks/t1/intents/rerun-blocked", nil)
				r.SetPathValue("id", "t1")
				return r
			},
			handler: func(s *Server) http.HandlerFunc { return s.rerunBlocked },
			server:  deletingServer,
			code:    http.StatusConflict,
			want:    "The task is being deleted, so the intent cannot be re-run",
		},
		{
			name: "createTask/source-limit",
			req: func() *http.Request {
				// MaxTaskSourceCount=8 → 9 ids exceed the cap (returned before the loop).
				r := httptest.NewRequest(http.MethodPost, "/api/tasks", strings.NewReader(
					`{"goal":"goal","source_task_ids":["1","2","3","4","5","6","7","8","9"]}`))
				return r
			},
			handler: func(s *Server) http.HandlerFunc { return s.createTask },
			server:  liveServer,
			code:    http.StatusBadRequest,
			want:    "You can link up to 8 source tasks",
		},
		{
			name: "createTask/source-invalid",
			req: func() *http.Request {
				r := httptest.NewRequest(http.MethodPost, "/api/tasks", strings.NewReader(
					`{"goal":"goal","source_task_ids":["abc"]}`))
				return r
			},
			handler: func(s *Server) http.HandlerFunc { return s.createTask },
			server:  liveServer,
			code:    http.StatusBadRequest,
			want:    "The source task id is invalid or duplicated",
		},
		{
			name: "createTask/source-not-found",
			req: func() *http.Request {
				// 999 is absent from the tasks map → not found (map lookup, no DB).
				r := httptest.NewRequest(http.MethodPost, "/api/tasks", strings.NewReader(
					`{"goal":"goal","source_task_ids":["999"]}`))
				return r
			},
			handler: func(s *Server) http.HandlerFunc { return s.createTask },
			server:  liveServer,
			code:    http.StatusBadRequest,
			want:    "Source task #999 not found",
		},
		{
			name: "createTask/company-limit",
			req: func() *http.Request {
				// MaxTaskCompanyCount=32 → 33 ids fail in NormalizeTaskCompanyIDs (pure function).
				ids := make([]string, 33)
				for i := range ids {
					ids[i] = fmt.Sprintf("%d", i+1)
				}
				body := `{"goal":"goal","company_ids":[` + strings.Join(ids, ",") + `]}`
				return httptest.NewRequest(http.MethodPost, "/api/tasks", strings.NewReader(body))
			},
			handler: func(s *Server) http.HandlerFunc { return s.createTask },
			server:  liveServer,
			code:    http.StatusBadRequest,
			want:    "The linked companies are invalid: you can select at most 32 valid companies",
		},
		{
			name: "createTask/llm-profile-invalid",
			req: func() *http.Request {
				// llm_profile_ids:[0] → validateTaskProfileIDs returns before loadProfileConfig (DB).
				r := httptest.NewRequest(http.MethodPost, "/api/tasks", strings.NewReader(
					`{"goal":"goal","llm_profile_ids":[0]}`))
				return r
			},
			handler: func(s *Server) http.HandlerFunc { return s.createTask },
			server:  liveServer,
			code:    http.StatusBadRequest,
			want:    "The LLM configuration id is invalid or duplicated",
		},
		{
			name: "taskCoverageGraph/asset-store-disabled",
			req: func() *http.Request {
				r := httptest.NewRequest(http.MethodGet, "/api/tasks/t1/coverage-graph", nil)
				r.SetPathValue("id", "t1")
				return r
			},
			handler: func(s *Server) http.HandlerFunc { return s.taskCoverageGraph },
			server:  liveServer, // Manager.assets==nil → Assets()==nil → 503
			code:    http.StatusServiceUnavailable,
			want:    "The asset store is not enabled",
		},
		{
			name: "taskAssetRefs/asset-id-required",
			req: func() *http.Request {
				// No asset_id query → ParseInt("")=0 → <=0 → 400 (before Assets() is called).
				r := httptest.NewRequest(http.MethodGet, "/api/tasks/t1/asset-refs", nil)
				r.SetPathValue("id", "t1")
				return r
			},
			handler: func(s *Server) http.HandlerFunc { return s.taskAssetRefs },
			server:  liveServer,
			code:    http.StatusBadRequest,
			want:    "asset_id is required",
		},
		{
			// F34(b): with profile_id empty (no DB lookup) and api_key empty,
			// testLLM returns writeJSON{ok:false,error} before TestConnection
			// (status 200). liveServer has llmCfg.APIKey=="" too, so there is no
			// global fallback key either.
			name: "testLLM/no-api-key",
			req: func() *http.Request {
				return httptest.NewRequest(http.MethodPost, "/api/llm/test", strings.NewReader(`{}`))
			},
			handler: func(s *Server) http.HandlerFunc { return s.testLLM },
			server:  liveServer,
			code:    http.StatusOK,
			want:    "No API Key was provided",
		},
	}

	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			s := c.server()
			rec := httptest.NewRecorder()
			c.handler(s)(rec, c.req())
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

// TestChatUnavailableReasonEnglish checks that the reason F34(a)'s
// chatUnavailableReason() actually hands to the user resolves to the English
// catalog value of errChatLLMNotReady. With pg nil (no DB in tests) it falls
// straight through the "not ready" path, so that return value is asserted
// directly. The other two reasons (no config / no active config) need pg (DB)
// and are pinned by the constants test above.
func TestChatUnavailableReasonEnglish(t *testing.T) {
	s := &Server{m: &Manager{}} // m.pg == nil → third return path
	got := s.chatUnavailableReason()
	const want = "Cannot start a conversation because the LLM is not ready: in System → LLM Settings, make sure there is an available and enabled configuration"
	if got != want {
		t.Fatalf("chatUnavailableReason() = %q, want = %q", got, want)
	}
	assertEnglishError(t, "chat_not_ready", got)
}

// TestFallbackCommandParsing checks that the rule-mode chat trigger-keyword
// parsing (fallbackCommand) keeps recognizing the Korean intent/hint aliases
// alongside the existing Chinese and English triggers, and returns the
// argument with only the keyword stripped. It is pure input parsing that never
// touches the Store or DB, so it runs without one. Removing the Korean aliases
// breaks the korean-* cases; removing the Chinese/English triggers breaks those
// cases (non-vacuousness). The Korean/Chinese strings here are chat input, not
// output, so they are intentionally not English; they are held as \uXXXX
// escapes so the repo itself contains no literal CJK while the alias coverage
// stays byte-identical to what users type.
func TestFallbackCommandParsing(t *testing.T) {
	cases := []struct {
		name, in, cmd, text string
	}{
		{"korean-intent", "\uc758\ub3c4 SQLi \uc8fc\uc785\uc810 \uba3c\uc800 \ud655\uc778", "intent", "SQLi \uc8fc\uc785\uc810 \uba3c\uc800 \ud655\uc778"},
		{"korean-hint", "\ud78c\ud2b8 \ub85c\uadf8\uc778 \ud3fc\ubd80\ud130 \ubcf4\ub77c", "hint", "\ub85c\uadf8\uc778 \ud3fc\ubd80\ud130 \ubcf4\ub77c"},
		{"chinese-intent", "\u610f\u56fe \u626b\u63cf\u7aef\u53e3", "intent", "\u626b\u63cf\u7aef\u53e3"}, // backwards compatibility
		{"chinese-hint", "\u63d0\u793a \u770b\u767b\u5f55", "hint", "\u770b\u767b\u5f55"},                 // backwards compatibility
		{"english-intent", "intent scan ports", "intent", "scan ports"},
		{"english-hint", "hint try admin:admin", "hint", "try admin:admin"},
		{"status-korean", "\uc9c0\uae08 \uc0c1\ud669 \uc54c\ub824\uc918", "", "\uc9c0\uae08 \uc0c1\ud669 \uc54c\ub824\uc918"},
		{"status-empty", "   ", "", ""},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			cmd, text := fallbackCommand(c.in)
			if cmd != c.cmd || text != c.text {
				t.Fatalf("fallbackCommand(%q) = (%q, %q), want = (%q, %q)", c.in, cmd, text, c.cmd, c.text)
			}
		})
	}
}
