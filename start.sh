#!/bin/sh
# ARTEX daemon start script (Linux / macOS / Docker ENTRYPOINT)
#
# Usage:
#   ./start.sh                       run in the foreground (stop with Ctrl-C)
#   nohup ./start.sh >artex.log 2>&1 &   run in the background, persist
#   ./start.sh -addr :9000           extra args are passed through to artex
#
# This script does exactly one thing: it runs artex, and when the process
# exits it looks at the exit code and decides whether to start it again.
#
#   0      user stopped it normally  -> exit the loop
#   75     program requested restart -> run again immediately (someone clicked
#          "one-click update" or "rollback" in the UI)
#   other  abnormal exit             -> restart with backoff (1->2->4... max 60s)
#
# Download, SHA256 checksum verification, and version replacement are
# deliberately NOT done here. That logic would have to be duplicated in sh
# and bat, and it is exactly the part that must never be wrong. Once a broken
# binary swaps in, this script would faithfully keep restarting it and the
# user's only recourse would be to log into the machine and fix it by hand.
# So all verification and replacement lives in Go (the selfupdate package)
# and artex handles it itself at startup; the script stays simple.
set -u

cd "$(dirname "$0")" || exit 1

BIN=./artex
[ -x "$BIN" ] || { echo "[artex] executable not found: $BIN" >&2; exit 1; }

RESTART_CODE=75
MAX_DELAY=60

child=0
stopping=0

# Forward stop signals to the artex process itself.
#
# In Docker this is essential. docker stop sends SIGTERM only to PID 1 (this
# script), not to children. Without forwarding, artex never sees the signal,
# cannot shut down gracefully, and gets force-killed with SIGKILL 10 seconds
# later, cutting off whatever it was running mid-flight.
forward() {
	stopping=1
	if [ "$child" -ne 0 ]; then
		kill -TERM "$child" 2>/dev/null || true
	fi
}
trap forward INT TERM

delay=1
while :; do
	"$BIN" "$@" &
	child=$!

	# A signal interrupts wait and makes it return a value greater than 128.
	# The child is still shutting down gracefully at that point, so wait a
	# second time to get the real exit code.
	wait "$child"
	code=$?
	if [ "$code" -gt 128 ]; then
		wait "$child"
		code=$?
	fi
	child=0

	if [ "$stopping" -eq 1 ]; then
		echo "[artex] stopped"
		exit 0
	fi

	case "$code" in
		0)
			echo "[artex] exited normally"
			exit 0
			;;
		"$RESTART_CODE")
			# Update/rollback is prepared. Running again lets artex finish
			# the version swap at startup (see selfupdate.Bootstrap).
			echo "[artex] restart requested (new version pending)..."
			delay=1
			;;
		*)
			echo "[artex] abnormal exit (code=$code), restarting in ${delay}s" >&2
			sleep "$delay"
			delay=$((delay * 2))
			[ "$delay" -gt "$MAX_DELAY" ] && delay=$MAX_DELAY
			;;
	esac
done
