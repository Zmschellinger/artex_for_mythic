package intercept

// judgeActionLabel returns the display label for an interception verdict action.
// The 2026-11-25 English-only conversion collapsed the per-language table: the
// enum values (allow/deny/ask) are their own English labels, so this is an
// identity pass-through with the same unknown-action fallback as before.
func judgeActionLabel(action string) string {
	return action
}
