#!/usr/bin/env bash
# start-proxy.sh
# Starts ollama-context-monitor in proxy mode WITHOUT manipulating systemd.
#
# Usage:
#   ./start-proxy.sh
#   ./start-proxy.sh --upstream http://192.168.1.100:11434
#   PROXY_PORT=8080 DASH_PORT=8081 ./start-proxy.sh
#   OLLAMA_MONITOR_AUTH_TOKEN=my-token ./start-proxy.sh

set -e

PROXY_PORT="${PROXY_PORT:-9090}"
DASH_PORT="${DASH_PORT:-9091}"
UPSTREAM="${UPSTREAM:-http://localhost:11434}"
DEFAULT_CONTEXT_LENGTH="${DEFAULT_CONTEXT_LENGTH:-4096}"
AUTH_TOKEN="${OLLAMA_MONITOR_AUTH_TOKEN:-}"
BIN="./ollama-context-monitor"

# Verify Ollama responds on upstream
if ! curl -sf "${UPSTREAM}/api/tags" >/dev/null 2>&1; then
    echo "⚠ Could not contact Ollama at ${UPSTREAM}"
    echo "   Make sure Ollama is running: ollama serve"
    exit 1
fi

# Compile if binary does not exist
if [[ ! -x "$BIN" ]]; then
    echo "🔨 Building $BIN…"
    go build -o "$BIN" .
fi

echo "═══════════════════════════════════════════════"
echo "  OLLAMA CONTEXT MONITOR — PROXY MODE"
echo "═══════════════════════════════════════════════"
echo "  Proxy:     http://127.0.0.1:${PROXY_PORT}"
echo "  Upstream:  ${UPSTREAM}"
echo "  Dashboard: http://127.0.0.1:${DASH_PORT}"
echo "═══════════════════════════════════════════════"
echo ""
echo "Point your clients to http://127.0.0.1:${PROXY_PORT}"
echo "The authentication token will be shown on startup."
echo "Examples:"
echo "  curl -H \"Authorization: Bearer <TOKEN>\" http://127.0.0.1:${PROXY_PORT}/api/generate -d '{\"model\":\"llama3.2\",\"prompt\":\"hello\"}'"
echo "  OLLAMA_HOST=http://127.0.0.1:${PROXY_PORT} ollama run llama3.2"
echo ""

AUTH_ARGS=()
if [[ -n "$AUTH_TOKEN" ]]; then
    AUTH_ARGS+=(--auth-token "$AUTH_TOKEN")
fi

exec "$BIN" \
    --bind "127.0.0.1:${PROXY_PORT}" \
    --upstream "$UPSTREAM" \
    --dashboard "127.0.0.1:${DASH_PORT}" \
    --default-context-length "$DEFAULT_CONTEXT_LENGTH" \
    "${AUTH_ARGS[@]}"
