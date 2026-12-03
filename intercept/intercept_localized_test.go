package intercept

import (
	"fmt"
	"strings"
	"testing"
	"unicode"
)

// hasHangul reports whether s contains any Hangul syllable.
func hasHangul(s string) bool {
	for _, r := range s {
		if r >= 0xAC00 && r <= 0xD7A3 {
			return true
		}
	}
	return false
}

// hasHan reports whether s contains any CJK Han ideograph.
func hasHan(s string) bool {
	for _, r := range s {
		if unicode.Is(unicode.Han, r) {
			return true
		}
	}
	return false
}

// TestInterceptMessagesLocalized pins the user-facing judge/approval messages to
// English. These surface in the approval record reason, the activity stream, and
// the 409 response for an already-decided request.
func TestInterceptMessagesLocalized(t *testing.T) {
	for _, c := range []struct{ name, s string }{
		{"msgReviewContextIncomplete", msgReviewContextIncomplete},
		{"msgModelApprovalFailed", msgModelApprovalFailed},
		{"msgModelOutputUnparsable", msgModelOutputUnparsable},
		{"reasonWorkCanceled", reasonWorkCanceled},
		{"reasonWorkCanceledPreExec", reasonWorkCanceledPreExec},
		{"reasonApprovalTimeout", reasonApprovalTimeout},
		{"reasonManualDeny", reasonManualDeny},
		{"reasonManualAllow", reasonManualAllow},
		{"ErrAlreadyDecided", ErrAlreadyDecided.Error()},
	} {
		assertEnglish(t, c.name, c.s)
	}
}

// TestJudgeActionLabelEnglish checks the three judge verdict labels resolve to
// the English row of judgeActionLabels (allow/deny/ask — the enum keys
// themselves) and that an unknown action still passes through untranslated.
func TestJudgeActionLabelEnglish(t *testing.T) {
	for _, action := range []string{"allow", "deny", "ask"} {
		if got := judgeActionLabel(action); got != action {
			t.Errorf("judgeActionLabel(%q) = %q, want %q", action, got, action)
		}
		assertEnglish(t, "judgeActionLabel("+action+")", judgeActionLabel(action))
	}
	if got := judgeActionLabel("weird"); got != "weird" {
		t.Errorf("judgeActionLabel(weird) = %q, want passthrough", got)
	}
}

// assertEnglish fails if s carries any Hangul syllable or CJK Han ideograph
// (non-English text remaining after the 2026-11-25 English-only conversion).
func assertEnglish(t *testing.T, label, s string) {
	t.Helper()
	if hasHangul(s) || hasHan(s) {
		t.Errorf("%s: non-English text remains: %q", label, s)
	}
}

// TestDefaultMessageLocalized checks the rule-derived deny/ask messages are
// English and still embed the rule name, while allow stays empty.
func TestDefaultMessageLocalized(t *testing.T) {
	for _, action := range []string{"deny", "ask"} {
		msg := defaultMessage(action, "R1")
		assertEnglish(t, "defaultMessage("+action+")", msg)
		if !strings.Contains(msg, "R1") {
			t.Errorf("defaultMessage(%s) dropped rule name: %q", action, msg)
		}
	}
	if got := defaultMessage("allow", "R1"); got != "" {
		t.Errorf("defaultMessage(allow) = %q, want empty", got)
	}
}

// TestToolApprovalSummaryLocalized checks the activity summary is English and
// stays parseable by transcript.tsx, which extracts the pending id via
// /\(#(\d+)\)/ and the tool name from the "Approval request for tool X"
// phrase.
func TestToolApprovalSummaryLocalized(t *testing.T) {
	s := fmt.Sprintf(msgToolApprovalRequestFmt, "Bash", 42)
	assertEnglish(t, "msgToolApprovalRequestFmt", s)
	if !strings.Contains(s, "(#42)") {
		t.Errorf("summary lost the (#N) marker (transcript.tsx pending_id regex): %q", s)
	}
	if !strings.Contains(s, "Approval request for tool Bash") {
		t.Errorf("summary lost the 'Approval request for tool X' shape (transcript.tsx toolName regex): %q", s)
	}
}
