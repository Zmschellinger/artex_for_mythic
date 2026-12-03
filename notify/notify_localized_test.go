package notify

import (
	"strings"
	"testing"
)

// hasHan returns true when the string contains at least one CJK unified ideograph.
// It catches regressions where a translated label reverts to Chinese.
func hasHan(s string) bool {
	for _, r := range s {
		if r >= 0x4E00 && r <= 0x9FFF {
			return true
		}
	}
	return false
}

// hasHangul returns true when the string contains at least one Hangul syllable.
func hasHangul(s string) bool {
	for _, r := range s {
		if r >= 0xAC00 && r <= 0xD7A3 {
			return true
		}
	}
	return false
}

// assertEnglish fails the test when the label still contains Hangul or Han,
// i.e. when any non-English script remains in the rendered text.
func assertEnglish(t *testing.T, where, got string) {
	t.Helper()
	if hasHan(got) || hasHangul(got) {
		t.Errorf("%s: non-English text remains: %q", where, got)
	}
}

// TestSeverityLabelEnglish verifies every severity enum resolves to its English label.
// Labels are shared across all notification channels (telegram, email, html,
// markdown, webhook, feishu, dingtalk, wecom); English-only since 2026-11-25.
func TestSeverityLabelEnglish(t *testing.T) {
	want := map[string]string{
		"critical": "Critical",
		"high":     "High",
		"medium":   "Medium",
		"low":      "Low",
	}
	for sev, label := range want {
		got := SeverityLabel(sev)
		assertEnglish(t, "SeverityLabel("+sev+")", got)
		if !strings.Contains(got, label) {
			t.Errorf("SeverityLabel(%q)=%q, must contain %q", sev, got, label)
		}
	}
	if got := SeverityLabel("made_up"); got != "made_up" {
		t.Errorf("unknown severity must echo as-is, got %q", got)
	}
}

// TestStatusLabelEnglish verifies every triage status resolves to its English label.
func TestStatusLabelEnglish(t *testing.T) {
	want := map[string]string{
		"pending":        "Pending",
		"in_progress":    "In progress",
		"confirmed":      "Confirmed",
		"resolved":       "Resolved",
		"fixed":          "Fixed",
		"false_positive": "False positive",
		"ignored":        "Ignored",
		"duplicate":      "Duplicate",
		"risk_accepted":  "Risk accepted",
	}
	for status, label := range want {
		got := StatusLabel(status)
		assertEnglish(t, "StatusLabel("+status+")", got)
		if got != label {
			t.Errorf("StatusLabel(%q)=%q, want %q", status, got, label)
		}
	}
	if got := StatusLabel("made_up"); got != "made_up" {
		t.Errorf("unknown status must echo as-is, got %q", got)
	}
}

// TestItemTitlePlaceholderLocalized checks that an item with neither name nor
// class falls back to the placeholder title; an empty title must never be emitted.
func TestItemTitlePlaceholderLocalized(t *testing.T) {
	got := Item{}.Title()
	assertEnglish(t, "Item{}.Title()", got)
	// The name wins when set; the class is the fallback when only the class is set.
	if n := (Item{Name: "login SQLi"}).Title(); n != "login SQLi" {
		t.Errorf("name-first title logic broken, got %q", n)
	}
	if v := (Item{VulnClass: "XSS"}).Title(); v != "XSS" {
		t.Errorf("class fallback title logic broken, got %q", v)
	}
}

// TestAssetLineLocalized checks the separator and total-count wording of the
// asset listing. If the Chinese enumeration comma or other Chinese wording
// comes back in place of the ASCII comma and the "and N more" phrasing, the
// notification body ends up mixed-language.
func TestAssetLineLocalized(t *testing.T) {
	// At or under the limit: everything is listed, separated by ASCII commas.
	if got := assetLine([]string{"a.example.com", "b.example.com"}, 3); got != "a.example.com, b.example.com" {
		t.Errorf("separator must be an ASCII comma, got %q", got)
	}
	// Over the limit: the first limit entries + "and N more" (N is the total count).
	got := assetLine([]string{"a", "b", "c", "d", "e"}, 2)
	if hasHan(got) {
		t.Errorf("Chinese characters remain in the asset listing: %q", got)
	}
	if !strings.Contains(got, ", and 5 more") {
		t.Errorf("total count of 5 must be rendered as ', and 5 more', got %q", got)
	}
}
