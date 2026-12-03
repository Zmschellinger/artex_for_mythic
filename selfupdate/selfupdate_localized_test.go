package selfupdate

// Regression tests (F20) pinning the user-facing progress and error wording of
// the self-update path to English. update.go's updateHub forwards Stage's
// progress callback messages as SSE progress.message, and the errors returned
// by Stage/FetchLatest/Rollback verbatim into progress.error, writeErr bodies,
// and boot_notice on the frontend (update-card), so if this wording regressed
// to Korean or Chinese the user's screen would mix languages. Logs
// (log.Printf) and comments are out of scope (Z2); here we only assert "no
// Hangul, no Han".

import (
	"context"
	"io"
	"net/http"
	"strings"
	"testing"
)

func hasHangul(s string) bool {
	for _, r := range s {
		if r >= 0xAC00 && r <= 0xD7A3 {
			return true
		}
	}
	return false
}

func hasHanzi(s string) bool {
	for _, r := range s {
		if r >= 0x4E00 && r <= 0x9FFF {
			return true
		}
	}
	return false
}

// assertEnglishError asserts the error exists and carries no Hangul and no Han
// characters. English from a wrapped stdlib error under %w is fine; any CJK
// marks an unlocalized string.
func assertEnglishError(t *testing.T, label string, err error) {
	t.Helper()
	if err == nil {
		t.Fatalf("%s: expected an error but got nil", label)
	}
	msg := err.Error()
	if hasHangul(msg) {
		t.Errorf("%s: Korean Hangul remains: %q", label, msg)
	}
	if hasHanzi(msg) {
		t.Errorf("%s: Chinese Han characters remain: %q", label, msg)
	}
}

// rtFunc injects canned responses into an http.Client. No real GitHub access.
type rtFunc func(*http.Request) (*http.Response, error)

func (f rtFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func stubClient(status int, body string) *http.Client {
	return &http.Client{Transport: rtFunc(func(*http.Request) (*http.Response, error) {
		return &http.Response{
			StatusCode: status,
			Body:       io.NopCloser(strings.NewReader(body)),
			Header:     make(http.Header),
		}, nil
	})}
}

// TestCheckURLErrorsLocalized: the existing TestCheckURLRejectsNonGitHub only
// checks rejection, not the wording's language. Here we verify the two
// rejection paths' errors are English.
func TestCheckURLErrorsLocalized(t *testing.T) {
	nonHTTPS := checkURL(mustParse(t, "http://api.github.com/x"))
	assertEnglishError(t, "non-https", nonHTTPS)
	if !strings.Contains(nonHTTPS.Error(), "HTTPS") {
		t.Errorf("the non-https error does not mention HTTPS: %q", nonHTTPS.Error())
	}

	nonGitHub := checkURL(mustParse(t, "https://evil.example.com/x"))
	assertEnglishError(t, "non-github-host", nonGitHub)
	if !strings.Contains(nonGitHub.Error(), "GitHub") {
		t.Errorf("the non-github error does not mention GitHub: %q", nonGitHub.Error())
	}
}

// TestFetchLatestErrorsLocalized: verifies the version-check path's errors
// (rate limit, not published, other status, parse failure, missing tag) are
// English. Uses a fake transport; no network.
func TestFetchLatestErrorsLocalized(t *testing.T) {
	ctx := context.Background()

	_, errRate := FetchLatest(ctx, stubClient(http.StatusForbidden, ""))
	assertEnglishError(t, "rate-limited", errRate)
	if !strings.Contains(errRate.Error(), "60") {
		t.Errorf("the rate-limit error does not mention 60: %q", errRate.Error())
	}

	_, errNF := FetchLatest(ctx, stubClient(http.StatusNotFound, ""))
	assertEnglishError(t, "not-found", errNF)

	_, errStatus := FetchLatest(ctx, stubClient(http.StatusInternalServerError, ""))
	assertEnglishError(t, "bad-status", errStatus)
	if !strings.Contains(errStatus.Error(), "GitHub") {
		t.Errorf("the status error does not mention GitHub: %q", errStatus.Error())
	}

	_, errJSON := FetchLatest(ctx, stubClient(http.StatusOK, "{not json"))
	assertEnglishError(t, "bad-json", errJSON)

	_, errTag := FetchLatest(ctx, stubClient(http.StatusOK, "{}"))
	assertEnglishError(t, "missing-tag", errTag)
	if !strings.Contains(errTag.Error(), "tag") {
		t.Errorf("the missing-tag error does not mention tag: %q", errTag.Error())
	}
}

// TestStageMissingAssetLocalized: when the release has no package for the
// current platform, Stage stops with an English error before downloading
// (FindAsset failure → no network access). Depending on the environment
// checkWritable may block first, but that error is English too, so we only
// assert the language.
func TestStageMissingAssetLocalized(t *testing.T) {
	rel := &Release{TagName: "v9.9.9"} // Assets empty
	err := Stage(context.Background(), &http.Client{}, rel, "0.0.1", nil)
	assertEnglishError(t, "stage-missing-asset", err)
}
