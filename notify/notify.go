// Package notify implements the IM / email push channel adapter layer for
// finding discoveries.
//
// Layering: this package is a **leaf package**, depending only on the standard
// library. It knows nothing about the database or the server. Channel config
// arrives as map[string]any (matching the notification_channels.config JSONB
// column), and the content to push arrives as a Message. The benefit of this
// split: signature computation, UTF-8 truncation, filter matching — the parts
// that genuinely tend to break — can be unit-tested without PostgreSQL, and
// the host only orchestrates on the server side.
//
// Concurrency contract: Channel implementations must be **stateless**. The
// same Channel instance is reused concurrently by multiple channel configs
// (even multiple robot instances of the same channel); all credentials come
// in via the cfg parameter, and caching things like webhook URLs into the
// implementation's own fields is not allowed.
package notify

// Channel type identifiers. The values are also the legal set for
// notification_channels.kind, validated by a server-side allowlist (same
// reasoning as findings.status: no DB CHECK, making it easy to add channels
// later).
const (
	KindDingTalk = "dingtalk" // DingTalk custom robot
	KindFeishu   = "feishu"   // Feishu (incl. Lark) custom robot
	KindWeCom    = "wecom"    // WeCom group robot
	KindWebhook  = "webhook"  // generic webhook: custom method/headers/JSON template
	KindTelegram = "telegram" // Telegram Bot API
	KindEmail    = "email"    // SMTP email
)

// Event kinds, matching notification_events.kind.
const (
	EventFindingCreated       = "finding_created"
	EventFindingStatusChanged = "finding_status_changed"
)

// InitKind is the fallback for an empty kind in config.
const InitKind = KindDingTalk

// severityRank maps finding severities to comparable ordinals. An unknown
// severity returns 0, so any min_severity setting keeps unknown severities
// out — when in doubt, don't push, to avoid false-positive spam.
var severityRank = map[string]int{
	"low":      1,
	"medium":   2,
	"high":     3,
	"critical": 4,
}

// SeverityRank returns the ordinal for a severity; 0 for unknown.
func SeverityRank(severity string) int { return severityRank[severity] }

// Lang, when wired by the server, returns the active user-facing output language
// ("en"/"ko"/"zh"/"es"/"ja") for the strings this leaf package renders into push /
// email messages (severity and status labels). Kept as an injected func so the
// package stays standard-library-only: it does not import config/db/server. nil
// English-only conversion (2026-11-25): all notification labels are English.
// The Lang hook remains for the server's startup wiring but is now vestigial.
var Lang func() string

func labelLang() string { return "en" }

// severityLabels / statusLabels hold the English display strings (2026-11-25
// English-only conversion; the retired per-language maps are gone).
var severityLabels = map[string]string{
	"critical": "🔴 Critical", "high": "🟠 High", "medium": "🟡 Medium", "low": "🔵 Low",
}

var statusLabels = map[string]string{
	"pending": "Pending", "in_progress": "In progress", "confirmed": "Confirmed",
	"resolved": "Resolved", "fixed": "Fixed", "false_positive": "False positive",
	"ignored": "Ignored", "duplicate": "Duplicate", "risk_accepted": "Risk accepted",
}

// SeverityLabel returns the emoji-prefixed severity name (in the current
// output language), used in message titles and card coloring. An unknown
// severity is echoed as-is, never invented.
func SeverityLabel(severity string) string {
	if v, ok := severityLabels[severity]; ok {
		return v
	}
	return severity
}

// StatusLabel translates a triage status into the current output language,
// for status-change messages. Unknown statuses are echoed as-is.
func StatusLabel(status string) string {
	if v, ok := statusLabels[status]; ok {
		return v
	}
	return status
}

// AtLeast reports whether severity reaches the min threshold. An empty min
// means no threshold and always passes. Note that an unknown severity has
// ordinal 0 and is rejected by any non-empty min (see the severityRank
// comment).
func AtLeast(severity, min string) bool {
	if min == "" {
		return true
	}
	return SeverityRank(severity) >= SeverityRank(min)
}
