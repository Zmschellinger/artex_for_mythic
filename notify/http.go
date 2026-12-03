package notify

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"strings"
	"syscall"
	"time"
)

// allowLocalTargets decides whether messages may be delivered to loopback /
// link-local addresses.
//
// Denied by default. These ranges are not where IM robots or public mail
// servers live, and what they can reach is sensitive: the admin port of
// another service on the same host, and the cloud metadata endpoint
// (169.254.169.254, which yields instance credentials). The delivery address
// is set by an admin, but an admin session hijacked via XSS/CSRF, or a second
// person sharing the same JWT, can read response content back by changing the
// config — doJSON writes the first 200 bytes of a 4xx/5xx body into last_error
// and the delivery-history API echoes it out: a semi-blind read primitive.
//
// However, a "local SMTP relay" (postfix on 127.0.0.1:25) is a common
// self-hosted mail setup, and a blanket ban would block it. So there is an
// explicit escape hatch instead of a hard-coded allowance: setting
// ARTEX_NOTIFY_ALLOW_LOCAL=1 permits it.
//
// It is exported as AllowLocalTargetsEnv so tests can turn it on explicitly —
// this package's and the server package's cases heavily use httptest fake
// receivers on 127.0.0.1; without it everything would be stopped by the guard.
const AllowLocalTargetsEnv = "ARTEX_NOTIFY_ALLOW_LOCAL"

func allowLocalTargets() bool {
	v := strings.TrimSpace(os.Getenv(AllowLocalTargetsEnv))
	return v == "1" || strings.EqualFold(v, "true")
}

// isBlockedDialIP reports whether the target IP falls in an address range
// that is "not deliverable by default".
//
// Only loopback, link-local (including cloud metadata 169.254.169.254),
// unspecified, and multicast are rejected. RFC1918 private networks are
// **not** rejected: self-hosted Mattermost / SMTP relays on an intranet are a
// common legitimate use, and blocking them too would make the feature
// outright unusable in real deployments. This trade-off is deliberate — the
// protection must stop genuinely sensitive targets without disabling normal
// deployments.
func isBlockedDialIP(ip net.IP) bool {
	if ip == nil {
		return true
	}
	// IPv4-mapped IPv6 (::ffff:127.0.0.1) must be reduced to IPv4 before
	// checking, or it bypasses the check.
	if v4 := ip.To4(); v4 != nil {
		ip = v4
	}
	return ip.IsLoopback() || ip.IsLinkLocalUnicast() || ip.IsLinkLocalMulticast() ||
		ip.IsInterfaceLocalMulticast() || ip.IsUnspecified() || ip.IsMulticast()
}

// blockInternalDial is the http.Transport dialer's Control hook; it checks the
// target address **when the connection is established**.
//
// Why the dial stage rather than only validating at config-save time: this is
// where enforcement finally takes effect. It also covers two ways to bypass
// config validation — DNS rebinding (resolving to a public IP at validation,
// to an internal one at connect time) and redirects (cross-host redirects are
// already rejected, but a same-host redirect can still point the path
// elsewhere).
func blockInternalDial(_, address string, _ syscall.RawConn) error {
	if allowLocalTargets() {
		return nil
	}
	host, _, err := net.SplitHostPort(address)
	if err != nil {
		return err
	}
	ip := net.ParseIP(host)
	if ip == nil {
		return fmt.Errorf("cannot parse the target address: %q", host)
	}
	if isBlockedDialIP(ip) {
		return fmt.Errorf("refusing to send to the loopback or link-local address %s (set %s=1 if you really mean to reach a local service)", ip, AllowLocalTargetsEnv)
	}
	return nil
}

// notifyTransport adds only a dial guard on top of the default Transport.
// Clone keeps every default tuning (connection pooling, HTTP/2, timeouts,
// proxy, etc.), avoiding behavior changes just to add one check.
var notifyTransport = func() *http.Transport {
	t, ok := http.DefaultTransport.(*http.Transport)
	if !ok {
		return &http.Transport{}
	}
	clone := t.Clone()
	clone.DialContext = (&net.Dialer{Timeout: 10 * time.Second, Control: blockInternalDial}).DialContext
	return clone
}()

