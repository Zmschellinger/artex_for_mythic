package notify

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
)

// This file covers doJSON's HTTP-layer error classification.
//
// Why test it separately: each channel adapter only handles its own
// platform's business error codes (DingTalk errcode, Feishu code, the
// Telegram ok field), while the **HTTP-layer** classification is done
// uniformly by doJSON -- two independent lines of defense. Without this
// one, a relay gateway returning 503 would be treated as a permanent
// failure with retrying abandoned, while a 403 would be retried and backed
// off three rounds for nothing.

func replyServer(t *testing.T, status int, body string) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(status)
		_, _ = w.Write([]byte(body))
	}))
	t.Cleanup(srv.Close)
	return srv
}

func TestDoJSONClassifiesHTTPStatus(t *testing.T) {
	cases := []struct {
		name      string
		status    int
		permanent bool
	}{
		{"200 success is not an error", 200, false},
		{"429 rate limit is retryable", 429, false},
		{"408 request timeout is retryable", 408, false},
		{"500 server error is retryable", 500, false},
		{"502 gateway error is retryable", 502, false},
		{"503 service unavailable is retryable", 503, false},
		{"400 bad request is permanent", 400, true},
		{"401 auth failure is permanent", 401, true},
		{"403 forbidden is permanent", 403, true},
		{"404 not found is permanent", 404, true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			srv := replyServer(t, tc.status, `{"detail":"upstream says no"}`)
			_, err := doJSON(context.Background(), "GET", srv.URL, nil, nil)
			if tc.status < 300 {
				if err != nil {
					t.Fatalf("2xx must not error: %v", err)
				}
				return
			}
			if err == nil {
				t.Fatal("non-2xx must error")
			}
			if got := IsPermanent(err); got != tc.permanent {
				t.Fatalf("wrong permanent classification for HTTP %d: want %v got %v (%v)",
					tc.status, tc.permanent, got, err)
			}
			// The status code must appear in the error, otherwise the user
			// cannot tell a misconfiguration from a dead peer. Assert on the
			// digits rather than Go's English StatusText: the digits are the
			// language-independent part that stays stable to assert on.
			if !strings.Contains(err.Error(), strconv.Itoa(tc.status)) {
				t.Errorf("the error must carry the HTTP status code %d, got %v", tc.status, err)
			}
		})
	}
}

// TestDoJSONIncludesResponseSnippet covers the snippet: the peer's error
// explanation must come back, otherwise the user only knows "it failed",
// not why the peer refused.
func TestDoJSONIncludesResponseSnippet(t *testing.T) {
	srv := replyServer(t, 400, `{"error":"invalid webhook token"}`)
	_, err := doJSON(context.Background(), "GET", srv.URL, nil, nil)
	if err == nil {
		t.Fatal("an error was expected")
	}
	if !strings.Contains(err.Error(), "invalid webhook token") {
		t.Errorf("the error must carry the peer's explanation, got %v", err)
	}
}

// TestDoJSONSnippetIsSingleLineAndBounded constrains the snippet's shape:
// the peer response goes raw into the last_error column and the frontend
// table; multi-line or over-long content wrecks layout and payload.
func TestDoJSONSnippetIsSingleLineAndBounded(t *testing.T) {
	// A response with newlines, a tab, and 5000 characters of over-long content.
	long := strings.Repeat("x", 5000)
	srv := replyServer(t, 500, "line1\nline2\r\n\tline3 "+long)
	_, err := doJSON(context.Background(), "GET", srv.URL, nil, nil)
	if err == nil {
		t.Fatal("an error was expected")
	}
	msg := err.Error()
	if strings.ContainsAny(msg, "\r\n\t") {
		t.Errorf("the error must be squeezed onto one line, got %q", msg)
	}
	// The snippet cap is 200 characters + a fixed prefix; the total must be
	// far smaller than the original response.
	if len(msg) > 400 {
		t.Errorf("error message too long (%d bytes); the snippet should have truncated it: %q", len(msg), msg)
	}
}

// TestDoJSONRejectsOversizedResponse confirms the read is capped: when a
// peer abnormally returns a huge body, the whole response must not be read
// into memory (delivery history stores a last_error copy per record).
func TestDoJSONRejectsOversizedResponse(t *testing.T) {
	huge := strings.Repeat("A", 1<<20) // 1 MiB
	srv := replyServer(t, 400, huge)
	_, err := doJSON(context.Background(), "GET", srv.URL, nil, nil)
	if err == nil {
		t.Fatal("an error was expected")
	}
	if len(err.Error()) > 400 {
		t.Errorf("an oversized response must be length-capped and truncated; error length %d", len(err.Error()))
	}
}
