package server

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net/http"
	"runtime"
	"sync"
	"time"

	"github.com/Autumn-27/artex/selfupdate"
)

// HTTP face of the page's one-click update. The real download/verify/swap logic
// lives in the selfupdate package; this file only handles the auth boundary,
// concurrency mutual exclusion, progress broadcast, and telling main "time to exit".
//
// The restart is not performed by this process: once the new version is staged,
// the process exits with selfupdate.ExitRestart and the supervisor script
// (start.sh / start.bat; ENTRYPOINT under Docker) brings it back up.

// User-facing update messages (SSE progress messages, check reasons, error
// responses). The frontend (update-card in system/settings) renders
// progress.message, reason and writeErr bodies verbatim.
const (
	updateMsgPreparing          = "Preparing…"
	updateMsgFailed             = "Update failed"
	updateMsgStaged             = "A new version is ready. Restarting…"
	updateErrNotReleaseFmt      = "The current version %q is not an official release, so one-click update is unavailable"
	updateErrAlreadyLatestFmt   = "Already on the latest version (%s)"
	updateErrInProgress         = "An update is already in progress"
	updateErrRollbackInProgress = "Cannot roll back because an update is in progress"
)

// restartCh closes once an upgrade is staged or a rollback completes; main exits
// with ExitRestart upon receiving it.
var (
	restartOnce sync.Once
	restartCh   = make(chan struct{})
)

// RestartRequested returns a channel that closes when the server asks to exit and
// be re-launched by the supervisor.
func RestartRequested() <-chan struct{} { return restartCh }

func requestRestart() { restartOnce.Do(func() { close(restartCh) }) }

// bootState is selfupdate.Bootstrap's verdict at this startup (upgrade succeeded /
// just rolled back / staged artifact discarded), injected by main so
// /api/update/check can tell the frontend truthfully how the last upgrade ended.
var (
	bootStateMu sync.Mutex
	bootState   selfupdate.State
)

// SetBootUpdateState is called once by main at startup.
func SetBootUpdateState(st selfupdate.State) {
	bootStateMu.Lock()
	defer bootStateMu.Unlock()
	bootState = st
}

func bootUpdateState() selfupdate.State {
	bootStateMu.Lock()
	defer bootStateMu.Unlock()
	return bootState
}

// releaseCache caches the latest-release query against GitHub.
//
// The top bar's "new version available" hint queries on every full page load, and
// the unauthenticated GitHub API allows 60 requests per IP per hour — without a
// cache, opening a few tabs or refreshing a few times burns the quota, and the
// real update check then fails. The explicit "check for updates" button can pass
// force to bypass the cache.
type releaseCache struct {
	mu  sync.Mutex
	rel *selfupdate.Release
	err error
	at  time.Time
	// fetch is the data-fetch function, an injection point kept for tests; nil
	// means the real GitHub query.
	fetch func(context.Context, *http.Client) (*selfupdate.Release, error)
}

const (
	releaseTTL = 30 * time.Minute
	// Failure results are also cached briefly; otherwise every page load would sit
	// through a timeout while GitHub is unreachable. The TTL is short so it
	// self-heals quickly once the network recovers.
	releaseErrTTL = 2 * time.Minute
	// Timeout for the query. NewClient's 30-minute timeout exists for full-package
	// downloads; a version check must not wait that long.
	releaseTimeout = 20 * time.Second
)

var relCache = &releaseCache{}

// get returns the latest Release, serving from cache without touching the network
// on a hit.
//
// The lock is held for the whole fetch: concurrent requests queue and share one
// query's result instead of each hitting GitHub (right after page load, several
// tabs querying at once is exactly when rate limiting is most easily triggered).
func (c *releaseCache) get(ctx context.Context, client *http.Client, force bool) (*selfupdate.Release, error) {
	c.mu.Lock()
	defer c.mu.Unlock()

	if !force {
		ttl := releaseTTL
		if c.err != nil {
			ttl = releaseErrTTL
		}
		if !c.at.IsZero() && time.Since(c.at) < ttl {
			return c.rel, c.err
		}
	}

	fetch := c.fetch
	if fetch == nil {
		fetch = selfupdate.FetchLatest
	}
	ctx, cancel := context.WithTimeout(ctx, releaseTimeout)
	defer cancel()
	rel, err := fetch(ctx, client)
	// A cancelled request (user closed the tab) does not mean GitHub is broken —
	// don't write it into the cache, or the next visitor gets a baffling
	// "context canceled" error.
	if err != nil && ctx.Err() != nil && errors.Is(ctx.Err(), context.Canceled) {
		return c.rel, err
	}
	c.rel, c.err, c.at = rel, err, time.Now()
	return rel, err
}

