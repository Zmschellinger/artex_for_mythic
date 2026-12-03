package db

import (
	"testing"
	"unicode"
)

// assertRetestReasonEnglish asserts the retest reason constants contain no
// Hangul and no Han characters (F9). The constants are spliced into SQL
// literal positions by FinishFindingRetest / RecoverFindingRetests, so pinning
// the constants also protects the user-facing wording shown on the panel.
func assertRetestReasonEnglish(t *testing.T, name, s string) {
	t.Helper()
	if s == "" {
		t.Fatalf("%s: empty string", name)
	}
	for _, r := range s {
		if unicode.Is(unicode.Han, r) {
			t.Fatalf("%s: Chinese Han characters remain: %q", name, s)
		}
		if unicode.Is(unicode.Hangul, r) {
			t.Fatalf("%s: Korean Hangul remains: %q", name, s)
		}
	}
}

// TestFindingRetestReasonsLocalized asserts the two terminal-reason constants
// stored in finding_retests.error and exposed as item.error on the retest
// panel (finding-retest-panel) are English. They share the column and panel
// with the sibling reasons (convRetest*) in server/conversations.go, so if
// only one side were English the same panel would mix languages.
func TestFindingRetestReasonsLocalized(t *testing.T) {
	assertRetestReasonEnglish(t, "retestNoConclusionReason", retestNoConclusionReason)
	assertRetestReasonEnglish(t, "retestServiceRestartReason", retestServiceRestartReason)
}
