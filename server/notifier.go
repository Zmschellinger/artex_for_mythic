package server

import (
	"context"
	"encoding/json"
	"fmt"
	"log"
	"sync"
	"time"

	"github.com/Autumn-27/artex/db"
	"github.com/Autumn-27/artex/notify"
)

// Global settings keys (stored in the settings key-value table; no new table needed).
const (
	// settingNotifyEnabled is the master switch for push delivery. On by default:
	// it exists as a one-click kill switch for maintenance windows, not as the
	// feature's enable condition -- the real enable condition is "is any channel
	// configured".
	settingNotifyEnabled = "notify_enabled"
	// settingNotifyPublicBaseURL is the externally reachable base address used to
	// build finding-detail backlinks (e.g. https://artex.example.com). When empty,
	// messages carry no backlink button. The project had no reusable
	// external-address setting, so this adds one.
	settingNotifyPublicBaseURL = "notify_public_base_url"
	// settingNotifyDigestMinutes is the digest-mode interval (minutes).
	settingNotifyDigestMinutes = "notify_digest_interval_min"
)

const (
	// notifyTick is the delivery engine's polling interval. 3 seconds caps the
	// engine's real-time responsiveness and is the dominant source of latency
	// between "finding stored" and "message arrives in IM".
	notifyTick = 3 * time.Second
	// When notifyBackgroundDisabledEnv is set, the server does not start the
	// background delivery loop (newNotifier(s).Run). Integration tests call
	// stepRealtime / stepDigest directly to verify dispatch results
	// deterministically; a 3-second background loop processing the same channel
	// concurrently would make the tallies timing-dependent. Test-only switch; when
	// unset the server starts as usual (production behaviour unchanged).
	notifyBackgroundDisabledEnv = "ARTEX_NOTIFY_BACKGROUND_DISABLED"
	// notifyLease is the lease duration granted when claiming deliveries. It must
	// be significantly longer than the worst-case single delivery (the notify
	// package's HTTP client timeout of 15 seconds), otherwise the same row can be
	// delivered by two dispatchers at once.
	notifyLease = 3 * time.Minute
	// notifyFanOutPerTick caps how many events each tick fans out, so that first
	// enabling a channel doesn't expand the entire historical backlog into
	// delivery tasks in one go.
	notifyFanOutPerTick = 200
	// notifyDefaultDigestMinutes is the default digest interval.
	notifyDefaultDigestMinutes = 30
	// notifyUnlimitedBurstPerTick caps deliveries per tick when a channel has no
	// rate limit. It exists to keep "one channel configured as unlimited + a scan
	// producing a thousand findings" from dragging a single tick into a long
	// block.
	notifyUnlimitedBurstPerTick = 50
	// notifyMaxSendsPerChannelPerTick caps how many deliveries one channel sends
	// per tick.
	//
	// The cap is derived from the **lease duration**: claiming stamps rows with a
	// lease (notifyLease = 3 minutes). If one tick serially delivers so many that
	// the worst case exceeds the lease, the tail entries' leases expire before
	// they are sent. Within a single process this is moot (Run is one goroutine,
	// ticks never reenter), but **with two processes on the same database** the
	// peer re-claims rows whose leases expired and re-sends them, double-increments
	// attempts, and marks rows failed while the original process is still
	// delivering them.
	//
	// Sizing: a 3-minute lease / 30-second per-send timeout = 6 would use the lease
	// **exactly** with zero headroom, which is not acceptable; 5 keeps the worst
	// case at 150 seconds with 30 seconds of headroom. TestNotifyTickBudgetFitsWithinLease
	// pins this relationship -- changing notifyLease, notifySendTimeout, or this
	// value fails that assertion.
	notifyMaxSendsPerChannelPerTick = 5
	// notifySendTimeout is the per-delivery timeout. It also determines the value
	// of the constant above; the two multiplied must not exceed notifyLease -- see
	// TestNotifyTickBudgetFitsWithinLease.
	notifySendTimeout = 30 * time.Second
)

