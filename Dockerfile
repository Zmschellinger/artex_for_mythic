# syntax=docker/dockerfile:1
#
# Runtime-only image (nothing is compiled inside): installs the operational
# tools and places a **prebuilt Linux single binary**. The binaries job in CI
# cross-compiles it (pure Go, no QEMU) and leaves it at
# dist/<TARGETARCH>/artex in the build context per target architecture. This
# way, in multi-arch builds arm64 only needs the apt layers emulated and
# Next/Go compilation is never emulated, which is much faster.
#
# To build the image manually locally, prepare the binary yourself first:
#   cd web && npm run build:static && cd ..
#   mkdir -p server/webui && cp -r web/out server/webui/dist
#   CGO_ENABLED=0 GOARCH=amd64 go build -tags embedui -o dist/amd64/artex ./cmd/artex
#   docker build -t artex:local .
FROM python:3.12-slim-bookworm
ARG TARGETARCH
# Operational tools: ripgrep / curl / vim plus a bundle of commonly used recon
# tools (add/remove as needed). Node 20.x comes from NodeSource: bookworm's
# default apt nodejs is 18 and Playwright requires >=20.
RUN apt-get update && apt-get install -y --no-install-recommends \
      ca-certificates ripgrep curl wget vim git jq unzip \
      dnsutils iputils-ping netcat-openbsd inetutils-telnet whois nmap \
    && curl -fsSL https://deb.nodesource.com/setup_20.x | bash - \
    && apt-get install -y --no-install-recommends nodejs \
    && rm -rf /var/lib/apt/lists/*
# Pre-install the Playwright MCP and CLI globally (so nothing downloads from
# the network at runtime).
# @playwright/mcp: the browser MCP runs directly as `npx @playwright/mcp`
# (globally installed already; no -y/@latest needed).
# @playwright/cli: provides playwright-cli; verify it runs with --help after
# installation.
# Then install playwright (browser management) and pre-install chromium and
# its system dependencies with --with-deps. The in-container MCP/CLI are
# ready on first start, and no browser is downloaded over the network.
RUN npm install -g @playwright/mcp@latest @playwright/cli@latest playwright@latest \
    && playwright-cli --help \
    && playwright install --with-deps chromium \
    && rm -rf /var/lib/apt/lists/*
WORKDIR /app
# the prebuilt binary for this architecture (dist/amd64/artex or dist/arm64/artex)
COPY dist/${TARGETARCH}/artex /app/artex
# Supervised start script: decides whether to restart the process based on its
# exit code, and the UI's one-click update completes the swap through it. The
# script also forwards SIGTERM to artex: docker stop signals only PID 1, so
# without forwarding artex never sees the signal, cannot shut down gracefully,
# and gets force-killed with SIGKILL 10 seconds later.
COPY start.sh /app/start.sh
RUN chmod +x /app/artex /app/start.sh
COPY skills/ /app/skills/
# persistence point for data/ (SQLite + jwt.key)
VOLUME ["/app/data"]
EXPOSE 8787 8788
ENTRYPOINT ["/app/start.sh"]
CMD ["-addr", ":8787", "-proxy", ":8788"]
