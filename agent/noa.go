package agent

import (
	"log"
	"path/filepath"

	"github.com/Autumn-27/norma/agentcore"
	"github.com/Autumn-27/norma/noaadapter"
)

// noaWarn returns a diagnostics sink tagging non-fatal noa messages with the
// session, routed through the package logger (agents have no per-instance one).
func noaWarn(session string) func(string) {
	return func(msg string) { log.Printf("[noa] %s: %s", session, msg) }
}

// noa is the "model-driven context compaction" mechanism introduced in norma
// v0.4.0, exposed as a platform experiment that users toggle in system settings.
// It is mutually exclusive with the built-in compaction: noaadapter.Enable is the
// single entry point that attaches the context take-over (Compactor), the Compress
// tool, and three resident prompt sections in one shot; not calling Enable means
// it is off (built-in compaction keeps working as usual). The toggle is resolved
// by the noaEnabledFn injected into each agent and read once per run, so flipping
// it only affects runs started afterwards — no agent rebuild needed.

// enableNoa wires noa into opts when the resolver reports it enabled. archiveRoot
// is the persistence base directory for compaction source text (the global
// workDir; every agent lands under <workDir>/noa instead of scattering archives
// across task/intent dirs), and sessionID names the archive subdirectory beneath
// it (globally unique, so no clashes within one base dir).
//
// noa is experimental: a wiring failure must never interrupt the real task. On
// error it is reported via onWarn and falls back to built-in compaction.
// On success opts.Compaction is cleared so agentcore doesn't warn about
// "two context managers set at once".
func enableNoa(opts *agentcore.Options, enabled func() bool, archiveRoot, sessionID string, onWarn func(string)) {
	if enabled == nil || !enabled() {
		return
	}
	if opts.OnWarn == nil {
		opts.OnWarn = onWarn
	}
	if err := noaadapter.Enable(opts, noaadapter.Options{
		ArchiveBaseDir: filepath.Join(archiveRoot, "noa"),
		SessionID:      sessionID,
		OnWarn:         onWarn,
	}); err != nil {
		if onWarn != nil {
			onWarn("noa compaction failed to enable, falling back to built-in compaction: " + err.Error())
		}
		return
	}
	// The Compactor supersedes Compaction, but agentcore warns on every call when
	// both are set; clear it explicitly.
	opts.Compaction = nil
}