// httpClient is the client shared by all channel deliveries.
//
// It deliberately does **not** reuse the project's global egress proxy (the
// server side's GlobalProxy): that proxy is for pentest target traffic and is
// often an unstable tunnel, while notification availability should not be held
// hostage by the target network's jitter. IM pushes work fine direct. The
// timeout is 15 seconds — a peer slower than that is effectively already in a
// failure state.
//
// Cross-host redirects are rejected: delivery addresses in this feature are
// all of the "one fixed endpoint" shape and normally never redirect to another
// host; and these vendors' credentials (DingTalk's access_token, WeCom's key,
// Telegram's bot token) are **right in the URL**, so following a cross-host
// redirect hands the credentials to the redirect target. Same-host redirects
// (e.g. a trailing-slash fixup) are still allowed.
var httpClient = &http.Client{
	Timeout:   15 * time.Second,
	Transport: notifyTransport,
	CheckRedirect: func(req *http.Request, via []*http.Request) error {
		if len(via) >= 5 {
			return errors.New("too many redirects")
		}
		if len(via) > 0 && req.URL.Host != via[0].URL.Host {
			return fmt.Errorf("redirects to a different host are not allowed (%s → %s)", via[0].URL.Host, req.URL.Host)
		}
		return nil
	},
}

// respBodyLimit caps the response body read size. A misbehaving peer may spit
// back a huge payload, while all we need is the status code and a short error
// excerpt to display in delivery history.
const respBodyLimit = 8 << 10

// doJSON sends one request and returns the (length-capped) response body.
//
// A nil payload sends an empty body (for GET or platforms that require none).
// headers entries are attached as-is, for the generic webhook's custom
// headers.
//
// Error classification is this function's core duty: network-layer failures
// and 5xx/408/429 are "retryable"; the other 4xx are "permanent failures" —
// retrying a 403 just logs the same error three more times.
func doJSON(ctx context.Context, method, url string, headers map[string]string, payload any) ([]byte, error) {
	var body io.Reader
	if payload != nil {
		raw, err := json.Marshal(payload)
		if err != nil {
			// Serialization failure is a local bug (wrong config field type);
			// retrying will not help.
			return nil, Permanent(fmt.Errorf("failed to build the request body: %w", err))
		}
		body = bytes.NewReader(raw)
	}
	req, err := http.NewRequestWithContext(ctx, method, url, body)
	if err != nil {
		// Invalid URL — usually the user mistyped the address; permanent.
		// Here too err must not be passed through: url.Parse's error text
		// contains the full address.
		return nil, Permanent(fmt.Errorf("invalid request URL: %s", redactRequestTarget(url)))
	}
	if payload != nil {
		req.Header.Set("Content-Type", "application/json; charset=utf-8")
	}
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	resp, err := httpClient.Do(req)
	if err != nil {
		// Connection refused, DNS failure, timeout — mostly transient faults;
		// leave them to backoff retry.
		//
		// The error text must be redacted before going anywhere. Reason:
		// http.Client.Do returns *url.Error whose Error() is
		// `Op "full URL": underlying error`, and these vendors' credentials are
		// **right in the URL** (DingTalk access_token, WeCom key, Feishu hook
		// id, Telegram /bot<token>/). Unredacted, the credentials flow with
		// this error string to four places: notification_deliveries'
		// last_error (persisted in cleartext), the delivery-history API
		// response (**bypassing the channel-config masking**), server logs,
		// and the 502 text the test-send endpoint returns to the frontend.
		return nil, fmt.Errorf("request failed: %s", redactTransportError(err))
	}
	defer resp.Body.Close()
	raw, readErr := io.ReadAll(io.LimitReader(resp.Body, respBodyLimit))
	if readErr != nil {
		return nil, fmt.Errorf("failed to read the response: %w", readErr)
	}
	if resp.StatusCode >= 200 && resp.StatusCode < 300 {
		return raw, nil
	}
	// 429 (rate limit) and 408 (timeout) are worth retrying; other 4xx are
	// config or permission problems where retrying is pointless.
	if resp.StatusCode == http.StatusTooManyRequests || resp.StatusCode == http.StatusRequestTimeout {
		return nil, fmt.Errorf("the remote server rate-limited the request or was slow to respond (HTTP %d): %s", resp.StatusCode, snippet(raw))
	}
	if resp.StatusCode >= 500 {
		return nil, fmt.Errorf("the remote server returned an error (HTTP %d): %s", resp.StatusCode, snippet(raw))
	}
	return nil, Permanent(fmt.Errorf("the remote server refused the request (HTTP %d): %s", resp.StatusCode, snippet(raw)))
}