// updateProgress is a single progress event pushed to the frontend.
type updateProgress struct {
	Phase   selfupdate.Phase `json:"phase"`
	Percent int              `json:"percent"` // meaningful only during the download phase; -1 otherwise
	Message string           `json:"message"`
	Version string           `json:"version,omitempty"`
	Error   string           `json:"error,omitempty"`
}

// updateHub holds the progress of one upgrade and broadcasts it to SSE subscribers.
//
// running doubles as the mutex: a second POST /api/update/apply during an upgrade
// gets a straight 409, so two goroutines never write the same artex.new.
type updateHub struct {
	mu      sync.Mutex
	running bool
	cur     updateProgress
	subs    map[chan updateProgress]struct{}
}

var updHub = &updateHub{
	cur:  updateProgress{Phase: selfupdate.PhaseIdle, Percent: -1},
	subs: map[chan updateProgress]struct{}{},
}

// begin claims the upgrade slot; returns false if one is already in progress.
// cached returns the cache's current state without ever touching the network:
// no release yet (nil, nil), the cached release, or the cached error. Used by
// updateCheck for force-less requests so the endpoint cannot auto-egress.
func (c *releaseCache) cached() (*selfupdate.Release, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.rel, c.err
}

func (h *updateHub) begin(version string) bool {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.running {
		return false
	}
	h.running = true
	h.cur = updateProgress{Phase: selfupdate.PhaseDownload, Percent: 0, Message: updateMsgPreparing, Version: version}
	h.fanout(h.cur)
	return true
}

// finish ends an upgrade. err == nil means the new binary staged successfully
// and the process is waiting for restart.
func (h *updateHub) finish(err error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.running = false
	if err != nil {
		h.cur = updateProgress{Phase: selfupdate.PhaseFailed, Percent: -1, Message: updateMsgFailed, Error: err.Error(), Version: h.cur.Version}
	} else {
		h.cur = updateProgress{Phase: selfupdate.PhaseStaged, Percent: 100, Message: updateMsgStaged, Version: h.cur.Version}
	}
	h.fanout(h.cur)
}

func (h *updateHub) publish(ph selfupdate.Phase, pct int, msg string) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.cur = updateProgress{Phase: ph, Percent: pct, Message: msg, Version: h.cur.Version}
	h.fanout(h.cur)
}

// fanout must be called while holding h.mu. Subscriber channels are buffered and
// drop on overflow -- progress is disposable transient state, and a stuck SSE
// connection must never block the upgrade itself.
func (h *updateHub) fanout(p updateProgress) {
	for ch := range h.subs {
		select {
		case ch <- p:
		default:
		}
	}
}

func (h *updateHub) snapshot() (updateProgress, bool) {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.cur, h.running
}

func (h *updateHub) subscribe() (<-chan updateProgress, func()) {
	ch := make(chan updateProgress, 64)
	h.mu.Lock()
	h.subs[ch] = struct{}{}
	h.mu.Unlock()
	var once sync.Once
	return ch, func() {
		once.Do(func() {
			h.mu.Lock()
			delete(h.subs, ch)
			h.mu.Unlock()
			close(ch)
		})
	}
}

// updateCheck serves the latest known official release and compares it with
// the running version. A query only reaches GitHub when the request carries
// force=1 (an explicit user click); otherwise it is cache-only.
//
// The frontend also talks to api.github.com directly (GitHub's CORS is *), but this
// endpoint is authoritative: the download runs on the backend, so an update is only
// possible if the backend can reach GitHub. "Browser connects fine, server cannot"
// is common (server on an intranet, or a proxy configured only in the browser); in
// that case clicking update would inevitably fail, so it is better to report the
// error honestly at the check step.
func (s *Server) updateCheck(w http.ResponseWriter, r *http.Request) {
	current := BuildVersion
	mode := "binary"
	if selfupdate.InDocker() {
		mode = "docker"
	}
	boot := bootUpdateState()
	out := map[string]any{
		"current":     current,
		"mode":        mode,
		"os":          runtime.GOOS,
		"arch":        runtime.GOARCH,
		"has_backup":  selfupdate.HasBackup(),
		"repo":        selfupdate.Repo,
		"boot_notice": boot.Detail,
		"rolled_back": boot.RolledBack,
	}

	// No automatic egress: without force=1 this endpoint serves the cache only
	// and never touches GitHub (the top-bar badge that auto-checked on mount was
	// removed; the settings page's "Check for updates" button sends force=1).
	// Defense in depth: even if a future frontend change reintroduces a
	// page-load check, a cold cache returns no latest instead of fetching.
	force := r.URL.Query().Get("force") != ""
	var rel *selfupdate.Release
	var err error
	if force {
		client := selfupdate.NewClient(s.m.GlobalProxy())
		rel, err = relCache.get(r.Context(), client, true)
	} else {
		rel, err = relCache.cached()
	}
	if err != nil {
		out["error"] = err.Error()
		writeJSON(w, 200, out)
		return
	}
	if rel == nil {
		// Cold cache and no explicit user request: answer without latest.
		writeJSON(w, 200, out)
		return
	}

	latest := rel.TagName
	out["latest"] = latest
	out["notes"] = rel.Body
	out["html_url"] = rel.HTMLURL
	if !rel.PublishedAt.IsZero() {
		out["published_at"] = rel.PublishedAt.Format(time.RFC3339)
	}

	asset := selfupdate.AssetName(latest, runtime.GOOS, runtime.GOARCH)
	out["asset"] = asset
	if a, ok := rel.FindAsset(asset); ok {
		out["asset_available"] = true
		out["size"] = a.Size
	} else {
		out["asset_available"] = false
	}

	cmp, comparable := selfupdate.CompareVersions(current, latest)
	out["comparable"] = comparable
	out["has_update"] = comparable && cmp < 0
	if !comparable {
		// Dev builds (dev / git describe with a suffix) have no comparable version
		// number. Letting them through would just overwrite the locally debugged
		// binary with an official release, so no update is offered.
		out["reason"] = fmt.Sprintf(updateErrNotReleaseFmt, current)
	}
	writeJSON(w, 200, out)
}

