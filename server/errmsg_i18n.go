package server

// trMsg is a vestigial no-op from the retired localization layer. The 2026-11-25
// English-only conversion translated every Korean source constant to English
// directly and deleted the generated catalog (errmsg_catalog.go), so this
// function now returns its argument unchanged. Call sites will be cleaned up
// mechanically in a follow-up; keeping the function avoids a 35-file sweep in
// the same commit as the catalog deletion.
func trMsg(s string) string { return s }