// notifyBackoff is the retry backoff sequence, indexed by attempts already made.
// 3 chances (including the first try) pairs with db.MaxNotifyAttempts; the two
// must change together.
var notifyBackoff = []time.Duration{
	time.Second,
	5 * time.Second,
	30 * time.Second,
}

// Delivery failure / deferral reasons. Stored in notification_deliveries.last_error
// and shown verbatim on the notification page's delivery-history table
// (delivery history, delivery-list.tsx) via the delivery-history response in
// notify_api.go. They are therefore user-facing.
const (
	errDeliveryChannelKindUnregistered = "Unregistered channel type: %q"
	errDeliverySnapshotUnrenderable    = "Could not parse the event snapshot, so this vulnerability could not be turned into a message"
	errDeliveryChannelLengthCapped     = "This message reached the channel length limit, so only the first %d were sent and the rest are deferred to the next batch"
	errDeliveryNoDeliveredCount        = "The channel did not report the number of messages sent (delivered=%d)"
	errDeliveryRetryExhausted          = "Still failed after %d retries: %s"
	errDeliverySnapshotEmpty           = "The event snapshot for delivery item #%d is empty"
	errDeliverySnapshotParse           = "Failed to parse the event snapshot of delivery item #%d: %w"
	errDeliveryBatchAllUnparseable     = "Failed to parse all %d deliveries in the summary batch"
)

// Notifier is the delivery engine for finding push notifications.
//
// It runs alongside the Scheduler as its own goroutine (see server.New). It
// deliberately does not reuse the Scheduler's tick: push delivery's real-time
// requirement (3 seconds) differs from the triggers' business cadence, and their
// failures must not drag each other down -- a stuck push pipeline must not affect
// agent triggers.
type Notifier struct {
	s  *Server
	pg *db.DB

	// mu guards buckets. Channel counts are small and contention low, so a single
	// mutex is enough; finer-grained structure isn't worth it.
	mu      sync.Mutex
	buckets map[int64]*notifyBucket
}

// notifyBucket is the token bucket for one channel.
//
// A token bucket instead of a "count per minute, then reset" sliding window,
// because the latter has terrible edge effects: sending 20 messages at the end of
// one window and 20 more the instant the next starts is 40 messages in one second
// to the platform and gets rate-limited; a token bucket refills at a constant
// rate and inherently avoids such bursts.
type notifyBucket struct {
	tokens   float64
	lastFill time.Time
}

func newNotifier(s *Server) *Notifier {
	return &Notifier{s: s, pg: s.m.pg, buckets: map[int64]*notifyBucket{}}
}

// Run loops until ctx is done. Started once by server.New.
func (n *Notifier) Run(ctx context.Context) {
	if n.pg == nil {
		return
	}
	t := time.NewTicker(notifyTick)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			n.step(ctx)
		}
	}
}

// step runs one round: dispatch new events first, then deliver what is due.
//
// Any failure only logs and never breaks the loop -- a notification-system fault
// must never escalate into a process-level problem. Each tick is independent and
// the next round retries naturally.
func (n *Notifier) step(ctx context.Context) {
	if !n.enabled() {
		return
	}
	if _, _, err := n.pg.FanOutPendingEvents(ctx, notifyFanOutPerTick); err != nil {
		log.Printf("[notify] failed to dispatch events: %v", err)
		return
	}
	channels, err := n.pg.ListNotificationChannels(ctx)
	if err != nil {
		log.Printf("[notify] failed to read channels: %v", err)
		return
	}
	baseURL := n.publicBaseURL()
	for _, ch := range channels {
		if !ch.IsEnabled() {
			continue
		}
		// The token bucket counts **messages** (equivalently HTTP requests), not
		// findings. In realtime mode the two coincide (one finding, one message);
		// in digest mode a whole batch of findings becomes one message and consumes
		// a single token.
		//
		// Both modes consult the token bucket first, then claim against the
		// allowance -- the order must not flip, or deliveries blocked by rate
		// limiting would already have burned a retry.
		now := time.Now()
		if ch.Mode == db.NotifyModeDigest {
			tokens, claimLimit := digestTickPlan()
			if n.takeTokens(ch.ID, ch.RatePerMin, tokens, now) <= 0 {
				continue
			}
			n.stepDigest(ctx, ch, claimLimit, baseURL)
			continue
		}
		allow := n.takeTokens(ch.ID, ch.RatePerMin, notifyMaxSendsPerChannelPerTick, now)
		if allow <= 0 {
			continue
		}
		n.stepRealtime(ctx, ch, allow, baseURL)
	}
}