// updateApply downloads and stages the new version, then exits so the daemon
// script can restart the process.
//
// It returns 202 immediately and does the work on a background goroutine: a full
// download can take minutes and would be cut off by the reverse proxy's timeout
// if tied to the request. Progress goes through /api/update/stream.
func (s *Server) updateApply(w http.ResponseWriter, r *http.Request) {
	current := BuildVersion

	// Use the cache: guarantees the installed version is exactly the one the user
	// saw and confirmed in the UI.
	client := selfupdate.NewClient(s.m.GlobalProxy())
	rel, err := relCache.get(r.Context(), client, false)
	if err != nil {
		writeErr(w, 502, err.Error())
		return
	}
	cmp, comparable := selfupdate.CompareVersions(current, rel.TagName)
	if !comparable {
		writeErr(w, 400, fmt.Sprintf(updateErrNotReleaseFmt, current))
		return
	}
	if cmp >= 0 {
		writeErr(w, 400, fmt.Sprintf(updateErrAlreadyLatestFmt, current))
		return
	}
	if !updHub.begin(rel.TagName) {
		writeErr(w, 409, updateErrInProgress)
		return
	}

	go func() {
		// Deliberately uses s.ctx, not the request's ctx: the request ends as soon
		// as the HTTP response returns, and a download tied to it would be
		// cancelled immediately.
		err := selfupdate.Stage(s.ctx, client, rel, current, func(ph selfupdate.Phase, pct int, msg string) {
			updHub.publish(ph, pct, msg)
		})
		updHub.finish(err)
		if err != nil {
			log.Printf("[update] update failed: %v", err)
			return
		}
		log.Printf("[update] %s -> %s staged, exiting to complete the swap", current, rel.TagName)
		// Leave a little time to push the final progress event to the frontend
		// before triggering the exit.
		time.Sleep(1500 * time.Millisecond)
		requestRestart()
	}()

	writeJSON(w, 202, map[string]any{"ok": true, "target": rel.TagName})
}

// updateRollback rolls back to the previous version on demand (the artex.old
// backup taken before the swap).
func (s *Server) updateRollback(w http.ResponseWriter, r *http.Request) {
	if _, running := updHub.snapshot(); running {
		writeErr(w, 409, updateErrRollbackInProgress)
		return
	}
	if err := selfupdate.Rollback(); err != nil {
		writeErr(w, 400, err.Error())
		return
	}
	log.Printf("[update] manually rolled back to the previous version, exiting to complete the switch")
	writeJSON(w, 202, map[string]any{"ok": true})
	go func() {
		time.Sleep(500 * time.Millisecond)
		requestRestart()
	}()
}

// updateStream pushes update progress over SSE.
func (s *Server) updateStream(w http.ResponseWriter, r *http.Request) {
	flusher, ok := w.(http.Flusher)
	if !ok {
		writeErr(w, 500, "streaming unsupported")
		return
	}
	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("Connection", "keep-alive")
	w.Header().Set("X-Accel-Buffering", "no")

	ch, unsub := updHub.subscribe()
	defer unsub()

	send := func(p updateProgress) {
		b, _ := json.Marshal(p)
		fmt.Fprintf(w, "data: %s\n\n", b)
		flusher.Flush()
	}
	// Seed the stream with the current state so a page refresh immediately shows
	// an in-progress upgrade.
	cur, _ := updHub.snapshot()
	send(cur)

	ctx := r.Context()
	ping := time.NewTicker(20 * time.Second)
	defer ping.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case p, ok := <-ch:
			if !ok {
				return
			}
			send(p)
		case <-ping.C:
			fmt.Fprint(w, ": ping\n\n")
			flusher.Flush()
		}
	}
}
