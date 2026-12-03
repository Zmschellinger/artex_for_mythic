package sidequestion

import (
	"errors"
	"fmt"
	"testing"
	"unicode"
)

// assertEnglish fails if msg is empty or carries any CJK text (a leftover
// untranslated Korean Hangul syllable or Chinese Han ideograph). ASCII field
// names and the "1–4000"-style ranges are fine.
func assertEnglish(t *testing.T, label, msg string) {
	t.Helper()
	if msg == "" {
		t.Fatalf("%s: empty message", label)
	}
	for _, r := range msg {
		if unicode.Is(unicode.Han, r) {
			t.Fatalf("%s: Chinese Han characters remain: %q", label, msg)
		}
		if unicode.Is(unicode.Hangul, r) {
			t.Fatalf("%s: Korean Hangul remains: %q", label, msg)
		}
	}
}

// TestSideQuestionOutputsLocalized guards F21: every user-facing side-question
// error and answer-text literal produced by this package must be English.
// These surface through /api/.../side-questions into the chat side-question
// panel, so a revert to Korean or Chinese here is a user-visible regression
// and must fail the build.
func TestSideQuestionOutputsLocalized(t *testing.T) {
	assertEnglish(t, "ErrContextBudget", ErrContextBudget.Error())
	assertEnglish(t, "errSideModelInterrupted", errSideModelInterrupted.Error())
	assertEnglish(t, "errSideNoAnswer", errSideNoAnswer.Error())
	assertEnglish(t, "msgSideToolUnavailable", msgSideToolUnavailable)
	assertEnglish(t, "errSideSummaryCallCap", errSideSummaryCallCap.Error())
	assertEnglish(t, "sideSummaryFailedPrefix", sideSummaryFailedPrefix)
	assertEnglish(t, "errSideSummaryIncomplete", errSideSummaryIncomplete.Error())
	assertEnglish(t, "errSideSummaryOverBudget", errSideSummaryOverBudget.Error())
	assertEnglish(t, "errSideHistoryCursor", errSideHistoryCursor.Error())
	assertEnglish(t, "errSideCompactionStalled", errSideCompactionStalled.Error())
}

// TestSideQuestionBudgetSentinelPreserved: translating the message must not break
// callers that branch on the ErrContextBudget sentinel with errors.Is (see
// context_test.go, which relies on it after the recovery path gives up).
func TestSideQuestionBudgetSentinelPreserved(t *testing.T) {
	if !errors.Is(fmt.Errorf("prepare: %w", ErrContextBudget), ErrContextBudget) {
		t.Fatal("ErrContextBudget sentinel identification (errors.Is) is broken")
	}
}

// TestSideQuestionBrainPreserved: the agent-brain prompts (the answering
// instruction and the summary instruction) must stay in their benchmarked
// Chinese. The BRIEF localization policy says: do not translate the brain
// body, only force the output language, so switching these two prompts to
// Korean would drift the benchmarked behavior.
// Policy change 2026-11-25 (English-only conversion): the side-question
// prompts are English now. This pins the new invariant — no Han and no Hangul
// in either prompt — replacing the retired preserve-the-Chinese-brain check.
func TestSideQuestionPromptsAreEnglish(t *testing.T) {
	for _, c := range []struct{ label, text string }{
		{"instruction", instruction},
		{"summaryInstruction", summaryInstruction},
	} {
		for _, r := range c.text {
			if unicode.Is(unicode.Han, r) || unicode.Is(unicode.Hangul, r) {
				t.Errorf("%s: prompt contains non-Latin text %q (English-only policy)", c.label, r)
				break
			}
		}
	}
}
