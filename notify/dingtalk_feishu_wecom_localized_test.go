package notify

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"testing"
)

// asciiStatusChangeItem builds a status-change item with no Han characters
// (pure ASCII). If a label reverts to Chinese, Han appears in the rendered
// output, so only with Han-free data does the "zero Han in the whole output"
// assertion pinpoint label regressions.
func asciiStatusChangeItem() Item {
	return Item{
		FindingID:  7,
		Name:       "login-flaw",
		VulnClass:  "SQLi",
		Severity:   "high",
		Summary:    "SQL injection via q param",
		Assets:     []string{"a.example.com"},
		DetailURL:  "https://platform.example/finding/7",
		FromStatus: "pending",
		ToStatus:   "fixed",
	}
}

func mustJSON(t *testing.T, v any) string {
	t.Helper()
	b, err := json.Marshal(v)
	if err != nil {
		t.Fatalf("failed to marshal the card: %v", err)
	}
	return string(b)
}

// TestFeishuItemLinesLocalized checks that the field labels of the Feishu
// single-item card body (status change, class, asset, summary) are in English
// and match markdown.go (F4-2) character for character. feishu.go keeps its
// own copy of these labels (not the shared 3-channel markdown function), so
// this pin is needed on top of shared-function coverage to catch the Feishu
// body alone reverting to Chinese.
func TestFeishuItemLinesLocalized(t *testing.T) {
	got := feishuItemLines(asciiStatusChangeItem())
	assertEnglish(t, "feishuItemLines", got)
	for _, want := range []string{
		"**Status change**: Pending → Fixed",
		"**Class**: SQLi",
		"**Asset**: a.example.com",
		"**Summary**: SQL injection via q param",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("Feishu single-item body must contain %q:\n%s", want, got)
		}
	}
}

// TestFeishuCardButtonsLocalized checks that the Feishu card button labels
// ("View details", "View all on the platform") are in English and that the
// whole card is Han-free (with ASCII data).
func TestFeishuCardButtonsLocalized(t *testing.T) {
	// Single item: the "View details" button (when DetailURL is set).
	single, _ := feishuCard(Message{Items: []Item{asciiStatusChangeItem()}})
	singleJSON := mustJSON(t, single)
	if hasHan(singleJSON) {
		t.Errorf("Chinese characters remain in the single-item Feishu card:\n%s", singleJSON)
	}
	if !strings.Contains(singleJSON, "View details") {
		t.Errorf("single-item Feishu card must have a 'View details' button:\n%s", singleJSON)
	}

	// Batch: the "View all on the platform" button (when HomeURL is set).
	batch, _ := feishuCard(Message{Batch: true, HomeURL: "https://platform.example", Items: hanFreeItems(2)})
	batchJSON := mustJSON(t, batch)
	if hasHan(batchJSON) {
		t.Errorf("Chinese characters remain in the batch Feishu card:\n%s", batchJSON)
	}
	if !strings.Contains(batchJSON, "View all on the platform") {
		t.Errorf("batch Feishu card must have a 'View all on the platform' button:\n%s", batchJSON)
	}
}

// TestDingTalkActionCardButtonLocalized checks that the DingTalk ActionCard
// "View details" button (singleTitle) is in English, via the real Send path
// (fake receiver).
func TestDingTalkActionCardButtonLocalized(t *testing.T) {
	var singleTitle string
	srv := capturePost(t, `{"errcode":0,"errmsg":"ok"}`, func(_ *testing.T, body map[string]any, _ *http.Request) {
		card, _ := body["actionCard"].(map[string]any)
		singleTitle, _ = card["singleTitle"].(string)
	})
	m := Message{Items: []Item{asciiStatusChangeItem()}}
	if _, err := (dingTalkChannel{}).Send(context.Background(), map[string]any{"webhook": srv.URL}, m); err != nil {
		t.Fatalf("send failed: %v", err)
	}
	if singleTitle != "View details" {
		t.Errorf("DingTalk ActionCard singleTitle must be 'View details', got %q", singleTitle)
	}
}

