package notify

import (
	"context"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
)

// This file guards the F4-4/5 localization (telegram, webhook, and the shared
// HTTP transport layer) against regressions. It catches telegram.go message
// labels and batch titles, webhook.go config validation errors, http.go
// transport errors, and validateHTTPURL (shared by five channels) reverting
// to Chinese. The helpers hasHan/hasHangul/assertEnglish live in
// notify_localized_test.go (same package).
//
// All data (name, class, asset, summary) stays ASCII. That way the "zero Han
// in the whole output" assertion pinpoints skeleton-label regressions rather
// than content. Severity/status labels have been English since F4-1, so they
// appear as plain English (not Han) in the output and pass the assertion.

// TestTelegramItemLabelsLocalized turns on every label branch of the
// single-item Telegram message, then verifies the skeleton is English and
// Han-free.
func TestTelegramItemLabelsLocalized(t *testing.T) {
	m := Message{
		HomeURL: "https://example.com/panel",
		Items: []Item{{
			Name:       "sqli-login", // Title() = Name
			VulnClass:  "injection",  // must differ from Title() so the class line renders
			Severity:   "high",       // SeverityLabel → High
			Summary:    "login form is injectable",
			Assets:     []string{"host-a.example.com"},
			DetailURL:  "https://example.com/f/1",
			FromStatus: "pending", // IsStatusChange()=true → status-change line
			ToStatus:   "fixed",
		}},
	}
	out, kept := telegramHTML(m)
	if kept != 1 {
		t.Fatalf("single-item message must report 1, got %d", kept)
	}
	if hasHan(out) {
		t.Errorf("Chinese characters remain in the Telegram body:\n%s", out)
	}
	for _, want := range []string{"Status change", "Class", "Asset", "Summary", "View details"} {
		if !strings.Contains(out, want) {
			t.Errorf("Telegram body is missing the %q label:\n%s", want, out)
		}
	}
}

// TestTelegramBatchTitleLocalized verifies that the overflow and time-window
// branches of the batch (digest) title render in English. It must match
// markdownTitle character for character, or channels end up mixed-language.
func TestTelegramBatchTitleLocalized(t *testing.T) {
	items := []Item{{Name: "a", Severity: "high"}, {Name: "b", Severity: "low"}}

	// Overflow + time window: summary, total, first N, remaining, next message,
	// last N minutes.
	over := telegramBatchTitle(Message{WindowMinutes: 30}, items, 5)
	assertEnglish(t, "telegramBatchTitle(overflow)", over)
	for _, want := range []string{"Finding summary · 5 total", "showing the first 2", "remaining 3", "next message", "Last 30 minutes"} {
		if !strings.Contains(over, want) {
			t.Errorf("overflow title is missing %q: %q", want, over)
		}
	}

	// No overflow + no time window: there must be no next-message note.
	full := telegramBatchTitle(Message{}, items, 2)
	assertEnglish(t, "telegramBatchTitle(full)", full)
	if !strings.Contains(full, "Finding summary · 2 total") {
		t.Errorf("full title must contain 'Finding summary · 2 total': %q", full)
	}
	if strings.Contains(full, "next message") {
		t.Errorf("'next message' note must not appear without overflow: %q", full)
	}
}

// TestTelegramValidateLocalized verifies that the missing-required-field
// errors are in English and say which field is empty. The technical terms
// Bot Token and Chat ID are preserved verbatim.
func TestTelegramValidateLocalized(t *testing.T) {
	if err := (telegramChannel{}).Validate(map[string]any{}); err == nil {
		t.Fatal("missing bot_token must fail validation")
	} else {
		assertEnglish(t, "telegram Validate(bot_token)", err.Error())
		if !strings.Contains(err.Error(), "bot token") {
			t.Errorf("must report the missing Bot Token: %q", err.Error())
		}
	}
	if err := (telegramChannel{}).Validate(map[string]any{"bot_token": "t"}); err == nil {
		t.Fatal("missing chat_id must fail validation")
	} else {
		assertEnglish(t, "telegram Validate(chat_id)", err.Error())
		if !strings.Contains(err.Error(), "chat ID") {
			t.Errorf("must report the missing Chat ID: %q", err.Error())
		}
	}
}

