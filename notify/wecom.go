package notify

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
)

// weComMarkdownLimit is the hard cap on WeCom group-robot markdown content
// (bytes, not characters). It is the tightest limit of all six channels and the
// main reason TruncateBytes exists.
const weComMarkdownLimit = 4096

// weComChannel implements the WeCom (Enterprise WeChat) group robot.
//
// Platform characteristics:
//   - The only channel that authenticates via the key in the URL and supports
//     no signing — so the webhook address itself is the entire credential.
//   - markdown content is capped at 4096 **bytes**; over-length messages are
//     rejected wholesale (not truncated). Chinese takes 3 bytes per character,
//     meaning only about a thousand-plus characters of body, so truncation
//     must happen client-side.
//   - Rate limit is 20 messages/minute, likewise held back by client-side
//     rate limiting.
type weComChannel struct{}

func (weComChannel) Kind() string { return KindWeCom }

func (weComChannel) DefaultRatePerMin() int { return 20 }

// WeCom has only one credential, the webhook (the key in the URL), and it
// supports no signing — the whole address is the entire credential, and no
// other field needs masking.
func (weComChannel) SecretKeys() []string { return []string{"webhook"} }

// WeCom has only the one webhook field; it is both destination and credential,
// so there is no notion of "credentials lingering after an address change".
func (weComChannel) DestinationKeys() []string { return []string{"webhook"} }

func (weComChannel) Validate(cfg map[string]any) error {
	hook := cfgString(cfg, "webhook")
	if hook == "" {
		return errors.New("webhook URL is missing")
	}
	if err := validateHTTPURL(hook); err != nil {
		return fmt.Errorf("invalid webhook URL: %w", err)
	}
	return nil
}

func (c weComChannel) Send(ctx context.Context, cfg map[string]any, m Message) (int, error) {
	if err := c.Validate(cfg); err != nil {
		return 0, Permanent(err)
	}
	// A summary batch can be long (50 items at one line each plus a prefix) and
	// easily exceeds 4096 bytes. Truncate here instead of relying on the
	// platform error: rejection loses the whole batch, while truncation still
	// delivers the first several items.
	content, kept := markdownBody(m, weComMarkdownLimit)
	payload := map[string]any{
		"msgtype":  "markdown",
		"markdown": map[string]any{"content": content},
	}
	raw, err := doJSON(ctx, "POST", cfgString(cfg, "webhook"), nil, payload)
	if err != nil {
		return 0, err
	}
	var res struct {
		ErrCode int    `json:"errcode"`
		ErrMsg  string `json:"errmsg"`
	}
	if err := json.Unmarshal(raw, &res); err != nil {
		return 0, fmt.Errorf("failed to parse the WeCom response: %w (%s)", err, snippet(raw))
	}
	if res.ErrCode != 0 {
		// 45009 means the API call limit was exceeded — the platform's
		// rate-limit window rolls, so retrying after backoff works, hence it is
		// explicitly classified as retryable. Reaching this point means the
		// client-side rate_per_min is configured too aggressively; retrying is
		// only a fallback, the real fix is lowering the channel's rate limit.
		if res.ErrCode == 45009 {
			return 0, fmt.Errorf("WeCom request was rate-limited (%d): %s", res.ErrCode, res.ErrMsg)
		}
		// 93000 means the webhook key is invalid — a permanent failure that
		// retrying will not heal.
		return 0, Permanent(fmt.Errorf("WeCom returned an error (%d): %s", res.ErrCode, res.ErrMsg))
	}
	return kept, nil
}
