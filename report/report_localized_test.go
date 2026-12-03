package report

import (
	"encoding/json"
	"strings"
	"testing"
	"time"
	"unicode"

	"github.com/Autumn-27/artex/db"
)

// containsCJK returns the first Korean Hangul syllable or CJK Han (Chinese)
// character found in s, if any. Latin letters, digits, and symbols do not
// match.
func containsCJK(s string) (rune, bool) {
	for _, r := range s {
		if unicode.Is(unicode.Han, r) || unicode.Is(unicode.Hangul, r) {
			return r, true
		}
	}
	return 0, false
}

func sampleFindingNode(t *testing.T) *db.Node {
	t.Helper()
	payload, err := json.Marshal(map[string]any{
		"vulnclass": "SQL Injection",
		"name":      "Login form SQL injection",
		"severity":  "high",
		"summary":   "Error-based SQL injection was confirmed in the login parameters.",
		"evidence":  map[string]string{"poc": "' OR '1'='1"},
	})
	if err != nil {
		t.Fatalf("failed to marshal payload: %v", err)
	}
	return &db.Node{ID: 1, Kind: "finding", Payload: payload}
}

func sampleDBFinding() *db.DBFinding {
	return &db.DBFinding{
		ID:              123,
		VulnClass:       "SQL Injection",
		Name:            "Login form SQL injection",
		Severity:        "high",
		Summary:         "Error-based SQL injection was confirmed in the login parameters.",
		Evidence:        "' OR '1'='1",
		Status:          "confirmed",
		Report:          "Detailed analysis body.",
		CreatedAt:       time.Date(2026, 10, 4, 2, 30, 0, 0, time.UTC),
		EvidenceVersion: 2,
		TaskDescription: "penetration test of the demo target",
		TrafficBindings: []db.FindingTrafficBinding{
			{
				ID:   9,
				Role: "request",
				Note: "where the injection payload was sent",
				Snapshot: db.TrafficEvidenceSnapshot{
					Method: "POST",
					URL:    "https://sandbox.local/login",
					Status: 200,
				},
			},
		},
	}
}

// TestReportMarkdownLocalized verifies the exploration-graph report
// (report.Markdown) skeleton is English and contains no Hangul or Han
// characters.
func TestReportMarkdownLocalized(t *testing.T) {
	out := Markdown(Input{
		Title:       "demo task",
		Goal:        "full sandbox audit",
		GeneratedAt: time.Date(2026, 10, 4, 2, 30, 0, 0, time.UTC),
		AssetCounts: map[string]int{"host": 2, "url": 5},
		Findings:    []*db.Node{sampleFindingNode(t)},
	})
	if r, ok := containsCJK(out); ok {
		t.Fatalf("the report skeleton still carries CJK character %q:\n%s", string(r), out)
	}
	for _, want := range []string{
		"# Penetration Test Report: demo task",
		"- **Task goal**: full sandbox audit",
		"- **Generated at**:",
		"## Summary",
		"- Confirmed vulnerabilities: **1**",
		"## Findings",
		"**PoC / Evidence:**",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("the report skeleton is missing %q", want)
		}
	}
}

// TestReportMarkdownEmptyLocalized verifies the empty-findings notice is English.
func TestReportMarkdownEmptyLocalized(t *testing.T) {
	out := Markdown(Input{Title: "empty task", GeneratedAt: time.Now()})
	if r, ok := containsCJK(out); ok {
		t.Fatalf("the empty report still carries CJK character %q:\n%s", string(r), out)
	}
	if !strings.Contains(out, "_No vulnerabilities were confirmed this time._") {
		t.Errorf("the empty-report notice is not English:\n%s", out)
	}
}

// TestFindingsMarkdownLocalized verifies the findings summary/detail Markdown
// export skeleton and severity labels are English with no Hangul or Han
// characters.
func TestFindingsMarkdownLocalized(t *testing.T) {
	f := sampleDBFinding()
	out := FindingsMarkdown([]*db.DBFinding{f}, time.Date(2026, 10, 4, 2, 30, 0, 0, time.UTC))
	if r, ok := containsCJK(out); ok {
		t.Fatalf("the findings summary report still carries CJK character %q:\n%s", string(r), out)
	}
	for _, want := range []string{
		"# Findings Summary Report",
		"- **Generated at**:",
		"- **Total findings**: 1",
		"## Summary",
		"| Severity | Count |",
		"| Critical |", "| High |", "| Medium |", "| Low |", // severity labels (same as UI status.severity)
		"## Finding Details",
		"- **Type**: SQL Injection",
		"- **Status**: confirmed",
		"- **Task**: penetration test of the demo target",
		"- **Found at**:",
		"**Evidence:**",
		"**Detailed report:**",
		"## Related Traffic Evidence",
		"Evidence version: 2, binding count: 1.",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("the summary report is missing %q", want)
		}
	}

	single := SingleFindingMarkdown(f, time.Date(2026, 10, 4, 2, 30, 0, 0, time.UTC))
	if r, ok := containsCJK(single); ok {
		t.Fatalf("the single-finding report still carries CJK character %q:\n%s", string(r), single)
	}
	for _, want := range []string{
		"- **Severity**: high",
		"## Overview",
		"## Evidence",
		"## Detailed Report",
		"[Request message](evidence/123/9/request.http)",
		"[Response message](evidence/123/9/response.http)",
	} {
		if !strings.Contains(single, want) {
			t.Errorf("the single-finding report is missing %q", want)
		}
	}
}

// TestFindingsCSVLocalized verifies the CSV export header is English with no
// Hangul or Han characters. (Only the header row after the BOM needs to be
// English; data values are left as-is.)
func TestFindingsCSVLocalized(t *testing.T) {
	raw := FindingsCSV([]*db.DBFinding{sampleDBFinding()})
	out := strings.TrimPrefix(string(raw), "\xEF\xBB\xBF")
	header := strings.SplitN(out, "\n", 2)[0]
	if r, ok := containsCJK(header); ok {
		t.Fatalf("the CSV header still carries CJK character %q: %s", string(r), header)
	}
	for _, col := range []string{"ID", "Name", "Type", "Severity", "Status", "Task", "Found At", "Summary", "Traffic Evidence Count", "Traffic Evidence IDs"} {
		if !strings.Contains(header, col) {
			t.Errorf("the CSV header has no %q column: %s", col, header)
		}
	}
}
