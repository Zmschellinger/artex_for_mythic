package server

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/Autumn-27/artex/selfupdate"
)

// releaseCache is the layer protecting the GitHub API quota: the
// unauthenticated API allows only 60 requests/hour/IP, while the top-bar
// "new version available" badge checks once per full page load. Once the
// cache stops working, a user opening a few extra tabs drains the quota, and
// the update they actually want can no longer be checked.

func newTestCache(fetch func(context.Context, *http.Client) (*selfupdate.Release, error)) *releaseCache {
	return &releaseCache{fetch: fetch}
}

func TestReleaseCacheServesFromCache(t *testing.T) {
	calls := 0
	c := newTestCache(func(context.Context, *http.Client) (*selfupdate.Release, error) {
		calls++
		return &selfupdate.Release{TagName: "v0.3.8"}, nil
	})

	for range 5 {
		rel, err := c.get(t.Context(), nil, false)
		if err != nil {
			t.Fatalf("get: %v", err)
		}
		if rel.TagName != "v0.3.8" {
			t.Fatalf("TagName = %q", rel.TagName)
		}
	}
	if calls != 1 {
		t.Errorf("5 lookups should hit the origin exactly once, got %d", calls)
	}
}

func TestReleaseCacheForceBypasses(t *testing.T) {
	calls := 0
	c := newTestCache(func(context.Context, *http.Client) (*selfupdate.Release, error) {
		calls++
		return &selfupdate.Release{TagName: "v0.3.8"}, nil
	})

	if _, err := c.get(t.Context(), nil, false); err != nil {
		t.Fatal(err)
	}
	// A user clicking "check for updates" must get a live result, otherwise a
	// freshly released version stays invisible until the cache expires.
	if _, err := c.get(t.Context(), nil, true); err != nil {
		t.Fatal(err)
	}
	if calls != 2 {
		t.Errorf("force should bypass the cache: expected 2 origin fetches, got %d", calls)
	}
}

func TestReleaseCacheExpiresAfterTTL(t *testing.T) {
	calls := 0
	c := newTestCache(func(context.Context, *http.Client) (*selfupdate.Release, error) {
		calls++
		return &selfupdate.Release{TagName: "v0.3.8"}, nil
	})

	if _, err := c.get(t.Context(), nil, false); err != nil {
		t.Fatal(err)
	}
	// Wind the stored timestamp back to just-past-expiry, simulating the TTL
	// elapsing.
	c.at = time.Now().Add(-releaseTTL - time.Second)
	if _, err := c.get(t.Context(), nil, false); err != nil {
		t.Fatal(err)
	}
	if calls != 2 {
		t.Errorf("an expired TTL should trigger a fresh origin fetch: expected 2, got %d", calls)
	}
}

func TestReleaseCacheUsesShorterTTLForErrors(t *testing.T) {
	calls := 0
	c := newTestCache(func(context.Context, *http.Client) (*selfupdate.Release, error) {
		calls++
		return nil, errors.New("github unreachable")
	})

	if _, err := c.get(t.Context(), nil, false); err == nil {
		t.Fatal("expected an error")
	}
	// Failures must also be cached briefly, otherwise every page load waits
	// out a full timeout while GitHub is unreachable.
	if _, err := c.get(t.Context(), nil, false); err == nil {
		t.Fatal("expected an error")
	}
	if calls != 1 {
		t.Errorf("errors should be cached briefly: expected 1 origin fetch, got %d", calls)
	}

	// But the error TTL must be clearly shorter than the success TTL, so the
	// cache self-heals quickly once the network recovers.
	if releaseErrTTL >= releaseTTL {
		t.Fatalf("the error TTL (%v) must be shorter than the success TTL (%v)", releaseErrTTL, releaseTTL)
	}
	c.at = time.Now().Add(-releaseErrTTL - time.Second)
	if _, err := c.get(t.Context(), nil, false); err == nil {
		t.Fatal("expected an error")
	}
	if calls != 2 {
		t.Errorf("an expired error TTL should be retried: expected 2 fetches, got %d", calls)
	}
}

