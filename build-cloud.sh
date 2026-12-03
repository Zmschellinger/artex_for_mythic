#!/usr/bin/env bash
set -euo pipefail

# 1. Install frontend (Next.js) dependencies and build the static export
echo "[*] Building Frontend..."
cd web
npm ci
npm run build:static
cd ..

# 2. Copy the built frontend assets to where Go can embed them
echo "[*] Copying static assets..."
mkdir -p server/webui/dist
cp -r web/out/* server/webui/dist/

# 3. Compile the single Go binary (embedui tag required)
echo "[*] Compiling Go Backend..."
CGO_ENABLED=0 go build -tags embedui -o artex ./cmd/artex

echo "[+] Build Completed successfully!"
