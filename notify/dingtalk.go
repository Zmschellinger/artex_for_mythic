package notify

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/url"
	"strconv"
	"time"
)

// dingTalkChannel implements the DingTalk custom robot.
//
// Platform characteristics (which drive the implementation choices here):
//   - A single robot is rate-limited to 20 messages/minute; excess sends are
//     silently dropped (HTTP may still be 200), so the rate limit must be
//     enforced client-side — see DefaultRatePerMin.
//   - Security settings are one of three: signing / custom keywords / IP
//     allowlist. Signing is the only option that does not depend on message
//     content, so only signing is supported (a bare webhook with none of the
//     three enabled also works).
//   - Both success and failure return HTTP 200, distinguished by errcode in
//     the body — not checking errcode records failed deliveries as successes.
type dingTalkChannel struct{}

func (dingTalkChannel) Kind() string { return KindDingTalk }

func (dingTalkChannel) DefaultRatePerMin() int { return 20 }

// The DingTalk webhook URL embeds an access_token and is itself a credential,
// so it is masked wholesale.
func (dingTalkChannel) SecretKeys() []string { return []string{"webhook", "secret"} }

// The destination is the DingTalk webhook URL itself; changing the address must
// also re-state the signing secret for the new address.
func (dingTalkChannel) DestinationKeys() []string { return []string{"webhook"} }

func (dingTalkChannel) Validate(cfg map[string]any) error {
	hook := cfgString(cfg, "webhook")
	if hook == "" {
		return errors.New("webhook URL is missing")
	}
	if err := validateHTTPURL(hook); err != nil {
		return fmt.Errorf("invalid webhook URL: %w", err)
	}
	return nil
}

// Send delivers one message. It uses an ActionCard (with a button) when there
// is a detail link and a single item, otherwise markdown.
func (c dingTalkChannel) Send(ctx context.Context, cfg map[string]any, m Message) (int, error) {
	hook := cfgString(cfg, "webhook")
	if err := c.Validate(cfg); err != nil {
		return 0, Permanent(err)
	}
	endpoint, err := dingTalkSignedURL(hook, cfgString(cfg, "secret"), time.Now())
	if err != nil {
		return 0, Permanent(err)
	}

	title := markdownTitle(m)
	// DingTalk markdown bodies have no documented byte cap, but we still cap
	// them as protection against abnormally bloated evidence fields.
	text, kept := markdownBody(m, 20000)

	var payload any
	if !m.Batch && len(m.Items) == 1 && m.Items[0].DetailURL != "" {
		payload = map[string]any{
			"msgtype": "actionCard",
			"actionCard": map[string]any{
				"title":          title,
				"text":           text,
				"btnOrientation": "0",
				"singleTitle":    "View details",
				"singleURL":      m.Items[0].DetailURL,
			},
		}
	} else {
		payload = map[string]any{
			"msgtype":  "markdown",
			"markdown": map[string]any{"title": title, "text": text},
		}
	}

	raw, err := doJSON(ctx, "POST", endpoint, nil, payload)
	if err != nil {
		return 0, err
	}
	// DingTalk hides business errors inside 200 responses.
	var res struct {
		ErrCode int    `json:"errcode"`
		ErrMsg  string `json:"errmsg"`
	}
	if err := json.Unmarshal(raw, &res); err != nil {
		return 0, fmt.Errorf("failed to parse the DingTalk response: %w (%s)", err, snippet(raw))
	}
	if res.ErrCode != 0 {
		// 301000 is signature verification failure, 310000 is keyword mismatch —
		// both are config errors that retrying will not heal.
		return 0, Permanent(fmt.Errorf("DingTalk returned an error (%d): %s", res.ErrCode, res.ErrMsg))
	}
	return kept, nil
}

// dingTalkSignedURL appends the timestamp and sign parameters to the webhook
// per the official signing rule.
//
// Rule: the string to sign = timestamp + "\n" + secret, and the **HMAC-SHA256
// key is also secret**; the result is base64- then URL-encoded. The timestamp
// is in milliseconds. An empty secret returns the URL unchanged, to support
// robots with signing disabled.
func dingTalkSignedURL(hook, secret string, now time.Time) (string, error) {
	if secret == "" {
		return hook, nil
	}
	ts := strconv.FormatInt(now.UnixMilli(), 10)
	mac := hmac.New(sha256.New, []byte(secret))
	mac.Write([]byte(ts + "\n" + secret))
	sign := base64.StdEncoding.EncodeToString(mac.Sum(nil))

	u, err := url.Parse(hook)
	if err != nil {
		// Do not pass err through: url.Parse's error text contains the full
		// address (including the access_token).
		return "", fmt.Errorf("failed to parse the webhook URL: %s", redactRequestTarget(hook))
	}
	q := u.Query()
	q.Set("timestamp", ts)
	q.Set("sign", sign)
	u.RawQuery = q.Encode()
	return u.String(), nil
}

// validateHTTPURL checks that the address is usable and the scheme is
// supported, and applies the internal-network check to literal-IP targets.
//
// Two points of care:
//
//  1. **Error messages must be redacted.** url.Parse itself returns *url.Error,
//     whose Error() carries the **full original address**, and the addresses in
//     this feature embed credentials (DingTalk access_token, WeCom key,
//     Telegram bot token, Feishu hook id). This used to `return err` directly,
//     so the "invalid address format" error leaked credentials out to the test
//     endpoint's 400 response, the last_error persisted for every delivery,
//     server logs, and the delivery-history API.
//
//  2. **Literal IPs are judged internal right here**; domain names are left to
//     the dial stage (blockInternalDial is the final enforcement point and also
//     covers DNS rebinding). Doing it once here means the user gets feedback at
//     config-save time instead of at the first failed delivery.
//
// Restricting schemes is defensive: file:///gopher:// and the like make
// http.Client behave unexpectedly (already blocked by the scheme check, but
// there is no reason to open up this surface).
func validateHTTPURL(raw string) error {
	u, err := url.Parse(raw)
	if err != nil {
		return fmt.Errorf("cannot parse the URL (%s)", redactRequestTarget(raw))
	}
	if u.Scheme != "http" && u.Scheme != "https" {
		return fmt.Errorf("only http and https are supported; got %q", u.Scheme)
	}
	if u.Host == "" {
		return errors.New("host name is missing")
	}
	if ip := net.ParseIP(u.Hostname()); ip != nil && isBlockedDialIP(ip) && !allowLocalTargets() {
		return fmt.Errorf("refusing to send to the loopback or link-local address %s (set %s=1 if you really mean to reach a local service)", ip, AllowLocalTargetsEnv)
	}
	return nil
}