// TestChinaPlatformValidateLocalized checks that DingTalk/Feishu/WeCom config
// validation errors are in English and keep the "Webhook" wording (the
// notification settings save/test APIs surface them to users).
func TestChinaPlatformValidateLocalized(t *testing.T) {
	for _, kind := range []string{KindDingTalk, KindFeishu, KindWeCom} {
		ch, ok := Get(kind)
		if !ok {
			t.Fatalf("%s channel is not registered", kind)
		}

		// Empty config: "webhook URL is missing"
		missing := ch.Validate(map[string]any{})
		if missing == nil {
			t.Fatalf("%s: empty config must fail validation", kind)
		}
		assertEnglish(t, kind+" missing", missing.Error())
		if !strings.Contains(missing.Error(), "webhook") || !strings.Contains(missing.Error(), "missing") {
			t.Errorf("%s: missing-value error must be 'webhook URL is missing', got %q", kind, missing)
		}

		// Bad URL (ftp): "invalid webhook URL: …"
		bad := ch.Validate(map[string]any{"webhook": "ftp://x"})
		if bad == nil {
			t.Fatalf("%s: ftp URL must fail validation", kind)
		}
		if hasHan(bad.Error()) {
			t.Errorf("%s: Chinese characters remain in the bad-URL error: %q", kind, bad)
		}
		if !strings.Contains(bad.Error(), "invalid webhook URL") {
			t.Errorf("%s: bad-URL error must start with 'invalid webhook URL', got %q", kind, bad)
		}
	}
}

// TestChinaPlatformSendErrorsLocalized checks that DingTalk/Feishu/WeCom
// delivery failure reasons are recorded in English in the delivery history
// (last_error). Platform names match the UI channel labels
// (DingTalk/Feishu/WeCom). The server errmsg is ASCII, so any Han in the error
// means the boilerplate wording regressed to Chinese.
func TestChinaPlatformSendErrorsLocalized(t *testing.T) {
	// Business error code path (HTTP 200 + errcode/code != 0 in the body).
	bizCases := []struct {
		kind     string
		resp     string
		wantSubs []string
	}{
		{KindDingTalk, `{"errcode":310000,"errmsg":"keyword not matched"}`, []string{"DingTalk returned an error", "310000"}},
		{KindFeishu, `{"code":19021,"msg":"sign error"}`, []string{"Feishu returned an error", "19021"}},
		{KindWeCom, `{"errcode":45009,"errmsg":"freq out of limit"}`, []string{"WeCom request was rate-limited", "45009"}},
		{KindWeCom, `{"errcode":93000,"errmsg":"invalid webhook"}`, []string{"WeCom returned an error", "93000"}},
	}
	for _, tc := range bizCases {
		srv := capturePost(t, tc.resp, nil)
		ch, ok := Get(tc.kind)
		if !ok {
			t.Fatalf("%s channel is not registered", tc.kind)
		}
		_, err := ch.Send(context.Background(), map[string]any{"webhook": srv.URL}, singleMsg())
		if err == nil {
			t.Fatalf("%s: response %s must be an error", tc.kind, tc.resp)
		}
		if hasHan(err.Error()) {
			t.Errorf("%s: Chinese characters remain in the send error: %q", tc.kind, err)
		}
		for _, sub := range tc.wantSubs {
			if !strings.Contains(err.Error(), sub) {
				t.Errorf("%s: send error must contain %q, got %q", tc.kind, sub, err)
			}
		}
	}

	// Non-JSON response parse-failure path: "failed to parse the <platform> response".
	parseCases := []struct {
		kind     string
		platform string
	}{
		{KindDingTalk, "DingTalk"},
		{KindFeishu, "Feishu"},
		{KindWeCom, "WeCom"},
	}
	for _, pc := range parseCases {
		srv := capturePost(t, `not-json`, nil)
		ch, ok := Get(pc.kind)
		if !ok {
			t.Fatalf("%s channel is not registered", pc.kind)
		}
		_, err := ch.Send(context.Background(), map[string]any{"webhook": srv.URL}, singleMsg())
		if err == nil {
			t.Fatalf("%s: non-JSON response must be an error", pc.kind)
		}
		want := "failed to parse the " + pc.platform + " response"
		if !strings.Contains(err.Error(), want) {
			t.Errorf("%s: parse-failure error must contain %q, got %q", pc.kind, want, err)
		}
	}
}
