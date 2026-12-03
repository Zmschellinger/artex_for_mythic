package server

import "testing"

// TestReporterSeedLabelsLocalized is a regression guard keeping the
// display-only labels of the seeded reporter agent (reporterAgentName,
// reporterAgentDescription) English. These two strings are rendered only
// through agentDTO (server_mgmt.go) into the system/agents UI; they never
// enter any agent system prompt (renderSystem assembles only the
// key→agent.ReporterDefaultPrompt mapping) and never influence model-based
// agent selection (the reporter trigger is deterministic, driven by the
// report_finding tool call via OnToolCall). Localizing them therefore never
// touches BRIEF boundary #1 (no brain translation). Conversely, the
// reporter's brain body (agent.ReporterDefaultPrompt) and the trigger
// injection message (reporterToolCallMessage) are model input, keep their
// original wording, and are out of scope here. The English judgment reuses
// assertEnglishError (no Hangul, no Han; intercept_archive_localized_test.go).
// [[F35]] [[G133]]
func TestReporterSeedLabelsLocalized(t *testing.T) {
	assertEnglishError(t, "reporter_name", reporterAgentName)
	assertEnglishError(t, "reporter_description", reporterAgentDescription)
}
