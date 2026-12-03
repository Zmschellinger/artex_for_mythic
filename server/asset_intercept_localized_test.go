package server

import "testing"

// Regression guard for the user-facing error messages the interception-rule
// validators of asset_intercept.go / task_intercept.go return, under the
// 2026-11-25 English-only runtime. Both validators
// (validateAssetInterceptRuleReq, validateTaskInterceptRuleReq) are pure
// functions with no DB access, so beyond pinning the constants the real error
// paths are driven directly and their returned messages asserted. The field
// names and enum values (pattern, exact_ip, cidr, kind, action, block, allow)
// are wire identifiers and stay ASCII. The constants are English literals
// (pinned with assertEnglishError); the trMsg'd branches are asserted as their
// English values.
func TestAssetInterceptErrorsEnglish(t *testing.T) {
	// Constants pinned directly.
	for _, c := range []struct{ label, msg string }{
		{"pattern_empty", errAssetInterceptPatternEmpty},
		{"bad_exact_ip", errAssetInterceptInvalidExactIPFmt},
		{"bad_cidr", errAssetInterceptInvalidCIDRFmt},
		{"bad_kind", errAssetInterceptInvalidKindFmt},
		{"bad_action", errTaskInterceptInvalidAction},
	} {
		assertEnglishError(t, c.label, c.msg)
	}

	// Real paths: the four rejection branches of validateAssetInterceptRuleReq.
	// trMsg is the identity under the English-only runtime, so every branch
	// returns its English literal.
	paths := []struct {
		label string
		req   assetInterceptRuleReq
		want  string
	}{
		{"empty_pattern", assetInterceptRuleReq{Kind: "exact_ip", Pattern: "   "}, "Enter a pattern"},
		{"invalid_exact_ip", assetInterceptRuleReq{Kind: "exact_ip", Pattern: "not-an-ip"}, "exact_ip must be a valid IP address: not-an-ip"},
		{"invalid_cidr", assetInterceptRuleReq{Kind: "cidr", Pattern: "nonsense"}, "cidr must be a valid network range (e.g., 192.168.0.0/16): nonsense"},
		{"invalid_kind", assetInterceptRuleReq{Kind: "nope", Pattern: "example.com"}, "Invalid kind value: nope"},
	}
	for _, c := range paths {
		req := c.req
		err := validateAssetInterceptRuleReq(&req)
		if err == nil {
			t.Fatalf("%s: validation should not pass", c.label)
		}
		if err.Error() != c.want {
			t.Fatalf("%s: error = %q, want %q", c.label, err.Error(), c.want)
		}
		assertEnglishError(t, c.label, err.Error())
	}

	// Valid input is not rejected.
	okReq := assetInterceptRuleReq{Kind: "cidr", Pattern: "192.168.0.0/16"}
	if err := validateAssetInterceptRuleReq(&okReq); err != nil {
		t.Fatalf("a valid CIDR was rejected: %v", err)
	}

	// Real path: the action-rejection branch of validateTaskInterceptRuleReq.
	badAction := taskInterceptRuleReq{Action: "nope", Kind: "exact_domain", Pattern: "example.com"}
	if err := validateTaskInterceptRuleReq(&badAction); err == nil {
		t.Fatalf("bad_action_path: validation should not pass")
	} else if err.Error() != errTaskInterceptInvalidAction {
		t.Fatalf("bad_action_path: error = %q, want %q", err.Error(), errTaskInterceptInvalidAction)
	} else {
		assertEnglishError(t, "bad_action_path", err.Error())
	}

	// A blank action is normalized to the block default and passes.
	defaultAction := taskInterceptRuleReq{Action: "", Kind: "exact_domain", Pattern: "example.com"}
	if err := validateTaskInterceptRuleReq(&defaultAction); err != nil {
		t.Fatalf("default action normalization failed: %v", err)
	}
	if defaultAction.Action != "block" {
		t.Fatalf("blank action was not normalized to block: %q", defaultAction.Action)
	}
}