// snippet compresses the response body into one short line for error
// messages. Responses may contain newlines and heavy whitespace; stuffed raw
// into last_error they would wreck the delivery-history page layout.
func snippet(raw []byte) string {
	return OneLine(string(raw), 200)
}

// redactRequestTarget compresses a delivery address to "scheme://host/…" for
// error messages.
//
// This is the package's single address-redaction rule, deliberately **coarse
// enough**: everything except scheme and host is dropped. The reason is there
// is no "generic yet safe" way to decide which URL segment is a credential:
//
//	DingTalk   credential in query          /robot/send?access_token=xxx
//	WeCom      credential in query          /cgi-bin/webhook/send?key=xxx
//	Feishu     credential in **path tail**  /open-apis/bot/v2/hook/<hook_id>
//	Telegram   credential in **path middle** /bot<token>/sendMessage
//
// "Keeping only the useful part" would require per-channel patches, and
// missing any one of them is a credential leak. Keeping the host is already
// enough for troubleshooting (DNS failure, unreachable, bad certificate are
// all locatable); which robot it is can be identified via the masked tail
// shown in the channel config.
//
// On parse failure a fixed placeholder is returned — the raw string is never
// echoed back.
func redactRequestTarget(raw string) string {
	u, err := url.Parse(raw)
	if err != nil || u.Host == "" {
		return "(unparseable address)"
	}
	return u.Scheme + "://" + u.Host + "/…"
}

// redactTransportError strips the address out of a transport error, keeping
// only the underlying cause.
//
// *url.Error's structure is {Op, URL, Err}, and Error() prints the URL too.
// This explicitly takes the Err field, bypassing its Error() — more reliable
// than after-the-fact string replacement, because replacement must correctly
// handle every URL-encoded/escaped variant and easily misses one.
func redactTransportError(err error) string {
	var uerr *url.Error
	if errors.As(err, &uerr) {
		host := ""
		if u, parseErr := url.Parse(uerr.URL); parseErr == nil {
			host = u.Host
		}
		if uerr.Err != nil {
			return fmt.Sprintf("%s %s: %s", uerr.Op, host, uerr.Err)
		}
		return fmt.Sprintf("%s %s: unknown error", uerr.Op, host)
	}
	// Non-*url.Error errors (e.g. those returned by the redirect policy) may also carry an address, so they are redacted the same way.
	return redactURLsInText(err.Error())
}

// redactURLsInText replaces http(s) addresses appearing in a piece of text
// with their redacted form.
//
// A fallback for errors that expose no structured fields (redirect-policy
// errors, third-party libraries' custom errors). It only recognizes the
// http/https prefix and splits on whitespace and quotes — addresses never
// contain those characters.
func redactURLsInText(s string) string {
	var b strings.Builder
	for i := 0; i < len(s); {
		rest := s[i:]
		if strings.HasPrefix(rest, "http://") || strings.HasPrefix(rest, "https://") {
			end := len(rest)
			if j := strings.IndexAny(rest, " \t\n\"'"); j >= 0 {
				end = j
			}
			b.WriteString(redactRequestTarget(rest[:end]))
			i += end
			continue
		}
		b.WriteByte(s[i])
		i++
	}
	return b.String()
}