// digestTickPlan returns the digest channel's token consumption and batch-size
// cap for this tick.
//
// The two returns are **two different quantities** -- the reason this is its own
// function:
//
//   - tokens is a message count. A batch of findings becomes one message and one
//     HTTP request, so it is always 1. rate_per_min therefore still applies to
//     digest (at most that many digest messages per minute).
//   - claimLimit is how many findings fit in this batch. It is bounded only by the
//     in-memory cap and is unrelated to the request budget.
//
// It once passed the per-tick send budget (notifyMaxSendsPerChannelPerTick,
// derived from the lease) straight through as the batch size so rate_per_min
// would apply to digest. The result: a rate_per_min=20 channel only gains 1 token
// per 3-second tick, so each digest message carried exactly 1 finding -- digest
// degenerated into "realtime push with digest wording", readers got a string of
// "1 new finding in the last 30 minutes", and db.MaxDigestBatchSize was never
// reached.
//
// That symptom is hard to catch in end-to-end tests (existing cases hand
// stepDigest a large enough limit manually, bypassing the budget math in step),
// so the decision is kept here and pinned directly by
// TestDigestTickPlanDecouplesBatchSizeFromSendBudget.
func digestTickPlan() (tokens, claimLimit int) {
	return 1, db.MaxDigestBatchSize
}

// stepRealtime claims and delivers a channel's realtime backlog: one finding per
// message.
func (n *Notifier) stepRealtime(ctx context.Context, ch *db.NotificationChannel, allow int, baseURL string) {
	deliveries, err := n.pg.ClaimRealtimeDeliveries(ctx, ch.ID, allow, notifyLease)
	if err != nil {
		log.Printf("[notify] failed to claim realtime deliveries channel=%d: %v", ch.ID, err)
		return
	}
	if len(deliveries) == 0 {
		return
	}
	channel, cfg, ok := n.adapt(ch)
	if !ok {
		_ = n.pg.FailDeliveries(ctx, deliveryIDs(deliveries), fmt.Sprintf(trMsg(errDeliveryChannelKindUnregistered), ch.Kind))
		return
	}
	for _, dl := range deliveries {
		msg, err := n.renderSingle(ctx, dl, baseURL)
		if err != nil {
			// Render failures are local data problems; retrying won't help.
			_ = n.pg.FailDeliveries(ctx, []int64{dl.ID}, err.Error())
			continue
		}
		n.send(ctx, channel, cfg, msg, []*db.NotificationDelivery{dl})
	}
}

