package notify

import (
	"encoding/json"
	"fmt"
	"slices"
	"strings"
)

// Filter is the contract for the notification_channels.filter JSONB column:
// a channel instance's filter conditions. Every field is optional; the default
// is "no filtering" — which is also the fallback semantics for malformed
// config, see ParseFilter.
type Filter struct {
	// MinSeverity is the minimum-severity threshold (low/medium/high/critical);
	// empty = no threshold.
	MinSeverity string `json:"min_severity"`
	// Empty TaskIDs / AssetIDs arrays mean unrestricted; non-empty requires the
	// event to intersect them.
	TaskIDs  []int64 `json:"task_ids"`
	AssetIDs []int64 `json:"asset_ids"`
	// An empty VulnClassInclude accepts everything; non-empty requires the
	// vulnclass to contain one of the keywords. VulnClassExclude drops on any
	// keyword hit (exclusion wins over inclusion). Matching is a
	// case-insensitive substring — safer than regex: a misconfigured regex
	// cannot silently disable a channel.
	VulnClassInclude []string `json:"vulnclass_include"`
	VulnClassExclude []string `json:"vulnclass_exclude"`
	// OnStatusChange decides whether the channel receives finding status-change
	// events (only meaningful in realtime mode).
	OnStatusChange bool `json:"on_status_change"`
}

// ParseFilter parses a channel filter config.
//
// **Never returns an error.** This is a deliberate design choice: when the
// filter config is malformed it always degrades to the zero-value Filter
// (= no filtering = everything matches), because for a finding notification
// system **one extra push is far better than silently missing a high-severity
// one**. Turning a parse failure into "no pushes" would hand the user a channel
// that looks configured but pushes nothing — the worst possible failure mode.
func ParseFilter(raw []byte) Filter {
	var f Filter
	if len(raw) == 0 {
		return f
	}
	// On parse failure f stays zero-valued, i.e. no filtering.
	_ = json.Unmarshal(raw, &f)
	return f
}

// ValidMinSeverity reports whether s is a valid severity threshold (empty
// string means no threshold).
func ValidMinSeverity(s string) bool {
	if s == "" {
		return true
	}
	_, ok := severityRank[s]
	return ok
}

// Validate checks the **value-constrained** fields of the filter config; called
// when saving a channel.
//
// Why it must be caught at write time: Match judges an unknown threshold as
// `rank >= 0`, always true — meaning a one-character typo in min_severity
// ("hgih") makes the filter **silently fail** into "push everything". That is
// consistent with this package's "rather over-push than under-push" trade-off
// (nothing gets missed), but the consequence is a user who thinks they are
// doing tiered pushes while every finding floods the group, with no hint the
// config is wrong. This kind of "silent degradation" is exactly what should be
// stopped at the entrance.
//
// Note Validate is only for the **write** path. The read path keeps
// ParseFilter's lenient semantics, so bad values already present in historical
// data cannot make a channel unreadable.
func (f Filter) Validate() error {
	if !ValidMinSeverity(f.MinSeverity) {
		return fmt.Errorf("invalid min severity: %q; choose one of low / medium / high / critical, or leave it empty for no threshold", f.MinSeverity)
	}
	return nil
}

// Match decides whether an event should be delivered to the channel carrying
// this filter.
//
// **Never returns an error**, for the same reason as ParseFilter: any internal
// anomaly is treated as a match. Evaluation order: event kind → severity
// threshold → task/asset scope → vulnclass keywords.
func Match(f Filter, s Snapshot) bool {
	// Status-change events reach only channels that opt in. Off by default,
	// because most users expect "push" to mean "new finding found", not a
	// running log of every status transition.
	if s.Kind == EventFindingStatusChanged && !f.OnStatusChange {
		return false
	}
	if !AtLeast(s.Severity, f.MinSeverity) {
		return false
	}
	if len(f.TaskIDs) > 0 && !slices.Contains(f.TaskIDs, s.TaskID) {
		return false
	}
	if len(f.AssetIDs) > 0 && !intersectsInt(f.AssetIDs, s.AssetIDs) {
		return false
	}
	// Exclusion wins: a hit on any exclude keyword drops the event, even if it
	// also hit the include list.
	if len(f.VulnClassExclude) > 0 && containsAnyFold(s.VulnClass, f.VulnClassExclude) {
		return false
	}
	if len(f.VulnClassInclude) > 0 && !containsAnyFold(s.VulnClass, f.VulnClassInclude) {
		return false
	}
	return true
}

func intersectsInt(a, b []int64) bool {
	// A linear scan suffices for small sets; both sides are on the order of
	// "a few dozen hand-picked IDs", so building a map costs more than it pays.
	for _, v := range b {
		if slices.Contains(a, v) {
			return true
		}
	}
	return false
}

// containsAnyFold reports whether s contains any of the keywords
// (case-insensitive).
func containsAnyFold(s string, keywords []string) bool {
	lower := strings.ToLower(s)
	for _, kw := range keywords {
		kw = strings.ToLower(strings.TrimSpace(kw))
		if kw != "" && strings.Contains(lower, kw) {
			return true
		}
	}
	return false
}
