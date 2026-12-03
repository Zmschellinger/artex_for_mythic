package server

import (
	"time"

	"github.com/Autumn-27/artex/agent"
	"github.com/Autumn-27/artex/db"
)

// Server-side resolution of the retry policy; see the LLM retry design doc. Of the
// five layers:
//   - connection setup / empty response / same-provider safe window "follow the
//     endpoint": each LLM config can override the global default (a profile field
//     left empty inherits the global; if the global is unset too, the built-in
//     default applies);
//   - circuit breaker / intent re-run are process-wide, one copy globally.
//
// The global policy is one DB settings row read per call; call sites are all
// low-frequency paths (building a provider, work wrap-up, saving config), so
// another cache layer isn't worth it. Circuit-breaker parameters are the
// exception -- they are read on every failure-path pass, so applyRetryPolicy
// pushes them into the Registry to hold.

// retryPolicy reads the global policy; a nil DB yields the zero policy (all
// layers on their built-in defaults).
func (s *Server) retryPolicy() db.LLMRetryPolicy {
	if s.m == nil || s.m.pg == nil {
		return db.LLMRetryPolicy{}
	}
	return s.m.pg.LLMRetryPolicy()
}

// resolveRetry layers one profile's override on top of the global policy and
// converts the result into the form agent.Config carries. Rules combine field by
// field, so a profile that only pins an interval still inherits the global count.
func resolveRetry(o db.RetryOverride, pol db.LLMRetryPolicy) agent.RetryConfig {
	connect := o.Connect.Or(pol.Connect)
	empty := o.Empty.Or(pol.Empty)
	stream := o.Stream.Or(pol.Stream)
	return agent.RetryConfig{
		// Attempt counts keep their raw "0 = default / negative = off" semantics
		// here: the SDK's MaxRetries / EmptyResponseRetries are exactly
		// isomorphic, so leave parsing to them.
		ConnectAttempts: connect.Attempts, ConnectInterval: connect.Interval(),
		EmptyAttempts: empty.Attempts, EmptyInterval: empty.Interval(),
		StreamAttempts: stream.Attempts, StreamInterval: stream.Interval(),
	}
}

// applyProfileRetry fills cfg.Retry for a profile read from the DB.
func (s *Server) applyProfileRetry(cfg *agent.Config, p *db.LLMProfile) {
	if p == nil {
		return
	}
	cfg.Retry = resolveRetry(p.Retry, s.retryPolicy())
}

// Circuit-breaker (failover cooldown) defaults, identical to llmpool's built-ins
// -- overridden here only when the user configured a value. Intent re-run
// defaults live in engine.go's modelErrorRetries / modelErrorRetryBackoff.

// applyRetryPolicy pushes the process-wide layers of the policy into the objects
// that consume them on a hot path: the circuit-breaker registry. Called at
// startup and whenever the policy is saved.
func (s *Server) applyRetryPolicy() {
	pol := s.retryPolicy()
	if s.llmHealth != nil {
		s.llmHealth.SetPolicy(pol.Breaker.Attempts, pol.Breaker.Interval())
	}
}

// modelErrorRetryPolicy resolves the intent-level replay knobs (layer ⑤): how
// many times a model_error work is re-run and how long to back off between runs.
func (e *Engine) modelErrorRetryPolicy() (retries int, backoff time.Duration) {
	retries, backoff = modelErrorRetries, modelErrorRetryBackoff
	if e == nil || e.m == nil || e.m.pg == nil {
		return retries, backoff
	}
	rule := e.m.pg.LLMRetryPolicy().Intent
	if rule.Attempts != 0 {
		retries = max(rule.Attempts, 0)
	}
	if d := rule.Interval(); d > 0 {
		backoff = d
	}
	return retries, backoff
}

// emptyTurnNudgeLimit resolves how many empty-turn continuations one work may
// inject (see steerHooks.Stop). It deliberately reuses layer ②'s knob, "empty
// response retries": the two are two remedies for the same thing. The SDK layer
// handles "not a single content block", by resending the exact same request;
// this one handles "only thinking, neither body nor tool calls", by appending an
// instruction so the model continues with the thinking it already produced
// (resending verbatim is pointless for an empty turn dictated by the context's
// shape). The emptiness criteria differ because the SDK asks "did anything get
// yielded", and thinking deltas are themselves events -- but a user configuring
// "retry empty responses N times" means "if the model produced nothing
// substantial, try again", and one shared count is what matches that mental
// model.
//
// Reads the global policy rather than a profile override: a run may switch
// profiles mid-flight due to failover, and this is the total budget gate for the
// whole intent -- it must not change with the endpoint. Semantics are isomorphic
// to the SDK's emptyRetries(): 0 = the default defaultEmptyTurnNudges; -1
// (negative) = disable empty-turn continuation; >0 = use the value.
func (e *Engine) emptyTurnNudgeLimit() int {
	if e == nil || e.m == nil || e.m.pg == nil {
		return defaultEmptyTurnNudges
	}
	switch n := e.m.pg.LLMRetryPolicy().Empty.Attempts; {
	case n == 0:
		return defaultEmptyTurnNudges
	case n < 0:
		return 0
	default:
		return n
	}
}