func TestReleaseCacheDoesNotPoisonOnCallerCancel(t *testing.T) {
	good := &selfupdate.Release{TagName: "v0.3.8"}
	c := newTestCache(func(ctx context.Context, _ *http.Client) (*selfupdate.Release, error) {
		return good, nil
	})
	if _, err := c.get(t.Context(), nil, false); err != nil {
		t.Fatal(err)
	}

	// A visitor closing the tab cancels the request. That does not mean
	// GitHub is broken, so the "canceled" error must never be written into the
	// cache — otherwise every visitor for the next 30 minutes would get a
	// baffling error message.
	c.fetch = func(ctx context.Context, _ *http.Client) (*selfupdate.Release, error) {
		return nil, ctx.Err()
	}
	c.at = time.Now().Add(-releaseTTL - time.Second) // expire the cache to force an origin fetch

	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := c.get(ctx, nil, false); err == nil {
		t.Fatal("a canceled caller must receive the error, not a cached success")
	}

	// The key invariant: the canceled attempt leaves no trace — the cache
	// holds neither the "canceled" error nor anything other than the previous
	// good result.
	if c.err != nil {
		t.Fatalf("the cancellation error must not be cached, got %v", c.err)
	}
	if c.rel == nil || c.rel.TagName != "v0.3.8" {
		t.Fatalf("the cache should keep the previous good result, got %+v", c.rel)
	}

	// The canceled attempt produced no new data, so the next visitor should
	// hit the origin again — and get a normal result, unaffected by the
	// earlier cancellation.
	c.fetch = func(context.Context, *http.Client) (*selfupdate.Release, error) {
		return good, nil
	}
	rel, err := c.get(t.Context(), nil, false)
	if err != nil {
		t.Fatalf("a normal request after the cancellation must not fail: %v", err)
	}
	if rel == nil || rel.TagName != "v0.3.8" {
		t.Fatalf("expected the normal result, got %+v", rel)
	}
}

// Regression: the update-check endpoint must not auto-egress.
// Found by /plan-eng-review R4 (D6) on 2026-11-25: without force=1 the handler
// serves the cache only, and a cold cache answers without `latest` instead of
// fetching GitHub. Protects the kill of the mount-time badge check.
func TestUpdateCheckWithoutForcePerformsZeroFetches(t *testing.T) {
	fetches := 0
	fake := func(context.Context, *http.Client) (*selfupdate.Release, error) {
		fetches++
		return &selfupdate.Release{TagName: "v9.9.9"}, nil
	}
	old := relCache
	relCache = &releaseCache{fetch: fake}
	defer func() { relCache = old }()

	s := &Server{m: &Manager{}}

	rec := httptest.NewRecorder()
	s.updateCheck(rec, httptest.NewRequest("GET", "/api/update/check", nil))
	if rec.Code != 200 {
		t.Fatalf("cold no-force check: status = %d", rec.Code)
	}
	if fetches != 0 {
		t.Fatalf("cold no-force check performed %d HTTP fetches; must be 0", fetches)
	}
	if strings.Contains(rec.Body.String(), `"latest"`) {
		t.Fatalf("cold no-force check must answer without latest")
	}

	rec2 := httptest.NewRecorder()
	s.updateCheck(rec2, httptest.NewRequest("GET", "/api/update/check?force=1", nil))
	if fetches != 1 {
		t.Fatalf("forced check should fetch exactly once, did %d", fetches)
	}
	if !strings.Contains(rec2.Body.String(), "v9.9.9") {
		t.Fatalf("forced check should return the fetched tag")
	}

	// After the forced fetch, a no-force request serves the cached release
	// with still exactly one fetch.
	rec3 := httptest.NewRecorder()
	s.updateCheck(rec3, httptest.NewRequest("GET", "/api/update/check", nil))
	if fetches != 1 || !strings.Contains(rec3.Body.String(), "v9.9.9") {
		t.Fatalf("no-force after warm cache should serve cache without fetching (fetches=%d)", fetches)
	}
}
