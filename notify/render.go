package notify

import (
	"strings"
	"unicode/utf8"
)

const ellipsis = "…"

// TruncateBytes truncates s to at most max bytes, guaranteeing valid UTF-8
// with no character cut in half.
//
// Why it must cut on character boundaries: the WeCom group robot's markdown
// has a hard 4096-**byte** cap (not characters), and one Chinese character
// is 3 bytes. Slicing raw bytes would cut a character in half, producing
// invalid UTF-8 — the platform either rejects the whole message or renders
// mojibake boxes. The approach here is to walk backwards from the budget
// position to the nearest rune start byte (utf8.RuneStart detects
// continuation bytes 0b10xxxxxx).
//
// max<=0 means unlimited. An ellipsis is appended after truncation, unless
// max is too small to fit one.
func TruncateBytes(s string, max int) string {
	if max <= 0 || len(s) <= max {
		return s
	}
	budget := max - len(ellipsis)
	suffix := ellipsis
	if budget < 0 {
		// max shorter than the ellipsis: drop the ellipsis and truncate
		// plainly, so the result does not exceed max after all.
		budget = max
		suffix = ""
	}
	cut := budget
	for cut > 0 && !utf8.RuneStart(s[cut]) {
		cut--
	}
	return s[:cut] + suffix
}

// OneLine compresses multi-line text into a single line: fold all whitespace,
// then truncate by character count. Used for heading lines in IM messages —
// summaries often contain newlines that would wreck table/title layout if
// stuffed in raw. max<=0 means unlimited length.
func OneLine(s string, max int) string {
	s = strings.Join(strings.Fields(s), " ")
	return TruncateRunes(s, max)
}

// TruncateRunes truncates s to at most max characters (not bytes), appending
// an ellipsis when it cuts. max<=0 means unlimited.
//
// The difference from TruncateBytes is the platform's unit: WeCom limits
// length in bytes, Telegram in characters. Using the wrong unit does not
// error; it just cuts the message far shorter than intended (1 Chinese
// character = 3 bytes, so a 4096-byte cut leaves only about 1365
// characters), so both functions must be kept and chosen per channel.
func TruncateRunes(s string, max int) string {
	if max <= 0 {
		return s
	}
	runes := []rune(s)
	if len(runes) <= max {
		return s
	}
	if max <= 1 {
		return string(runes[:max])
	}
	return string(runes[:max-1]) + ellipsis
}

// TruncateHTML truncates an HTML fragment by character count without
// producing half a tag.
//
// Truncating HTML by raw characters can slice out a broken tag like
// `<a href="htt`; the platform's parser then either errors and rejects the
// whole message or swallows the rest of the body as an attribute value. The
// approach: truncate by characters first, then check whether the tail has an
// unclosed `<` and back off to before it.
//
// No tag balancing (closing </b> etc.): Telegram's HTML parser auto-closes
// unclosed tags, and implementing balancing ourselves would mean handling
// quotes in attributes, comments, and self-closing tags — complexity out of
// proportion to the benefit.
func TruncateHTML(s string, max int) string {
	if max <= 0 || len([]rune(s)) <= max {
		return s
	}
	cut := TruncateRunes(s, max)
	// If the tail is a fragment starting with `<` (no `>` after the last
	// `<`), back off to before the `<`.
	if lt := strings.LastIndex(cut, "<"); lt >= 0 && !strings.Contains(cut[lt:], ">") {
		cut = cut[:lt]
	}
	// If the tail is a cut-off HTML entity (e.g. `&amp;` sliced into `&amp`),
	// back off the same way. An entity fragment can get the **whole message**
	// rejected by a parser that only accepts well-formed entities — digest
	// messages exceeding the length cap are already common, and losing the
	// entire notification over that is not worth it.
	if amp := strings.LastIndex(cut, "&"); amp >= 0 && !strings.Contains(cut[amp:], ";") {
		cut = cut[:amp]
	}
	return cut
}

// packItemCount computes how many items fit **whole** within the budget, for
// digest messages packed by whole item.
//
// Why pack whole items instead of rendering everything then truncating:
// truncation makes the latter half of the items vanish into thin air while
// their delivery records are still marked delivered — invisible in the
// message, invisible in delivery history, and the findings are simply gone.
// Packed whole, the items that do not fit stay in the DB as the next batch,
// and the kept value the caller receives is the count this message truly
// delivered.
//
// Parameters: maxSize<=0 means unlimited; reserve is the amount reserved for
// the message head/tail; size does the measuring (platforms differ: WeCom and
// DingTalk count bytes, Telegram counts characters — the wrong unit does not
// error, it just squeezes a Chinese message far below the cap); render
// produces item idx's actual text — length varies with content and cannot be
// estimated.
//
// Always returns at least 1 (while any items remain). Even an extremely
// over-long single item must be sent, backstopped by the caller's final
// truncation; otherwise one over-long finding would wedge the whole batch in
// place forever.
func packItemCount(items []Item, maxSize, reserve int, footer string, size func(string) int, render func(Item, int) string) int {
	if maxSize <= 0 {
		return len(items)
	}
	budget := maxSize - reserve - size(footer)
	if budget < 0 {
		budget = 0
	}
	used := 0
	for i, it := range items {
		used += size(render(it, i))
		if used > budget && i > 0 {
			return i
		}
	}
	return len(items)
}

// byteSize / runeSize are the two measuring units for packItemCount, named so
// call sites avoid bare func(s string) int closures — otherwise it is hard to
// see at a glance which unit is in use.
func byteSize(s string) int { return len(s) }
func runeSize(s string) int { return utf8.RuneCountInString(s) }

// assetLine renders the asset list as one display line; beyond limit items
// the rest are omitted with a total noted. A finding can be anchored to
// dozens of assets, and listing them all would blow up the message.
func assetLine(assets []string, limit int) string {
	if len(assets) == 0 {
		return ""
	}
	if limit <= 0 || len(assets) <= limit {
		return strings.Join(assets, ", ")
	}
	return strings.Join(assets[:limit], ", ") + ", and " + itoa(len(assets)) + " more"
}

// itoa is a short alias for strconv.Itoa, used only for stitching display
// text, avoiding strconv imports everywhere.
func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	neg := n < 0
	if neg {
		n = -n
	}
	var buf [20]byte
	i := len(buf)
	for n > 0 {
		i--
		buf[i] = byte('0' + n%10)
		n /= 10
	}
	if neg {
		i--
		buf[i] = '-'
	}
	return string(buf[i:])
}
