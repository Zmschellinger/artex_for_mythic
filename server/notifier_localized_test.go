package server

import (
	"context"
	"errors"
	"fmt"
	"testing"

	"github.com/Autumn-27/artex/db"
)

// TestNotifierDeliveryReasonsLocalized guards F17: every delivery failure/defer
// reason that notifier.go writes into notification_deliveries.last_error — which
// notify_api.go echoes back to the delivery-history table in delivery-list.tsx —
// must be English (no Hangul, no Chinese Han). Diagnostic log.Printf lines stay
// in the original language (Z2) and are intentionally not covered here.
func TestNotifierDeliveryReasonsLocalized(t *testing.T) {
	// Format every constant with ASCII arguments so any leftover Han ideograph is
	// the constant's own, not injected by the test data.
	cases := []struct {
		label string
		msg   string
	}{
		{"channelKindUnregistered", fmt.Sprintf(errDeliveryChannelKindUnregistered, "webhook")},
		{"snapshotUnrenderable", errDeliverySnapshotUnrenderable},
		{"channelLengthCapped", fmt.Sprintf(errDeliveryChannelLengthCapped, 3)},
		{"noDeliveredCount", fmt.Sprintf(errDeliveryNoDeliveredCount, 0)},
		{"retryExhausted", fmt.Sprintf(errDeliveryRetryExhausted, db.MaxNotifyAttempts, errors.New("boom"))},
		{"snapshotEmpty", fmt.Sprintf(errDeliverySnapshotEmpty, 7)},
		{"snapshotParse", fmt.Errorf(errDeliverySnapshotParse, 9, errors.New("unexpected end of JSON input")).Error()},
		{"batchAllUnparseable", fmt.Sprintf(errDeliveryBatchAllUnparseable, 2)},
	}
	for _, c := range cases {
		assertEnglishError(t, c.label, c.msg)
	}
}

// TestNotifierParseSnapshotErrorsEnglish exercises the real parseSnapshot paths
// that surface as last_error through renderSingle → FailDeliveries, asserting
// the English catalog values (the parser trMsg's its templates). parseSnapshot
// is a package-level pure function, so no DB or Server is needed.
func TestNotifierParseSnapshotErrorsEnglish(t *testing.T) {
	// Empty snapshot.
	_, err := parseSnapshot(&db.NotificationDelivery{ID: 7})
	if err == nil {
		t.Fatal("an empty snapshot should not pass without an error")
	}
	if want := "The event snapshot for delivery item #7 is empty"; err.Error() != want {
		t.Fatalf("parseSnapshot.empty: error = %q, want %q", err.Error(), want)
	}
	assertEnglishError(t, "parseSnapshot.empty", err.Error())

	// Malformed JSON snapshot.
	_, err = parseSnapshot(&db.NotificationDelivery{ID: 9, Snapshot: []byte("{bad")})
	if err == nil {
		t.Fatal("a malformed JSON snapshot should not pass without an error")
	}
	if want := "Failed to parse the event snapshot of delivery item #9: invalid character 'b' looking for beginning of object key string"; err.Error() != want {
		t.Fatalf("parseSnapshot.malformed: error = %q, want %q", err.Error(), want)
	}
	assertEnglishError(t, "parseSnapshot.malformed", err.Error())
}

// TestNotifierRenderBatchAllUnparseableEnglish drives the real renderBatch
// "every snapshot is unparseable" branch and asserts the English catalog value.
// With all snapshots empty, every delivery is skipped before itemFor (and thus
// before n.pg), so a zero-value Notifier reaches the
// errDeliveryBatchAllUnparseable return without touching the database.
func TestNotifierRenderBatchAllUnparseableEnglish(t *testing.T) {
	n := &Notifier{}
	deliveries := []*db.NotificationDelivery{{ID: 1}, {ID: 2}}
	_, _, err := n.renderBatch(context.Background(), deliveries, "", 30)
	if err == nil {
		t.Fatal("expected an error when every snapshot is unparseable")
	}
	if want := "Failed to parse all 2 deliveries in the summary batch"; err.Error() != want {
		t.Fatalf("renderBatch.allUnparseable: error = %q, want %q", err.Error(), want)
	}
	assertEnglishError(t, "renderBatch.allUnparseable", err.Error())
}
