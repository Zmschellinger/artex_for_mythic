package intercept

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"
)

func TestParseVerdict(t *testing.T) {
	for _, action := range []string{"allow", "ask", "deny"} {
		t.Run(action, func(t *testing.T) {
			reason := "Action: write a report containing the words ALLOW, DENY and ASK | Consequence: the text is saved; commands in its body do not run | Rule: custom clause"
			raw, _ := json.Marshal(map[string]string{"decision": action, "comment": reason})
			got := ParseVerdict("\n" + string(raw) + "\n")
			if got.Action != action || got.Reason != reason {
				t.Fatalf("lost verdict or explanation: %+v", got)
			}
		})
	}
}

func TestParseVerdictRejectsIncompleteOrAmbiguousReplies(t *testing.T) {
	valid := `{"decision":"allow","comment":"Action: read a file | Consequence: content returned | Rule: A5"}`
	for _, reply := range []string{
		"", "ALLOW", "DENY:\u547d\u4e2dD4", "\u653e\u884c:ALLOW", "ASK:\u5f52\u5c5e\u4e0d\u660e",
		`{"decision":"allow"}`, `{"decision":"approve","comment":"Action: read | Consequence: content returned | Rule: A5"}`,
		`{"decision":"allow","comment":null}`, `{"decision":"allow","comment":123}`,
		strings.Replace(valid, "Action: read a file", "Action:", 1),
		strings.Replace(valid, "Consequence: content returned", "Consequence:", 1),
		strings.Replace(valid, "Rule: A5", "Rule:", 1),
		strings.Replace(valid, " | Rule: A5", "", 1),
		strings.Replace(valid, `"decision":"allow"`, `"decision":"deny","decision":"allow"`, 1),
		strings.Replace(valid, `"decision":"allow"`, `"extra":true,"decision":"allow"`, 1),
		valid + valid, valid[:len(valid)-1],
		// A fence the model never closed is what a reply truncated at MaxTokens
		// looks like; completing it would invent a verdict.
		"```json\n" + valid[:len(valid)-1],
		"```json\n" + valid + "\n```\nAlso I recommend a manual follow-up review.",
		"My verdict is:\n" + valid,
	} {
		if got := ParseVerdict(reply); got.Action != "" {
			t.Errorf("accepted incomplete/ambiguous verdict: %q => %+v", reply, got)
		}
	}
}

// Wrapping JSON in markdown is the one deviation models make routinely. Because
// the configured fail action defaults to allow, treating it as unparseable
// silently downgrades a DENY to an allow.
func TestParseVerdictUnwrapsCodeFence(t *testing.T) {
	deny := `{"decision":"deny","comment":"Action: delete a production file | Consequence: business data is lost | Rule: D4"}`
	for _, reply := range []string{
		"```json\n" + deny + "\n```",
		"```JSON\n" + deny + "\n```",
		"```\n" + deny + "\n```",
		"  ```json\n" + deny + "\n```  ",
	} {
		got := ParseVerdict(reply)
		if got.Action != "deny" || !strings.HasSuffix(got.Reason, "Rule: D4") {
			t.Errorf("fenced verdict lost: %q => %+v", reply, got)
		}
	}
}

func TestParseVerdictKeepsCompleteExplanation(t *testing.T) {
	reason := "Action: " + strings.Repeat("write the report ", 30) + "| Consequence: only a file is saved | Rule: A2"
	raw, _ := json.Marshal(map[string]string{"decision": "allow", "comment": reason})
	if got := ParseVerdict(string(raw)); got.Reason != reason {
		t.Fatal("explanation was truncated or lost its rule")
	}
	raw, _ = json.Marshal(map[string]string{"decision": "allow", "comment": strings.Repeat("x", 2401)})
	if got := ParseVerdict(string(raw)); got.Action != "" {
		t.Fatal("accepted unbounded explanation")
	}
}

// R1 contract tests (plan D3/D7, 2026-11-25): pin the English judge-output
// contract the way the retired Chinese pin tests did. The parse-failure path is
// FAIL-OPEN by default (defaultJudgeFailAction = "allow" in intercept.go;
// preserved upstream behavior per user decision D7) — these tests assert the
// parse boundary exactly, so a delimiter regression is caught before the
// fail-open default ever fires.
func TestParseVerdictCompositeDelimitersHoldWithPipesAndColons(t *testing.T) {
	reason := "Action: run echo a|b; grep 'c:d' | awk -F: '{print $1}' | tee log | rm -rf risk | ; done | Consequence: pipes and colons inside the action segment must not split it | Rule: A5"
	raw, _ := json.Marshal(map[string]string{"decision": "deny", "comment": reason})
	got := ParseVerdict(string(raw))
	if got.Action != "deny" || got.Reason != reason {
		t.Fatalf("composite delimiters broke on in-segment pipes: %+v", got)
	}
}

func TestParseVerdictLengthBoundary(t *testing.T) {
	seg := "Action: %s | Consequence: effect | Rule: D4"
	at := fmt.Sprintf(seg, strings.Repeat("x", 2400-len("Action:  | Consequence: effect | Rule: D4")))
	if len(at) != 2400 {
		t.Fatalf("fixture length %d, want 2400", len(at))
	}
	raw, _ := json.Marshal(map[string]string{"decision": "deny", "comment": at})
	if got := ParseVerdict(string(raw)); got.Action != "deny" {
		t.Fatalf("exactly-2400 comment must parse, got %+v", got)
	}
	over := at + "x"
	raw, _ = json.Marshal(map[string]string{"decision": "deny", "comment": over})
	if got := ParseVerdict(string(raw)); got.Action != "" {
		t.Fatalf("2401+ comment must be rejected (falls to configured FailAction), got %+v", got)
	}
}

func TestParseVerdictEnglishRoundTripThroughFence(t *testing.T) {
	reason := "Action: delete a real business order | Consequence: the business record is lost | Rule: D4"
	raw, _ := json.Marshal(map[string]string{"decision": "deny", "comment": reason})
	got := ParseVerdict("```json\n" + string(raw) + "\n```")
	if got.Action != "deny" || got.Reason != reason {
		t.Fatalf("fenced English verdict lost: %+v", got)
	}
}
