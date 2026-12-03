package notify

import (
	"context"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"strings"
	"testing"
)

// This file covers two related hardening measures:
//   1. Delivery addresses must not use the server as a pivot into the
//      intranet / cloud metadata (SSRF).
//   2. Address-validation error messages must not carry credentials out of
//      the address.
//
// Test environment note: many cases in this package use httptest fake
// receivers on 127.0.0.1, which the guard blocks by default. TestMain
// therefore turns AllowLocalTargetsEnv on globally, while each SSRF case
// below clears it explicitly to assert the **deny-by-default** behavior.

func TestMain(m *testing.M) {
	// Let the ordinary cases reach the local fake receivers; the SSRF cases clear it themselves temporarily.
	_ = os.Setenv(AllowLocalTargetsEnv, "1")
	os.Exit(m.Run())
}

// TestDialGuardRejectsLoopbackByDefault is the core SSRF assertion:
// under the default configuration, delivery to a loopback address must be
// rejected at the **connection layer**.
func TestDialGuardRejectsLoopbackByDefault(t *testing.T) {
	var hit bool
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		hit = true
		_, _ = io.WriteString(w, `{"errcode":0}`)
	}))
	defer srv.Close()

	t.Setenv(AllowLocalTargetsEnv, "") // close the escape hatch = default behavior
	_, err := (dingTalkChannel{}).Send(context.Background(),
		map[string]any{"webhook": srv.URL + "/robot/send"}, Message{Items: []Item{{Severity: "high"}}})
	if err == nil {
		t.Fatal("by default, delivery to a loopback address must be refused")
	}
	if hit {
		t.Fatal("the request reached the local server -- the guard did not take effect")
	}
	// The error message must guide the user on how to opt in (a local SMTP
	// relay is a legitimate configuration).
	if !strings.Contains(err.Error(), AllowLocalTargetsEnv) {
		t.Errorf("the rejection message should explain how to explicitly opt in: %v", err)
	}
}

// TestDialGuardAllowsLoopbackWhenOptedIn is the counter-case: with the
// explicit opt-in it must work, otherwise legitimate deployments such as a
// local postfix or an intranet relay would be broken wholesale.
func TestDialGuardAllowsLoopbackWhenOptedIn(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = io.WriteString(w, `{"errcode":0,"errmsg":"ok"}`)
	}))
	defer srv.Close()

	t.Setenv(AllowLocalTargetsEnv, "1")
	if _, err := (dingTalkChannel{}).Send(context.Background(),
		map[string]any{"webhook": srv.URL + "/robot/send"}, Message{Items: []Item{{Severity: "high"}}}); err != nil {
		t.Fatalf("delivery must succeed after the explicit opt-in: %v", err)
	}
}

func TestIsBlockedDialIP(t *testing.T) {
	blocked := []string{
		"127.0.0.1", "127.1.2.3", "::1",
		"169.254.169.254", // the cloud metadata endpoint -- the main reason this function exists
		"169.254.1.1", "fe80::1",
		"0.0.0.0", "::",
		"224.0.0.1", "ff02::1",
		"::ffff:127.0.0.1", // the IPv4-mapped form must be reduced before judging, or it is a bypass
		"",
	}
	for _, s := range blocked {
		if !isBlockedDialIP(net.ParseIP(s)) {
			t.Errorf("%s must be blocked", s)
		}
	}
	// RFC1918 private networks are **deliberately allowed**: self-hosted
	// Mattermost / SMTP relays on an intranet are common legitimate uses.
	// This assertion pins that trade-off down -- if someone later adds a
	// private-network check, this fails and forces a conscious decision
	// (instead of silently breaking a batch of deployments).
	allowed := []string{"10.0.0.5", "172.16.3.4", "192.168.1.10", "8.8.8.8", "2606:4700::1111"}
	for _, s := range allowed {
		if isBlockedDialIP(net.ParseIP(s)) {
			t.Errorf("%s must be allowed (private networks are common legitimate delivery targets)", s)
		}
	}
}

// TestValidateHTTPURLRejectsLiteralPrivateTargets covers the early warning
// at configuration time: a literal IP should be rejected at save time, not
// on the first failed delivery.
func TestValidateHTTPURLRejectsLiteralPrivateTargets(t *testing.T) {
	t.Setenv(AllowLocalTargetsEnv, "")
	for _, raw := range []string{
		"http://127.0.0.1:8080/hook",
		"http://169.254.169.254/latest/meta-data/",
		"http://[::1]:8080/hook",
	} {
		if err := validateHTTPURL(raw); err == nil {
			t.Errorf("%s must be rejected at configuration time", raw)
		}
	}
	// Public and private addresses pass as usual (private ones are left to the dial stage, which does not block them).
	for _, raw := range []string{"https://oapi.dingtalk.com/robot/send", "http://10.0.0.9/hook"} {
		if err := validateHTTPURL(raw); err != nil {
			t.Errorf("%s must pass validation: %v", raw, err)
		}
	}
}

