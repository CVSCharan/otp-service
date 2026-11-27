#!/usr/bin/env bash
set -euo pipefail

ROOT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
cd "$ROOT_DIR"

if [ -f .env ]; then
  set -a
  source .env
  set +a
fi

if [ -d "/Volumes/CVS Sandisk 1TB SkyBlue/go-workspace" ]; then
  mkdir -p "/Volumes/CVS Sandisk 1TB SkyBlue/go-workspace/tmp"
  export GOPATH="/Volumes/CVS Sandisk 1TB SkyBlue/go-workspace"
  export GOMODCACHE="/Volumes/CVS Sandisk 1TB SkyBlue/go-workspace/pkg/mod"
  export GOCACHE="/Volumes/CVS Sandisk 1TB SkyBlue/go-workspace/cache"
  export GOTMPDIR="/Volumes/CVS Sandisk 1TB SkyBlue/go-workspace/tmp"
fi

CONFIG_FILE="config.toml"
if [ -f config.local.toml ]; then
  CONFIG_FILE="config.local.toml"
fi

MODE="${1:-both}"

run_backend() {
  echo "[backend] Starting Go server with $CONFIG_FILE..."
  exec go run ./cmd/otpgateway --config "$CONFIG_FILE"
}

if [ "$MODE" = "backend" ]; then
  run_backend
fi

SERVER_PORT="${SERVER_PORT:-3000}"
VITE_PORT="${VITE_PORT:-5173}"
export SERVER_PORT VITE_PORT

echo "[dev] Starting Go backend ($CONFIG_FILE on :$SERVER_PORT) + Vite frontend (http://localhost:$VITE_PORT/admin/)..."
go run ./cmd/otpgateway --config "$CONFIG_FILE" &
BACK_PID=$!

cleanup() {
  kill "$BACK_PID" 2>/dev/null || true
}
trap cleanup EXIT INT TERM

(cd web && npm run dev)
