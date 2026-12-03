package server

import "testing"

// Regression guard keeping the trigger-settings validation error messages of
// triggers.go English-only. The English judgment reuses assertEnglishError
// (no Hangul, no Han) from F3a.

// TestTriggerErrorConstantsLocalized asserts all three error constants are
// English.
func TestTriggerErrorConstantsLocalized(t *testing.T) {
	cases := []struct {
		name string
		msg  string
	}{
		{"no_condition", errTriggerNoCondition},
		{"tool_set_empty", errTriggerToolSetEmpty},
		{"custom_only", errTriggerCustomOnly},
	}
	for _, c := range cases {
		assertEnglishError(t, c.name, c.msg)
	}
}

// TestValidateTriggerLocalized calls the validateTrigger pure function for
// real, checking that the missing-condition and no-tool-selected paths return
// the English constants and that valid input returns the empty string.
// pgCreateTrigger and pgUpdateTrigger surface these return values verbatim to
// the user via writeErr(400, msg).
func TestValidateTriggerLocalized(t *testing.T) {
	if msg := validateTrigger(&triggerReq{}); msg != errTriggerNoCondition {
		t.Fatalf("missing-condition message = %q, want = %q", msg, errTriggerNoCondition)
	}
	if msg := validateTrigger(&triggerReq{OnToolCall: true}); msg != errTriggerToolSetEmpty {
		t.Fatalf("no-tool-selected message = %q, want = %q", msg, errTriggerToolSetEmpty)
	}
	if msg := validateTrigger(&triggerReq{OnFinding: true}); msg != "" {
		t.Fatalf("valid-input message = %q, want = empty string", msg)
	}
	if msg := validateTrigger(&triggerReq{OnToolCall: true, ToolNames: []string{"nmap"}}); msg != "" {
		t.Fatalf("valid tool-call message = %q, want = empty string", msg)
	}
}
