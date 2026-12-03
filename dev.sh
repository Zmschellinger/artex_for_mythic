#!/usr/bin/env bash
# Dev mode: runs the backend (127.0.0.1:8787) + traffic proxy (:8788) together
# with the frontend next dev server (:5173). The frontend's /api is reverse
# proxied to the backend. Ctrl-C stops everything.
#
# For the single-binary (frontend embedded) flow, see the "single binary"
# section of the README — it does not use this script.
set -euo pipefail
cd "$(dirname "$0")"

# On exit, kill every child process in this process group (backend + frontend).
cleanup() { kill 0 2>/dev/null || true; }
trap cleanup EXIT INT TERM

# Backend (plain go run, frontend not embedded). The concurrent worker-agent
# count is configured in "System Settings".
go run ./cmd/artex -addr 127.0.0.1:8787 -proxy 127.0.0.1:8788 &

# Frontend hot reload (Next dev server; /api reverse proxies to :8787).
( cd web && npm run dev ) &

echo "[dev] backend :8787 / proxy :8788 / frontend http://localhost:5173  (Ctrl-C to stop)"
wait