// TestWebhookValidateLocalized verifies that the three generic webhook config
// validation errors are in English and each explains the cause of the problem.
func TestWebhookValidateLocalized(t *testing.T) {
	if err := (webhookChannel{}).Validate(map[string]any{}); err == nil {
		t.Fatal("missing url must fail validation")
	} else {
		assertEnglish(t, "webhook Validate(url)", err.Error())
		if !strings.Contains(err.Error(), "target URL") {
			t.Errorf("must report the missing target URL: %q", err.Error())
		}
	}
	// Unsupported method: English + the allowlist surfaced.
	if err := (webhookChannel{}).Validate(map[string]any{"url": "https://example.com/hook", "method": "DELETE"}); err == nil {
		t.Fatal("DELETE must fail validation")
	} else {
		assertEnglish(t, "webhook Validate(method)", err.Error())
		if !strings.Contains(err.Error(), "GET/POST/PUT/PATCH") {
			t.Errorf("must list the allowed methods: %q", err.Error())
		}
	}
	// Template syntax error: English (the wrapped cause is a Go template error,
	// so no Han).
	if err := (webhookChannel{}).Validate(map[string]any{"url": "https://example.com/hook", "body_template": "{{"}); err == nil {
		t.Fatal("broken template must fail validation")
	} else {
		assertEnglish(t, "webhook Validate(template)", err.Error())
		if !strings.Contains(err.Error(), "template") {
			t.Errorf("must report it as a template error: %q", err.Error())
		}
	}
}

// TestValidateHTTPURLLocalized verifies that the errors of the URL validation
// helper shared by five channels (telegram, webhook, dingtalk, feishu, wecom)
// are in English. If this helper stayed Chinese, its output would mix with the
// English prefix ("invalid API URL: ...") into a half-English, half-Chinese
// message.
func TestValidateHTTPURLLocalized(t *testing.T) {
	// Unsupported scheme.
	if err := validateHTTPURL("ftp://example.com/x"); err == nil {
		t.Fatal("ftp scheme must be rejected")
	} else {
		assertEnglish(t, "validateHTTPURL(scheme)", err.Error())
		if !strings.Contains(err.Error(), "http") {
			t.Errorf("must mention the supported schemes (http/https): %q", err.Error())
		}
	}
	// Missing hostname.
	if err := validateHTTPURL("http://"); err == nil {
		t.Fatal("hostless URL must be rejected")
	} else {
		assertEnglish(t, "validateHTTPURL(host)", err.Error())
	}
}

// TestHTTPLocalTargetBlockedLocalized verifies that the local/link-local
// address blocking error is in English and explains the bypass (environment
// variable).
func TestHTTPLocalTargetBlockedLocalized(t *testing.T) {
	t.Setenv(AllowLocalTargetsEnv, "") // explicitly disabled so the blocking path is taken
	err := blockInternalDial("tcp", "127.0.0.1:25", nil)
	if err == nil {
		t.Fatal("local addresses must be blocked by default")
	}
	assertEnglish(t, "blockInternalDial", err.Error())
	if !strings.Contains(err.Error(), AllowLocalTargetsEnv) {
		t.Errorf("blocking error must mention the bypass (%s): %q", AllowLocalTargetsEnv, err.Error())
	}
}

// TestHTTPRedactHelpersLocalized verifies that the URL redaction placeholder
// and the "unknown error" branch of transport errors are in English.
func TestHTTPRedactHelpersLocalized(t *testing.T) {
	if got := redactRequestTarget(""); !strings.Contains(got, "unparseable") {
		t.Errorf("unparseable URL must yield the English placeholder, got %q", got)
	}
	// Branch where *url.Error's Err is nil.
	got := redactTransportError(&url.Error{Op: "Get", URL: "http://api.example", Err: nil})
	if hasHan(got) {
		t.Errorf("Han remains in the redacted transport error: %q", got)
	}
	if !strings.Contains(got, "unknown error") {
		t.Errorf("nil Err must yield 'unknown error', got %q", got)
	}
}

// TestHTTPStatusErrorsLocalized verifies through a real doJSON round-trip that
// the user-facing errors for the status-code classes (refusal / server error /
// rate limit) are in English. Sending to a 127.0.0.1 httptest server is blocked
// by default, so this test explicitly allows it.
func TestHTTPStatusErrorsLocalized(t *testing.T) {
	t.Setenv(AllowLocalTargetsEnv, "1")
	cases := []struct {
		code int
		want string
	}{
		{http.StatusForbidden, "refused the request"},
		{http.StatusInternalServerError, "returned an error"},
		{http.StatusTooManyRequests, "rate-limited the request"},
	}
	for _, tc := range cases {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			w.WriteHeader(tc.code)
			_, _ = w.Write([]byte("body"))
		}))
		_, err := doJSON(context.Background(), http.MethodPost, srv.URL, nil, map[string]any{"a": 1})
		srv.Close()
		if err == nil {
			t.Fatalf("HTTP %d must be an error", tc.code)
		}
		assertEnglish(t, "doJSON(HTTP status)", err.Error())
		if !strings.Contains(err.Error(), tc.want) {
			t.Errorf("HTTP %d error must contain %q, got %q", tc.code, tc.want, err.Error())
		}
	}
}
