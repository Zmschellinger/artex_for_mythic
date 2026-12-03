package server

import (
	"fmt"
	"net/http/httptest"
	"testing"

	"github.com/Autumn-27/artex/db"
)

// Regression guard keeping the notification-settings API response messages and
// the test message of notify_api.go English-only. The English judgment reuses
// assertEnglishError (no Hangul, no Han) from F3a.

// TestNotifyErrorConstantsLocalized asserts all ten response constants and the
// three test-message constants are English. Reverting any one of them to Korean
// or Chinese fails this test.
func TestNotifyErrorConstantsLocalized(t *testing.T) {
	cases := map[string]string{
		"notifyErrBadJSON":         notifyErrBadJSON,
		"notifyErrKindInvalidFmt":  fmt.Sprintf(notifyErrKindInvalidFmt, "email / webhook"),
		"notifyErrNameMissing":     notifyErrNameMissing,
		"notifyErrNameEmpty":       notifyErrNameEmpty,
		"notifyErrModeInvalid":     notifyErrModeInvalid,
		"notifyErrRateNegative":    notifyErrRateNegative,
		"notifyErrChannelID":       notifyErrChannelID,
		"notifyErrKindUnregFmt":    fmt.Sprintf(notifyErrKindUnregFmt, "bogus"),
		"notifyErrDeliveryID":      notifyErrDeliveryID,
		"notifyErrChannelNotFound": notifyErrChannelNotFound,
		"notifyTestName":           notifyTestName,
		"notifyTestClass":          notifyTestClass,
		"notifyTestSummary":        notifyTestSummary,
	}
	for label, msg := range cases {
		assertEnglishError(t, label, msg)
	}
}

// TestNotifyChannelLookupErrLocalized exercises the "channel missing → 404" path
// with the real code. notifyChannelLookupErr is a package-level function that
// only needs w and err (no Server/DB), so passing the sentinel error straight
// through verifies, without a DB, that the English constant lands in the 404
// response body.
func TestNotifyChannelLookupErrLocalized(t *testing.T) {
	rec := httptest.NewRecorder()
	notifyChannelLookupErr(rec, db.ErrNotificationChannelNotFound)
	if rec.Code != 404 {
		t.Fatalf("status code = %d, want = 404 (body %q)", rec.Code, rec.Body.String())
	}
	got := decodeErrorField(t, rec.Body.Bytes())
	if got != notifyErrChannelNotFound {
		t.Fatalf("response message = %q, want = %q", got, notifyErrChannelNotFound)
	}
	assertEnglishError(t, "channel_not_found", got)
}

// TestNotifyTestMessageLocalized assembles the channel-connectivity test
// message with the pure function and checks the body actually sent to the user
// (name, class, summary) is English. No DB or network is needed.
func TestNotifyTestMessageLocalized(t *testing.T) {
	const base = "https://artex.example.test"
	msg := notifyTestMessage(base)
	if len(msg.Items) != 1 {
		t.Fatalf("test message item count = %d, want = 1", len(msg.Items))
	}
	item := msg.Items[0]
	assertEnglishError(t, "test.name", item.Name)
	assertEnglishError(t, "test.class", item.VulnClass)
	assertEnglishError(t, "test.summary", item.Summary)
	if msg.HomeURL != base || item.DetailURL != base {
		t.Fatalf("link preservation failed: HomeURL=%q DetailURL=%q (want %q)", msg.HomeURL, item.DetailURL, base)
	}
}