// stepDigest, once a batch is due, aggregates a channel's pending deliveries into
// one message and sends it.
func (n *Notifier) stepDigest(ctx context.Context, ch *db.NotificationChannel, allow int, baseURL string) {
	window := n.digestInterval()
	due, err := n.pg.DigestBatchDue(ctx, ch.ID, window)
	if err != nil {
		log.Printf("[notify] failed to evaluate digest batch channel=%d: %v", ch.ID, err)
		return
	}
	if !due {
		return
	}
	deliveries, err := n.pg.ClaimDigestBatch(ctx, ch.ID, allow, notifyLease)
	if err != nil {
		log.Printf("[notify] failed to claim digest batch channel=%d: %v", ch.ID, err)
		return
	}
	if len(deliveries) == 0 {
		return
	}
	channel, cfg, ok := n.adapt(ch)
	if !ok {
		_ = n.pg.FailDeliveries(ctx, deliveryIDs(deliveries), fmt.Sprintf(trMsg(errDeliveryChannelKindUnregistered), ch.Kind))
		return
	}
	msg, included, err := n.renderBatch(ctx, deliveries, baseURL, int(window.Minutes()))
	if err != nil {
		_ = n.pg.FailDeliveries(ctx, deliveryIDs(deliveries), err.Error())
		return
	}
	// Deliveries whose snapshots were broken and never made it into the message
	// must be explicitly failed. Otherwise they stay outside included -- in neither
	// the message nor the failure list -- and on a successful send the later batch
	// marking misses their state; they sit in sending forever and get re-claimed
	// each time the lease expires.
	if skipped := excludeDeliveries(deliveries, included); len(skipped) > 0 {
		reason := errDeliverySnapshotUnrenderable
		if fErr := n.pg.FailDeliveries(ctx, deliveryIDs(skipped), reason); fErr != nil {
			log.Printf("[notify] failed to mark deliveries with bad snapshots channel=%s ids=%v: %v", ch.Kind, deliveryIDs(skipped), fErr)
		}
		log.Printf("[notify] skipped %d deliveries with unparsable snapshots channel=%d", len(skipped), ch.ID)
	}
	// Only the ones that made it into the message go to send: included[i]
	// corresponds strictly to msg.Items[i], and send relies on that pairing to
	// land "the channel fit the first K" on the right delivery rows.
	n.send(ctx, channel, cfg, msg, included)
}

