package notify

import (
	"strings"
	"testing"
)

// hanFreeItems builds only items with no CJK Han (ASCII name/class/summary).
// If a label reverts to Chinese, Han appears across the rendered output, so
// only with Han-free data does the "zero Han in the whole output" assertion
// pinpoint label regressions.
func hanFreeItems(n int) []Item {
	items := make([]Item, 0, n)
	for i := 0; i < n; i++ {
		items = append(items, Item{
			FindingID: int64(i + 1),
			Name:      "login-flaw",
			VulnClass: "SQLi",
			Severity:  "high",
			Summary:   "SQL injection via q param",
			Assets:    []string{"a.example.com"},
		})
	}
	return items
}

// TestMarkdownTitleLocalized checks markdownTitle, shared by the
// markdown-family channels (dingtalk/wecom) plus feishu, html, telegram, and
// webhook, which also use the title. If any of it reverts to Chinese, the
// titles of all five channels end up mixed-language.
func TestMarkdownTitleLocalized(t *testing.T) {
	// Batch (digest): "Finding summary · N total"
	got := markdownTitle(Message{Batch: true, Items: hanFreeItems(3)})
	assertEnglish(t, "markdownTitle(batch)", got)
	if !strings.Contains(got, "Finding summary") || !strings.Contains(got, "3 total") {
		t.Errorf("batch title must look like 'Finding summary · 3 total', got %q", got)
	}
	// No items: "Finding notification"
	empty := markdownTitle(Message{})
	assertEnglish(t, "markdownTitle(empty)", empty)
	if empty != "Finding notification" {
		t.Errorf("empty-message title must be 'Finding notification', got %q", empty)
	}
}

// TestMarkdownBatchIntroLocalized checks the digest intro (time window, count,
// overflow note). The item data is Han-free, so any Han in the output means
// the intro wording regressed to Chinese.
func TestMarkdownBatchIntroLocalized(t *testing.T) {
	items := hanFreeItems(3)

	// With a time window: "N new findings in the last N minutes"
	win := markdownBatchIntro(Message{Batch: true, WindowMinutes: 30}, items, 3)
	if hasHan(win) {
		t.Errorf("Chinese characters remain in the windowed intro: %q", win)
	}
	if !strings.Contains(win, "last 30 minutes") || !strings.Contains(win, "3 new findings") {
		t.Errorf("windowed intro must look like '3 new findings in the last 30 minutes', got %q", win)
	}

	// Without a time window: "N new findings" (no minute count)
	noWin := markdownBatchIntro(Message{Batch: true}, items, 3)
	if hasHan(noWin) {
		t.Errorf("Chinese characters remain in the intro: %q", noWin)
	}
	if !strings.Contains(noWin, "3 new findings") || strings.Contains(noWin, "minutes") {
		t.Errorf("windowless intro must be '3 new findings' (no minute count), got %q", noWin)
	}

	// Only part fits: "(showing the first N; the remaining N follow in the next message)"
	trunc := markdownBatchIntro(Message{Batch: true, WindowMinutes: 30}, items, 5)
	if hasHan(trunc) {
		t.Errorf("Chinese characters remain in the overflow note: %q", trunc)
	}
	for _, want := range []string{"showing the first 3", "remaining 2", "next message"} {
		if !strings.Contains(trunc, want) {
			t.Errorf("overflow note must contain %q, got %q", want, trunc)
		}
	}
}

// TestWriteItemLabelsLocalized checks the field labels (status change, class,
// asset, summary) and the details link of the single-item render (the shared
// 3-channel markdown path).
func TestWriteItemLabelsLocalized(t *testing.T) {
	it := Item{
		Name:       "login-flaw",
		VulnClass:  "SQLi",
		Severity:   "high",
		Summary:    "SQL injection via q param",
		Assets:     []string{"a.example.com"},
		DetailURL:  "https://platform.example/finding/1",
		FromStatus: "pending",
		ToStatus:   "fixed",
	}
	var b strings.Builder
	writeItem(&b, it, "", true)
	got := b.String()

	assertEnglish(t, "writeItem(single)", got)
	for _, want := range []string{
		"**Status change**: Pending → Fixed",
		"**Class**: SQLi",
		"**Asset**: a.example.com",
		"**Summary**: SQL injection via q param",
		"[View details](https://platform.example/finding/1)",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("single-item render must contain %q:\n%s", want, got)
		}
	}
}

// TestMarkdownBodyFooterLocalized checks the platform link at the end of the
// batch body (appended only when HomeURL is set).
func TestMarkdownBodyFooterLocalized(t *testing.T) {
	m := Message{Batch: true, HomeURL: "https://platform.example", Items: hanFreeItems(2)}
	body, kept := markdownBody(m, 0)
	if kept != 2 {
		t.Fatalf("with no limit (0) both items must be included, got %d", kept)
	}
	if !strings.Contains(body, "[View all on the platform](https://platform.example)") {
		t.Errorf("body must end with a 'View all on the platform' link:\n%s", body)
	}
}
