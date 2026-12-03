// Package selfupdate implements ARTEX's one-click page update: pull the new
// binary from a GitHub Release, verify, stage it, and atomically swap it in
// on the next start.
//
// Overall split (see start.sh / start.bat):
//
//	launch script = dumb daemon loop, only "restart per exit code after the process exits"
//	this package  = all the error-prone logic (download / SHA256 verify / smoke / swap / rollback on failure)
//
// The swap lives in Go rather than the script because SHA256 verification and
// the smoke test would need two implementations across sh and bat (sha256sum /
// shasum / certutil), and this is exactly the step that must not go wrong —
// swap in a binary that cannot run and the daemon faithfully relaunches it
// forever, leaving the user to rescue the machine by hand.
//
// A complete upgrade spans three process starts:
//
//	① old server receives /api/update/apply → download+verify → stage artex.new → exit 75
//	② script relaunches the old binary → Bootstrap finds artex.new → verify+smoke → swap → exit 75
//	③ script relaunches, now the new binary → Bootstrap records one attempt → clears the marker after a successful start
//
// Any failed step falls back to the old version: in ② a failed verification
// deletes the staged file and keeps running the old version; in ③ three
// consecutive deaths before the marker is cleared (crashes on boot) trigger
// an automatic swap back to artex.old.
package selfupdate

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

// ExitRestart is the "daemon, relaunch me" exit code (EX_TEMPFAIL). The launch
// script reruns immediately on it without counting crash backoff. 0 means a
// normal user stop (the script exits its loop); anything else counts as a
// crash.
const ExitRestart = 75

// maxAttempts is the number of launch attempts allowed after a swap. Each
// start of the new version increments the count; surviving settleDelay clears
// the marker. maxAttempts consecutive crashes mean the new version simply
// cannot boot: automatic rollback.
const maxAttempts = 3

// Paths is every file involved in one upgrade, all anchored under **the
// executable's directory**. CWD is deliberately not used: when run as a
// service the working directory may be / or anything else, and staging via
// CWD would drop the staged files somewhere else, breaking the swap outright.
type Paths struct {
	Dir     string // directory holding the executable
	Current string // currently running binary   artex      / artex.exe
	New     string // staged new version         artex.new  / artex.new.exe
	Sum     string // new version's sha256 (hex) artex.new.sha256 / artex.new.exe.sha256
	Old     string // old version backed up before the swap  artex.old  / artex.old.exe
	Marker  string // upgrade state marker       artex.upgrade.json
}

// ResolvePaths derives all upgrade paths from the current executable.
//
// On Windows .new/.old must also carry the .exe suffix, or the smoke test and
// post-swap execution both fail, so the suffix is stripped first and then
// re-appended, keeping the two platforms' naming symmetric.
func ResolvePaths() (Paths, error) {
	exe, err := os.Executable()
	if err != nil {
		return Paths{}, fmt.Errorf("failed to locate the executable: %w", err)
	}
	if resolved, err := filepath.EvalSymlinks(exe); err == nil {
		exe = resolved
	}
	dir := filepath.Dir(exe)
	name := filepath.Base(exe)
	ext := filepath.Ext(name) // ".exe" on Windows, usually empty on Unix
	stem := strings.TrimSuffix(name, ext)

	join := func(suffix string) string { return filepath.Join(dir, stem+suffix+ext) }
	return Paths{
		Dir:     dir,
		Current: exe,
		New:     join(".new"),
		Sum:     join(".new") + ".sha256",
		Old:     join(".old"),
		Marker:  filepath.Join(dir, stem+".upgrade.json"),
	}, nil
}

// marker records one swap's progress, used to trigger automatic rollback when
// the new version cannot boot.
type marker struct {
	From     string `json:"from"`     // version before the upgrade
	To       string `json:"to"`       // target version
	Attempts int    `json:"attempts"` // launch attempts since the swap
	StagedAt int64  `json:"staged_at"`
}

func readMarker(path string) (marker, bool) {
	b, err := os.ReadFile(path)
	if err != nil {
		return marker{}, false
	}
	var m marker
	if json.Unmarshal(b, &m) != nil {
		return marker{}, false
	}
	return m, true
}

func writeMarker(path string, m marker) error {
	b, err := json.MarshalIndent(m, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(path, b, 0o644)
}

// cleanStaged removes the staged files. Swap success, verification failure,
// and user cancel all go through it, so a leftover artex.new is not retried
// on the next start.
func cleanStaged(p Paths) {
	_ = os.Remove(p.New)
	_ = os.Remove(p.Sum)
}

// CompareVersions compares two version strings, returning -1/0/1 (a<b /
// a==b / a>b). ok=false means at least one side is not a comparable version
// (e.g. a local dev build's "dev", or "0.3.7-2-gabc1234-dirty" from git
// describe); the caller must then disable one-click update, or it would
// "upgrade" a work-in-progress build to a release and overwrite uncommitted
// changes.
func CompareVersions(a, b string) (int, bool) {
	av, aok := parseVersion(a)
	bv, bok := parseVersion(b)
	if !aok || !bok {
		return 0, false
	}
	for i := range 3 {
		if av[i] != bv[i] {
			if av[i] < bv[i] {
				return -1, true
			}
			return 1, true
		}
	}
	return 0, true
}

// parseVersion parses a "v0.3.7" / "0.3.7" version into [3]int.
//
// Only a clean three-part form is accepted: on non-tag builds build.sh uses
// git describe to produce suffixed versions like "0.3.7-2-gabc1234", which
// must be judged incomparable rather than treated as 0.3.7 — otherwise a dev
// build is misjudged as "already latest" or overwritten by a release.
func parseVersion(s string) ([3]int, bool) {
	s = strings.TrimSpace(s)
	s = strings.TrimPrefix(s, "v")
	if s == "" {
		return [3]int{}, false
	}
	parts := strings.Split(s, ".")
	if len(parts) != 3 {
		return [3]int{}, false
	}
	var out [3]int
	for i, p := range parts {
		n, err := strconv.Atoi(p)
		if err != nil || n < 0 {
			return [3]int{}, false
		}
		out[i] = n
	}
	return out, true
}

// InDocker reports whether the process runs inside a container. Under Docker
// a swap writes to the container's writable layer, and `docker compose up -d`
// rebuilding the container reverts to the image's bundled version — expected
// behavior (the user is pulling a fresh image at that point), but the
// frontend needs to be able to explain it.
func InDocker() bool {
	if _, err := os.Stat("/.dockerenv"); err == nil {
		return true
	}
	b, err := os.ReadFile("/proc/1/cgroup")
	if err != nil {
		return false
	}
	s := string(b)
	return strings.Contains(s, "docker") || strings.Contains(s, "containerd")
}
