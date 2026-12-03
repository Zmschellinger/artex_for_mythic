package notify

import (
	"strings"
	"testing"
)

// This file guards the F4-3 localization (email body / HTML template) against
// regressions. It catches html.go labels and email.go validation errors
// reverting to Chinese. The helpers hasHan/hasHangul/assertEnglish live in
// notify_localized_test.go (same package).
//
// All data (name, class, asset, summary) stays ASCII. That way the "zero Han
// in the whole output" assertion pinpoints skeleton-label regressions rather
// than content. Severity/status labels have been English since F4-1, so they
// appear as plain English (not Han) in the output and pass the assertion.

// TestHTMLItemLabelsLocalized turns on every label branch of the single-item
// email body, then verifies the skeleton is English and Han-free.
func TestHTMLItemLabelsLocalized(t *testing.T) {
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
	out := htmlBody(m, 0)
	if hasHan(out) {
		t.Errorf("Chinese characters remain in the email body:\n%s", out)
	}
	for _, want := range []string{
		"Status change", "Class", "Asset", "Summary", "View details", "View all on the platform",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("email body is missing the %q label:\n%s", want, out)
		}
	}
}

// TestHTMLBatchIntroLocalized verifies that both branches of the digest intro
// (with and without a time window) render in English.
func TestHTMLBatchIntroLocalized(t *testing.T) {
	items := []Item{{Name: "a", Severity: "high"}, {Name: "b", Severity: "low"}}

	withWindow := htmlBatchIntro(Message{Batch: true, WindowMinutes: 30, Items: items})
	assertEnglish(t, "htmlBatchIntro(with time window)", withWindow)
	for _, want := range []string{"last 30 minutes", "new findings", "2 new findings"} {
		if !strings.Contains(withWindow, want) {
			t.Errorf("windowed intro is missing %q: %q", want, withWindow)
		}
	}

	noWindow := htmlBatchIntro(Message{Batch: true, WindowMinutes: 0, Items: items})
	assertEnglish(t, "htmlBatchIntro(no time window)", noWindow)
	if !strings.Contains(noWindow, "2 new findings") {
		t.Errorf("windowless intro must contain %q: %q", "2 new findings", noWindow)
	}
	if strings.Contains(noWindow, "minutes") {
		t.Errorf("'minutes' must not appear without a time window: %q", noWindow)
	}
}

// TestEmailValidateLocalized verifies that the four SMTP config validation
// errors are in English and that each one says which field is at fault. These
// messages are shown verbatim to users configuring notification channels.
func TestEmailValidateLocalized(t *testing.T) {
	cases := []struct {
		name   string
		cfg    map[string]any
		substr string
	}{
		{"missing server address", map[string]any{"port": float64(25), "from": "a@b.c", "to": []any{"d@e.f"}}, "SMTP"},
		{"port out of range", map[string]any{"host": "h"}, "port"},
		{"missing sender", map[string]any{"host": "h", "port": float64(25), "to": []any{"d@e.f"}}, "sender"},
		{"missing recipient", map[string]any{"host": "h", "port": float64(25), "from": "a@b.c"}, "recipient"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			err := (emailChannel{}).Validate(tc.cfg)
			if err == nil {
				t.Fatalf("validation must fail: %v", tc.cfg)
			}
			assertEnglish(t, "Validate("+tc.name+")", err.Error())
			if !strings.Contains(err.Error(), tc.substr) {
				t.Errorf("error message must contain %q, got %q", tc.substr, err.Error())
			}
		})
	}
}