// send delivers and advances states from the result.
//
// All deliveries in one batch (dozens under digest mode) share one send outcome:
// delivered, or the whole batch retries. No per-item retry -- the digest message
// is one message, and re-sending part of it would corrupt batch semantics.
//
// The one exception is **segmentation forced by the channel length cap**: when
// the channel reports it only fit the first K, entry K+1 onward must wait for the
// next batch instead of being marked sent along with the rest. Otherwise the
// truncated findings are in neither the message nor the failure list -- gone
// without a trace.
func (n *Notifier) send(ctx context.Context, channel notify.Channel, cfg map[string]any, msg notify.Message, deliveries []*db.NotificationDelivery) {
	// One send gets a timeout so a stuck channel can't drag out the rest of this
	// tick's channels.
	sendCtx, cancel := context.WithTimeout(ctx, notifySendTimeout)
	defer cancel()
	delivered, err := channel.Send(sendCtx, cfg, msg)
	if err == nil && delivered > 0 {
		if delivered > len(deliveries) {
			// The channel can't report more than were sent; if it happens the
			// render layer miscounted. Treat all as delivered and log, rather
			// than corrupting the records.
			log.Printf("[notify] channel reported %d delivered, more than the %d sent channel=%s; treating all as delivered",
				delivered, len(deliveries), channel.Kind())
			delivered = len(deliveries)
		}
		sent, rest := deliveries[:delivered], deliveries[delivered:]
		if err := n.pg.MarkDeliveriesSent(ctx, deliveryIDs(sent)); err != nil {
			log.Printf("[notify] failed to mark as delivered channel=%s ids=%v: %v", channel.Kind(), deliveryIDs(sent), err)
		}
		if len(rest) > 0 {
			// This message hit the channel length cap: requeue the rest
			// immediately for the next tick to continue.
			// DeferDeliveries rather than RescheduleDeliveries -- this is not a
			// failure and must not consume retry budget (the claim already
			// optimistically +1'd; it gets subtracted back there).
			if err := n.pg.DeferDeliveries(ctx, deliveryIDs(rest),
				fmt.Sprintf(trMsg(errDeliveryChannelLengthCapped), delivered)); err != nil {
				log.Printf("[notify] failed to queue remaining segments channel=%s ids=%v: %v", channel.Kind(), deliveryIDs(rest), err)
			}
		}
		return
	}
	if err == nil {
		// The channel reported neither an error nor a delivered count. Treat as
		// failure (backoff path) so the delivery can't be re-claimed forever
		// without ever being marked.
		err = fmt.Errorf(trMsg(errDeliveryNoDeliveredCount), delivered)
	}

	// Failure handling is decided **per row**, not from the batch's max attempts.
	//
	// It once was `if maxAttempts(deliveries) >= MaxNotifyAttempts` condemning the
	// whole batch, but rows in a batch have different attempt counts: an old
	// delivery already retried twice (attempts=2) would drag brand-new deliveries
	// (attempts=1) in the same batch into failed -- fresh findings lost for good
	// with zero retries used, the exact opposite of the intent "don't let old rows
	// sink new ones".
	permanent := notify.IsPermanent(err)
	var failIDs, exhaustedIDs []int64
	byDelay := map[time.Duration][]int64{}
	for _, dl := range deliveries {
		switch {
		case permanent:
			failIDs = append(failIDs, dl.ID)
		case dl.Attempts >= db.MaxNotifyAttempts:
			exhaustedIDs = append(exhaustedIDs, dl.ID)
		default:
			delay := notifyBackoff[min(dl.Attempts, len(notifyBackoff)-1)]
			byDelay[delay] = append(byDelay[delay], dl.ID)
		}
	}

	if len(failIDs) > 0 {
		if fErr := n.pg.FailDeliveries(ctx, failIDs, err.Error()); fErr != nil {
			log.Printf("[notify] failed to mark failure state channel=%s ids=%v: %v", channel.Kind(), failIDs, fErr)
		}
	}
	if len(exhaustedIDs) > 0 {
		reason := fmt.Sprintf(trMsg(errDeliveryRetryExhausted), db.MaxNotifyAttempts, err)
		if fErr := n.pg.FailDeliveries(ctx, exhaustedIDs, reason); fErr != nil {
			log.Printf("[notify] failed to mark failure state channel=%s ids=%v: %v", channel.Kind(), exhaustedIDs, fErr)
		}
	}
	// Requeue grouped by delay: only 3 backoff tiers, so the group count is
	// naturally tiny -- no need for one UPDATE per row (that would turn a
	// 500-row batch into 500 round trips).
	for delay, group := range byDelay {
		if rErr := n.pg.RescheduleDeliveries(ctx, group, delay, err.Error()); rErr != nil {
			log.Printf("[notify] failed to requeue deliveries channel=%s ids=%v: %v", channel.Kind(), group, rErr)
		}
	}
	if len(failIDs)+len(exhaustedIDs) > 0 {
		log.Printf("[notify] delivery failed channel=%d kind=%s permanent=%d retries_exhausted=%d pending_retry=%d: %s",
			deliveries[0].ChannelID, channel.Kind(), len(failIDs), len(exhaustedIDs), len(byDelay), err)
	}
}

// excludeDeliveries returns the entries of all not present in keep (compared by
// pointer identity). Used to find the deliveries that "didn't make it into the
// message" -- they must be disposed of explicitly, not left in a grey zone.
func excludeDeliveries(all, keep []*db.NotificationDelivery) []*db.NotificationDelivery {
	inKeep := make(map[*db.NotificationDelivery]bool, len(keep))
	for _, dl := range keep {
		inKeep[dl] = true
	}
	var out []*db.NotificationDelivery
	for _, dl := range all {
		if !inKeep[dl] {
			out = append(out, dl)
		}
	}
	return out
}

// adapt picks the channel implementation and parses its config.
// ok=false means the kind is unregistered; the delivery should fail outright
// rather than retry forever.
func (n *Notifier) adapt(ch *db.NotificationChannel) (notify.Channel, map[string]any, bool) {
	channel, ok := notify.Get(ch.Kind)
	if !ok {
		return nil, nil, false
	}
	var cfg map[string]any
	if len(ch.Config) > 0 {
		// On config parse failure hand back an empty map: the channel's own
		// Validate will report "which field is missing", an error that guides the
		// user far better than a JSON parse error.
		_ = json.Unmarshal(ch.Config, &cfg)
	}
	if cfg == nil {
		cfg = map[string]any{}
	}
	return channel, cfg, true
}

