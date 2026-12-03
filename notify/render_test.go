package notify

import (
	"strings"
	"testing"
	"unicode/utf8"
)

func TestTruncateBytesKeepsValidUTF8(t *testing.T) {
	// This is the package's most important invariant. WeCom caps length in
	// **bytes**, and one Chinese character is 3 bytes; any naive byte-slicing
	// implementation cuts a character in half, producing invalid UTF-8 that
	// the platform rejects. Use several mixed Chinese/English inputs with
	// coprime lengths to hit every possible cut point.
	inputs := []string{
		"\U00004E2D\U00006587\U00006D4B\U00008BD5\U00005185\U00005BB9",
		"\U00006DF7\U00005408 mixed \U00005185\U00005BB9 content",
		"a\U00004E2Db\U00006587c\U00006D4Bd\U00008BD5e",
		"🔴🟠🟡🔵", // 4-byte emoji; a wrong cut is even more visible
		strings.Repeat("\U00006F0F\U00006D1E", 100),
	}
	for _, in := range inputs {
		for max := 1; max <= len(in)+2; max++ {
			got := TruncateBytes(in, max)
			if !utf8.ValidString(got) {
				t.Fatalf("input %q max=%d: produced invalid UTF-8 %q", in, max, got)
			}
			if len(got) > max {
				t.Fatalf("input %q max=%d: result of %d bytes exceeds the cap", in, max, len(got))
			}
			// When not truncated, the content must not change.
			if len(in) <= max && got != in {
				t.Fatalf("input %q max=%d: content changed although within the cap -> %q", in, max, got)
			}
		}
	}
}

func TestTruncateBytesZeroMeansUnlimited(t *testing.T) {
	long := strings.Repeat("x", 10000)
	if got := TruncateBytes(long, 0); got != long {
		t.Fatal("max=0 must mean unlimited")
	}
	if got := TruncateBytes(long, -5); got != long {
		t.Fatal("max<0 must mean unlimited")
	}
}

func TestTruncateBytesEllipsisBudget(t *testing.T) {
	// When max is smaller than the ellipsis itself, appending one must not
	// push the result back over the cap.
	got := TruncateBytes("abcdefgh", 1)
	if len(got) > 1 {
		t.Fatalf("with max=1 the result %q of length %d exceeds the cap", got, len(got))
	}
	// Normally the ellipsis is appended.
	if got := TruncateBytes("abcdefgh", 5); !strings.HasSuffix(got, ellipsis) {
		t.Fatalf("expected an ellipsis, got %q", got)
	}
}

func TestTruncateRunesCountsCharactersNotBytes(t *testing.T) {
	// The unit difference from TruncateBytes must be kept: Telegram caps
	// length in characters; a byte-based cap would cut a Chinese message
	// down to a third.
	s := "\U00004E00\U00004E8C\U00004E09\U000056DB\U00004E94\U0000516D\U00004E03\U0000516B\U00004E5D\U00005341"
	got := TruncateRunes(s, 5)
	if n := utf8.RuneCountInString(got); n != 5 {
		t.Fatalf("expected 5 characters, got %d (%q)", n, got)
	}
	// The same string under a byte cap must come out clearly shorter.
	if utf8.RuneCountInString(TruncateBytes(s, 5)) >= 5 {
		t.Fatal("the byte cap must not produce the same character count as the rune cap")
	}
}

func TestOneLineCollapsesWhitespace(t *testing.T) {
	got := OneLine("\U00007B2C\U00004E00\U0000884C\n\n\U00007B2C\U00004E8C\U0000884C\t\U00005E26\U00005236\U00008868   \U0000591A\U00007A7A\U0000683C", 0)
	if strings.ContainsAny(got, "\n\t") {
		t.Fatalf("all whitespace must be folded, got %q", got)
	}
	if strings.Contains(got, "  ") {
		t.Fatalf("consecutive spaces must not survive, got %q", got)
	}
	// After truncation the result must still be readable and valid.
	got = OneLine("\U00004E00\U00004E8C\U00004E09\U000056DB\U00004E94\U0000516D\U00004E03\U0000516B\U00004E5D\U00005341", 4)
	if n := utf8.RuneCountInString(got); n != 4 {
		t.Fatalf("expected 4 characters, got %d (%q)", n, got)
	}
}

func TestTruncateHTMLNeverCutsTagInHalf(t *testing.T) {
	// Truncating HTML directly can slice out a fragment like `<a href="htt`;
	// the platform then rejects the whole message.
	s := "<b>\U00006807\U00009898</b>\U00006B63\U00006587\U00006B63\U00006587\U00006B63\U00006587<a href=\"https://example.com/very/long/path\">\U000067E5\U0000770B\U00008BE6\U000060C5</a>"
	for max := 1; max <= utf8.RuneCountInString(s)+2; max++ {
		got := TruncateHTML(s, max)
		if n := utf8.RuneCountInString(got); max > 0 && n > max {
			t.Fatalf("max=%d: result of %d characters exceeds the cap", max, n)
		}
		// The tail must not hold an unclosed `<` (a `<` in the last stretch
		// with no `>` after it).
		if lt := strings.LastIndex(got, "<"); lt >= 0 && !strings.Contains(got[lt:], ">") {
			t.Fatalf("max=%d: tail tag cut in half -> %q", max, got)
		}
	}
}

func TestAssetLineOmitsExcess(t *testing.T) {
	if got := assetLine(nil, 3); got != "" {
		t.Fatalf("no assets must return an empty string, got %q", got)
	}
	if got := assetLine([]string{"a", "b"}, 3); got != "a, b" {
		t.Fatalf("within the limit everything must be listed, got %q", got)
	}
	// Over the limit the total must be noted, otherwise the reader cannot
	// tell how many assets were left out.
	got := assetLine([]string{"a", "b", "c", "d", "e"}, 2)
	if !strings.Contains(got, ", and 5 more") {
		t.Fatalf("the total of 5 must be noted, got %q", got)
	}
}

func TestSeverityAndStatusLabels(t *testing.T) {
	if AtLeast("", "low") {
		t.Fatal("an empty severity has rank 0 and must be blocked by any threshold")
	}
	if !AtLeast("critical", "") {
		t.Fatal("an empty threshold must let everything through")
	}
	if got := StatusLabel("fixed"); got != "Fixed" {
		t.Fatalf("unexpected status mapping, got %q", got)
	}
	// An unknown status is echoed as-is; no label is invented.
	if got := StatusLabel("weird_status"); got != "weird_status" {
		t.Fatalf("an unknown status must be echoed as-is, got %q", got)
	}
}

// TestTruncateHTMLNeverCutsEntity covers a gap the audit pointed out:
// truncation must avoid not only half a tag but also a cut-off HTML
// entity.
//
// Once `&amp;` is sliced into `&amp`, a parser that only accepts
// well-formed entities may reject the **whole** message -- and over-long
// digest messages are already common, so the cost is too high.
func TestTruncateHTMLNeverCutsEntity(t *testing.T) {
	s := "aaaa&amp;bbbb&lt;cccc&quot;dddd"
	for max := 1; max <= utf8.RuneCountInString(s)+2; max++ {
		got := TruncateHTML(s, max)
		// The tail must not hold an entity fragment ("an & with no
		// matching ;").
		if amp := strings.LastIndex(got, "&"); amp >= 0 && !strings.Contains(got[amp:], ";") {
			t.Fatalf("max=%d: entity fragment left in the tail %q", max, got[amp:])
		}
		if strings.Contains(got, "&amp\x00") {
			t.Fatalf("max=%d: malformed entity appeared", max)
		}
	}
}
