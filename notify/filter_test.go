package notify

import "testing"

func TestParseFilterMalformedFallsBackToMatchAll(t *testing.T) {
	// Malformed JSON, empty input, wrongly-typed fields -- all must degrade
	// to the zero-value Filter, i.e. "filter nothing". This invariant is
	// where "rather push too much than miss a push" lands: if this ever
	// becomes an error or a partial parse, one mistyped character from the
	// user silently drops every high-severity notification.
	cases := []struct {
		name string
		raw  string
	}{
		{"empty input", ""},
		{"invalid JSON", `{not json`},
		{"truncated JSON", `{"min_severity":`},
		{"type mismatch", `{"min_severity": 123, "task_ids": "abc"}`},
		{"top-level array", `[1,2,3]`},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			f := ParseFilter([]byte(tc.raw))
			if f.MinSeverity != "" || len(f.TaskIDs) != 0 || len(f.AssetIDs) != 0 {
				t.Fatalf("a malformed config must degrade to the zero-value Filter, got %+v", f)
			}
			// The zero-value Filter must match any event.
			ev := Snapshot{Kind: EventFindingCreated, Severity: "low", VulnClass: "XSS"}
			if !Match(f, ev) {
				t.Fatal("the zero-value Filter must match all events")
			}
		})
	}
}

func TestMatchSeverityThreshold(t *testing.T) {
	ev := func(sev string) Snapshot {
		return Snapshot{Kind: EventFindingCreated, Severity: sev}
	}
	cases := []struct {
		min    string
		sev    string
		expect bool
	}{
		{"", "low", true},
		{"", "critical", true},
		{"high", "critical", true},
		{"high", "high", true},
		{"high", "medium", false},
		{"high", "low", false},
		{"critical", "high", false},
		{"critical", "critical", true},
		// An unknown severity has rank 0 and must be blocked by any non-empty threshold (when in doubt, do not push).
		{"low", "", false},
		{"low", "unknown", false},
		{"", "", true},
	}
	for _, tc := range cases {
		got := Match(Filter{MinSeverity: tc.min}, ev(tc.sev))
		if got != tc.expect {
			t.Errorf("min=%q sev=%q: want %v got %v", tc.min, tc.sev, tc.expect, got)
		}
	}
}

func TestMatchScopeRestrictions(t *testing.T) {
	ev := Snapshot{
		Kind:      EventFindingCreated,
		Severity:  "high",
		TaskID:    7,
		AssetIDs:  []int64{10, 20},
		VulnClass: "SQL\U00006CE8\U00005165",
	}
	cases := []struct {
		name   string
		filter Filter
		expect bool
	}{
		{"empty scope = unrestricted", Filter{}, true},
		{"task hit", Filter{TaskIDs: []int64{7}}, true},
		{"task miss", Filter{TaskIDs: []int64{8}}, false},
		{"multi-task includes hit", Filter{TaskIDs: []int64{8, 7}}, true},
		{"assets overlap", Filter{AssetIDs: []int64{20, 99}}, true},
		{"assets disjoint", Filter{AssetIDs: []int64{99}}, false},
		{"task and asset both hit", Filter{TaskIDs: []int64{7}, AssetIDs: []int64{10}}, true},
		{"task hit but asset miss", Filter{TaskIDs: []int64{7}, AssetIDs: []int64{99}}, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := Match(tc.filter, ev); got != tc.expect {
				t.Errorf("want %v got %v", tc.expect, got)
			}
		})
	}
}

func TestMatchVulnClassKeywords(t *testing.T) {
	ev := func(class string) Snapshot {
		return Snapshot{Kind: EventFindingCreated, Severity: "high", VulnClass: class}
	}
	cases := []struct {
		name   string
		filter Filter
		class  string
		expect bool
	}{
		{"empty include = accept all", Filter{}, "\U00004EFB\U0000610F\U00007C7B\U0000578B", true},
		{"include hit", Filter{VulnClassInclude: []string{"SQL"}}, "SQL\U00006CE8\U00005165", true},
		{"include miss", Filter{VulnClassInclude: []string{"\U0000547D\U00004EE4\U00006267\U0000884C"}}, "SQL\U00006CE8\U00005165", false},
		{"include multiple words, any hit", Filter{VulnClassInclude: []string{"\U0000547D\U00004EE4\U00006267\U0000884C", "SQL"}}, "SQL\U00006CE8\U00005165", true},
		{"case-insensitive", Filter{VulnClassInclude: []string{"sql"}}, "SQL\U00006CE8\U00005165", true},
		{"exclude hit means excluded", Filter{VulnClassExclude: []string{"\U00004FE1\U0000606F\U00006CC4\U00009732"}}, "\U00004FE1\U0000606F\U00006CC4\U00009732", false},
		{"exclude miss means allowed", Filter{VulnClassExclude: []string{"\U00004FE1\U0000606F\U00006CC4\U00009732"}}, "SQL\U00006CE8\U00005165", true},
		// Exclude beats include: hitting both means out.
		{"exclude takes precedence over include", Filter{
			VulnClassInclude: []string{"SQL"},
			VulnClassExclude: []string{"\U00006CE8\U00005165"},
		}, "SQL\U00006CE8\U00005165", false},
		// Whitespace-only keywords must be ignored, otherwise this
		// degenerates into "matches every string containing a space".
		{"whitespace-only keywords ignored", Filter{VulnClassInclude: []string{"", "  "}}, "SQL\U00006CE8\U00005165", false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := Match(tc.filter, ev(tc.class)); got != tc.expect {
				t.Errorf("want %v got %v", tc.expect, got)
			}
		})
	}
}

func TestMatchStatusChangeRequiresOptIn(t *testing.T) {
	ev := Snapshot{Kind: EventFindingStatusChanged, Severity: "critical", FromStatus: "pending", ToStatus: "fixed"}
	// Off by default: when most people say "push findings" they mean new
	// findings, not a status changelog.
	if Match(Filter{MinSeverity: "low"}, ev) {
		t.Fatal("status-change events must be skipped when not opted in")
	}
	if !Match(Filter{OnStatusChange: true}, ev) {
		t.Fatal("status-change events must match once on_status_change is enabled")
	}
	// Created events are unaffected by on_status_change.
	created := Snapshot{Kind: EventFindingCreated, Severity: "critical"}
	if !Match(Filter{MinSeverity: "low"}, created) {
		t.Fatal("created events must not depend on on_status_change")
	}
}
