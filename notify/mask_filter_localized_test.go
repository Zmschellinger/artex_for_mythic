package notify

import (
	"errors"
	"strings"
	"testing"
)

// F4-6: pins the user-facing wording in notify/mask.go and filter.go (the
// validation errors that server/notify_api.go returns verbatim as writeErr(400)
// when saving or updating notification channel settings) to English with no
// Han. channel.go has no user-facing wording (comments only), so it is out of
// scope. hasHan / hasHangul / assertEnglish are defined in
// notify_localized_test.go.

// TestFilterValidateLocalized checks the validation error for an invalid
// min_severity. The save/update paths (server/notify_api.go:264,369) surface
// it as a 400.
func TestFilterValidateLocalized(t *testing.T) {
	err := Filter{MinSeverity: "hgih"}.Validate()
	if err == nil {
		t.Fatal("invalid min_severity must produce an error")
	}
	assertEnglish(t, "Filter.Validate", err.Error())
	// low/medium/high/critical are config enum values and must appear verbatim.
	for _, tok := range []string{"low", "medium", "high", "critical"} {
		if !strings.Contains(err.Error(), tok) {
			t.Errorf("severity token %q disappeared: %q", tok, err.Error())
		}
	}
	// Valid and empty values must pass.
	if err := (Filter{MinSeverity: "high"}).Validate(); err != nil {
		t.Errorf("'high' is valid but produced an error: %v", err)
	}
	if err := (Filter{}).Validate(); err != nil {
		t.Errorf("empty min_severity is valid but produced an error: %v", err)
	}
}

// TestPrepareConfigUpdateUnknownKindLocalized checks the error returned when
// updating a config with an unregistered channel kind (400 at
// server/notify_api.go:326).
func TestPrepareConfigUpdateUnknownKindLocalized(t *testing.T) {
	_, err := PrepareConfigUpdate("definitely-not-a-channel", map[string]any{}, map[string]any{})
	if err == nil {
		t.Fatal("unregistered channel kind must produce an error")
	}
	assertEnglish(t, "PrepareConfigUpdate unknown kind", err.Error())
}

// TestDestinationChangedErrorLocalized triggers ErrDestinationChangedWithoutCredentials
// through the real path: a PATCH that changes only the webhook target (url) and
// supplies no credentials (headers). The server returns it as a 400.
func TestDestinationChangedErrorLocalized(t *testing.T) {
	_, err := PrepareConfigUpdate("webhook",
		map[string]any{
			"url":     "https://old.example.com/hook",
			"headers": map[string]any{"Authorization": "Bearer real-token"},
		},
		map[string]any{"url": "https://attacker.example.com/hook"},
	)
	if err == nil {
		t.Fatal("changing the target without supplying credentials must produce an error")
	}
	var de *ErrDestinationChangedWithoutCredentials
	if !errors.As(err, &de) {
		t.Fatalf("unexpected error type: %T", err)
	}
	assertEnglish(t, "ErrDestinationChangedWithoutCredentials", err.Error())
	// The changed target key and the missing credentials key are config field
	// names and must appear verbatim in the message.
	if !strings.Contains(err.Error(), "url") || !strings.Contains(err.Error(), "headers") {
		t.Errorf("field key names are missing: %q", err.Error())
	}
}

// TestRejectMaskedInContainersLocalized triggers the nested masking-sentinel
// rejection through the real path: a PATCH that plants a masking sentinel value
// inside headers (an object and a credentials field).
func TestRejectMaskedInContainersLocalized(t *testing.T) {
	_, err := PrepareConfigUpdate("webhook",
		map[string]any{},
		map[string]any{"headers": map[string]any{"Authorization": MaskedPrefix + ":…abc123"}},
	)
	if err == nil {
		t.Fatal("planting a masking sentinel inside a structure must produce an error")
	}
	assertEnglish(t, "rejectMaskedInContainers", err.Error())
	// The sentinel literal (__masked__) is shown in the message so operators can
	// see which value is at fault.
	if !strings.Contains(err.Error(), MaskedPrefix) {
		t.Errorf("masking sentinel is missing from the message: %q", err.Error())
	}
}
