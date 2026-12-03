#!/usr/bin/env bash
set -euo pipefail

# Render assigns the PORT environment variable arbitrarily, so pass it as an
# argument to start the app on that port. Default execution and skill/data
# paths are unchanged.
: "${PORT:?the PORT environment variable must be set}"
echo "[*] Starting ARTEX Server on port :$PORT"
exec ./artex -addr ":$PORT"
