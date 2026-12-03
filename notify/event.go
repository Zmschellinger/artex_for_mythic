package notify

// Snapshot is the contract for the notification_events.snapshot JSONB column.
// The writer is the db layer's finding-persistence transaction; the readers are
// the server layer's delivery engine and filter matching. The definition lives
// in this package because it is the "notification domain" payload: db only
// serializes it and does not understand the fields.
//
// Why finding fields are stored redundantly instead of re-queried at render
// time: findings get renamed, re-leveled, and re-statused afterwards, while the
// pushed content should reflect the conclusion **at the time of the event** —
// a re-query would produce the dangerous misdirection of "later downgraded to
// low". Fan-out and rendering also avoid JOINing the findings/tasks/assets
// tables.
type Snapshot struct {
	// Event kind: finding_created / finding_status_changed
	Kind      string  `json:"kind"`
	FindingID int64   `json:"finding_id"`
	TaskID    int64   `json:"task_id"`
	VulnClass string  `json:"vulnclass"`
	Name      string  `json:"name"`
	Severity  string  `json:"severity"`
	Summary   string  `json:"summary"`
	AssetIDs  []int64 `json:"asset_ids"`
	// Non-empty only when kind=finding_status_changed.
	FromStatus string `json:"from_status,omitempty"`
	ToStatus   string `json:"to_status,omitempty"`
}

// Item is one finding to be pushed, for channels to render.
type Item struct {
	FindingID int64
	Name      string
	VulnClass string
	Severity  string
	Summary   string
	// Assets holds the resolved asset display names (e.g. domain/IP). Filled
	// in by the server layer — this package does not touch the database and
	// cannot fetch the names itself.
	Assets []string
	// DetailURL is the link back to the finding detail; empty means
	// public_base_url is unset and rendering omits it.
	DetailURL string
	// Status-change events only; when both are non-empty they render as a
	// "pending → fixed" transition.
	FromStatus string
	ToStatus   string
}

// IsStatusChange reports whether this item is a status-change event.
func (i Item) IsStatusChange() bool { return i.FromStatus != "" || i.ToStatus != "" }

// Title returns the item's display title: the human-assigned name first,
// falling back to the vulnclass, and a placeholder when both are empty — an
// empty title is never emitted.
func (i Item) Title() string {
	if i.Name != "" {
		return i.Name
	}
	if i.VulnClass != "" {
		return i.VulnClass
	}
	return "(Unnamed finding)"
}

// Message is the complete content of one channel send.
type Message struct {
	// Length 1 for a single push; the whole batch for a digest push.
	// An empty slice is invalid; the caller must guarantee at least one item.
	Items []Item
	// When Batch=true the message renders as a digest (different title, plus
	// the time window and count).
	Batch bool
	// WindowMinutes is the digest period in minutes; only used for the
	// "last N minutes" wording when Batch=true. It is deliberately passed in
	// explicitly from config rather than computed with time.Since at render
	// time: deterministic rendering is testable rendering.
	WindowMinutes int
	// HomeURL is the platform dashboard address (the global public_base_url);
	// when empty no dashboard link is included.
	HomeURL string
}