// TestValidateHTTPURLErrorNeverLeaksCredentials is the branch an audit
// pointed out as missed in the previous round.
//
// When url.Parse **fails** it returns a *url.Error whose Error() carries
// the full original address. The previous round only redacted the errors
// returned by http.Client.Do and missed this one; meanwhile the
// "permanent failure path" cases added back then (file://, gopher://,
// ftp://) all actually parse fine with url.Parse and take the scheme
// branch, so an all-green run proved nothing about this path -- a false
// guarantee.
func TestValidateHTTPURLErrorNeverLeaksCredentials(t *testing.T) {
	cases := []string{
		"http://127.0.0.1/%zz?access_token=" + leakProbeToken,         // invalid percent-escape
		"https://a.example.com:port/x?access_token=" + leakProbeToken, // non-numeric port
		"http://[::1?access_token=" + leakProbeToken,                  // unbalanced brackets
	}
	for _, raw := range cases {
		// First confirm this input **really** makes url.Parse fail. Without
		// this step, a case could silently take a different branch (exactly
		// how the previous round's false guarantee came about).
		if _, err := url.Parse(raw); err == nil {
			t.Errorf("%q should fail to parse, otherwise this case does not cover the target branch", raw)
			continue
		}
		err := validateHTTPURL(raw)
		if err == nil {
			t.Errorf("%q must fail validation", raw)
			continue
		}
		assertNoSecret(t, err.Error(), leakProbeToken)
	}
	// Confirm the channel-layer wrapping does not carry the address out either.
	t.Setenv(AllowLocalTargetsEnv, "")
	err := (dingTalkChannel{}).Validate(map[string]any{"webhook": cases[0]})
	if err == nil {
		t.Fatal("an invalid address must fail validation")
	}
	assertNoSecret(t, err.Error(), leakProbeToken)
}

// TestEmailDialGuardRejectsLoopbackByDefault covers the SMTP channel's dial
// guard.
//
// The email channel used to use a bare net.Dialer -- the only gap in the
// whole SSRF hardening: a host of 169.254.169.254 or 127.0.0.1 connected
// directly, and when the smtp.NewClient handshake failed, the peer's
// response line was wrapped into an error and echoed back via last_error
// by the delivery-history API -- exactly the semi-blind read primitive the
// other channels had already closed; the timing difference between
// "connection refused vs timeout" could also be used to probe ports.
//
// This package's TestMain turns AllowLocalTargetsEnv on globally (many
// cases use fake receivers on 127.0.0.1), so this case must clear it
// itself -- otherwise it passes whether or not the guard exists, which is
// precisely why the gap was never caught by any test at the time.
func TestEmailDialGuardRejectsLoopbackByDefault(t *testing.T) {
	f := newFakeSMTP(t)
	cfg := emailCfg(t, f, nil)

	t.Setenv(AllowLocalTargetsEnv, "") // close the escape hatch = default behavior
	_, err := (emailChannel{}).Send(context.Background(), cfg, singleMsg())
	if err == nil {
		t.Fatal("by default, email must not be delivered to a loopback address")
	}
	// The connection must never be established: the guard stops it inside the Control hook, so EHLO is never sent.
	if f.sawCommand("EHLO") || f.sawCommand("HELO") {
		t.Fatal("an SMTP session was established -- the guard did not take effect")
	}
	// The error message must guide the user on how to opt in (a local
	// postfix relay is a legitimate configuration).
	if !strings.Contains(err.Error(), AllowLocalTargetsEnv) {
		t.Errorf("the rejection message should explain how to explicitly opt in: %v", err)
	}
}

// TestEmailDialGuardAllowsLoopbackWhenOptedIn is the paired counter-case:
// with the explicit opt-in, delivery must work normally. Self-hosted
// intranet SMTP / local relays are very common deployments, and the guard
// must not block them wholesale.
func TestEmailDialGuardAllowsLoopbackWhenOptedIn(t *testing.T) {
	f := newFakeSMTP(t)
	cfg := emailCfg(t, f, nil)

	t.Setenv(AllowLocalTargetsEnv, "1")
	if _, err := (emailChannel{}).Send(context.Background(), cfg, singleMsg()); err != nil {
		t.Fatalf("local SMTP must be deliverable after the explicit opt-in: %v", err)
	}
	if !f.sawCommand("EHLO") {
		t.Fatal("EHLO not seen -- the session was never truly established")
	}
}