// renderSingle renders a single-finding message.
func (n *Notifier) renderSingle(ctx context.Context, dl *db.NotificationDelivery, baseURL string) (notify.Message, error) {
	snap, err := parseSnapshot(dl)
	if err != nil {
		return notify.Message{}, err
	}
	item, err := n.itemFor(ctx, snap, baseURL)
	if err != nil {
		return notify.Message{}, err
	}
	return notify.Message{Items: []notify.Item{item}, HomeURL: baseURL}, nil
}

// renderBatch renders the digest message. Snapshots are parsed one by one -- one
// bad entry skips only itself instead of sinking the whole batch.
//
// The returns included and msg.Items correspond **strictly one-to-one** (i-th
// delivery <-> i-th item). That pairing is a hard requirement: the caller marks
// the first K deliveries sent when "the channel fit the first K". If a bad
// snapshot were skipped here without dropping the skipped delivery from included,
// the indices would shift -- a bad entry that should fail would be marked
// delivered while good entries get misjudged as undelivered. The broken ones are
// explicitly marked failed by the caller; see stepDigest.
func (n *Notifier) renderBatch(ctx context.Context, deliveries []*db.NotificationDelivery, baseURL string, windowMinutes int) (notify.Message, []*db.NotificationDelivery, error) {
	items := make([]notify.Item, 0, len(deliveries))
	included := make([]*db.NotificationDelivery, 0, len(deliveries))
	for _, dl := range deliveries {
		snap, err := parseSnapshot(dl)
		if err != nil {
			// A bad snapshot enters neither the message nor included -- its
			// disposal belongs to the caller (explicitly marked failed, not
			// smuggled through as "delivered").
			log.Printf("[notify] skipped unparsable snapshot in digest batch delivery=%d: %v", dl.ID, err)
			continue
		}
		item, err := n.itemFor(ctx, snap, baseURL)
		if err != nil {
			return notify.Message{}, nil, err
		}
		items = append(items, item)
		included = append(included, dl)
	}
	if len(items) == 0 {
		return notify.Message{}, nil, fmt.Errorf(trMsg(errDeliveryBatchAllUnparseable), len(deliveries))
	}
	return notify.Message{
		Items:         items,
		Batch:         true,
		WindowMinutes: windowMinutes,
		HomeURL:       baseURL,
	}, included, nil
}

// itemFor renders an event snapshot into a push item, also resolving asset names
// and the detail backlink.
func (n *Notifier) itemFor(ctx context.Context, snap notify.Snapshot, baseURL string) (notify.Item, error) {
	assets, err := n.pg.NotificationAssetNames(ctx, snap.AssetIDs)
	if err != nil {
		// Asset-name resolution failure must not block the push: a missing name is
		// far lighter than a missing notification -- the message just loses one
		// asset line.
		log.Printf("[notify] failed to resolve asset name finding=%d: %v", snap.FindingID, err)
	}
	item := notify.Item{
		FindingID:  snap.FindingID,
		Name:       snap.Name,
		VulnClass:  snap.VulnClass,
		Severity:   snap.Severity,
		Summary:    snap.Summary,
		Assets:     assets,
		FromStatus: snap.FromStatus,
		ToStatus:   snap.ToStatus,
	}
	if baseURL != "" {
		// Detail-page route: web/src/app/(main)/function/findings/detail/page.tsx,
		// which reads the finding id from the query parameter id.
		item.DetailURL = fmt.Sprintf("%s/function/findings/detail?id=%d", baseURL, snap.FindingID)
	}
	return item, nil
}

// takeTokens removes **at most want** tokens from the channel's bucket and
// returns how many it actually took.
//
// One token = one message (one HTTP request). Realtime mode passes exactly how
// many it wants; digest mode sends one message for the whole batch and passes 1.
//
// Bucket capacity is the channel's per-minute cap, refilled at a constant rate.
// ratePerMin<=0 means unlimited: return a finite but generous value so a single
// tick can't be dragged into an unbounded backlog.
//
// The want cap is necessary: without it the only option is draining the bucket
// entirely, but the caller has its own per-tick cap -- surplus tokens are both
// unused and vanish before the next refill, so accumulated burst capacity is
// never reachable, and even "nothing pending this tick" would still get charged.
func (n *Notifier) takeTokens(channelID int64, ratePerMin, want int, now time.Time) int {
	if want <= 0 {
		return 0
	}
	if ratePerMin <= 0 {
		return min(want, notifyUnlimitedBurstPerTick)
	}
	n.mu.Lock()
	defer n.mu.Unlock()
	b := n.buckets[channelID]
	if b == nil {
		b = &notifyBucket{tokens: float64(ratePerMin), lastFill: now}
		n.buckets[channelID] = b
	}
	// Refill by real elapsed time at ratePerMin/60 per second.
	if elapsed := now.Sub(b.lastFill).Seconds(); elapsed > 0 {
		b.tokens = minF(float64(ratePerMin), b.tokens+elapsed*float64(ratePerMin)/60)
		b.lastFill = now
	}
	// Add a tiny epsilon before truncating: tokens are float-accumulated, and
	// refilling in two steps can turn 0.5 + 0.5 into 0.9999999999, which int()
	// would truncate to 0 -- a mathematically full bucket yielding no tokens.
	// 1e-9 is far smaller than one token, so a genuine deficit never slips
	// through.
	take := min(int(b.tokens+1e-9), want)
	if take <= 0 {
		return 0
	}
	b.tokens -= float64(take)
	return take
}

// enabled reads the master switch.
func (n *Notifier) enabled() bool {
	return n.pg.GetBool(settingNotifyEnabled, true)
}

// publicBaseURL returns the external address for backlinks, trailing slash
// trimmed.
func (n *Notifier) publicBaseURL() string {
	v, ok, err := n.pg.GetSetting(settingNotifyPublicBaseURL)
	if err != nil || !ok {
		return ""
	}
	return trimTrailingSlash(v)
}

// digestInterval returns the digest interval, falling back to the default when
// invalid or unset.
func (n *Notifier) digestInterval() time.Duration {
	v, ok, err := n.pg.GetSetting(settingNotifyDigestMinutes)
	if err != nil || !ok {
		return time.Duration(notifyDefaultDigestMinutes) * time.Minute
	}
	m := 0
	if _, err := fmt.Sscanf(v, "%d", &m); err != nil || m <= 0 {
		return time.Duration(notifyDefaultDigestMinutes) * time.Minute
	}
	return time.Duration(m) * time.Minute
}

// parseSnapshot parses the snapshot of the event behind a delivery.
func parseSnapshot(dl *db.NotificationDelivery) (notify.Snapshot, error) {
	var snap notify.Snapshot
	if len(dl.Snapshot) == 0 {
		return snap, fmt.Errorf(trMsg(errDeliverySnapshotEmpty), dl.ID)
	}
	if err := json.Unmarshal(dl.Snapshot, &snap); err != nil {
		return snap, fmt.Errorf(trMsg(errDeliverySnapshotParse), dl.ID, err)
	}
	if snap.Kind == "" {
		// The event row is authoritative for the event kind; the copy in the
		// snapshot may have been written by an older version.
		snap.Kind = dl.EventKind
	}
	return snap, nil
}

func deliveryIDs(deliveries []*db.NotificationDelivery) []int64 {
	out := make([]int64, 0, len(deliveries))
	for _, dl := range deliveries {
		out = append(out, dl.ID)
	}
	return out
}

func trimTrailingSlash(s string) string {
	for len(s) > 0 && s[len(s)-1] == '/' {
		s = s[:len(s)-1]
	}
	return s
}

func minF(a, b float64) float64 {
	if a < b {
		return a
	}
	return b
}
