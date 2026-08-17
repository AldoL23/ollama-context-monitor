#!/usr/bin/env bash
# start-transparent.sh
# Transparent mode: the monitor sits between ANY client (even `ollama run`)
# and the real Ollama server.
#
# Flow:
#   1. Stop the Ollama systemd service (which occupies :11434)
#   2. Start Ollama on :11435 (internal port)
#   3. Start ollama-context-monitor on :11434 (the "real" port for clients)
#
# Usage: ./start-transparent.sh           # normal mode
#        ./start-transparent.sh --stop   # restore Ollama as it was

set -e

DASH_PORT="${DASH_PORT:-9091}"
OLLAMA_INTERNAL_PORT="${OLLAMA_INTERNAL_PORT:-11435}"
OLLAMA_PUBLIC_PORT=11434
AUTH_TOKEN="${OLLAMA_MONITOR_AUTH_TOKEN:-}"
LOG=/tmp/monitor-transparent.log

MODE="${1:-start}"
BIN="./ollama-context-monitor"

# ─── Sanity checks ───────────────────────────────────────────────────────────
if [[ "$MODE" != "start" && "$MODE" != "--stop" && "$MODE" != "stop" ]]; then
    echo "Usage: $0 [start|--stop]"
    exit 1
fi

if [[ ! -x "$BIN" ]]; then
    echo "Cannot find $BIN. Build first: go build -o ollama-context-monitor ."
    exit 1
fi

# ─── STOP: restore systemd ───────────────────────────────────────────────────
if [[ "$MODE" == "--stop" || "$MODE" == "stop" ]]; then
    echo "↩ Restoring Ollama on :$OLLAMA_PUBLIC_PORT via systemd…"
    pkill -f ollama-context-monitor || true
    sleep 1
    pkill -f "ollama serve" || true
    sleep 1
    sudo systemctl unmask ollama 2>/dev/null || true
    sudo systemctl start ollama
    echo "✓ Ollama restarted on :$OLLAMA_PUBLIC_PORT. Verify: curl http://localhost:$OLLAMA_PUBLIC_PORT/api/tags"
    echo "  (If it does not respond, try: sudo systemctl restart ollama)"
    exit 0
fi

# ─── START: transparent setup ────────────────────────────────────────────────
echo "═══════════════════════════════════════════════"
echo "  TRANSPARENT MODE — Ollama Context Monitor"
echo "═══════════════════════════════════════════════"

# 1. Kill any running monitor
echo "[1/4] Stopping previous monitor (if any)…"
pkill -f ollama-context-monitor 2>/dev/null || true
sleep 1

# 2. Mask AND stop the Ollama systemd service
#    Mask first, then stop: if the service has Restart=always, stop alone will
#    restart it; mask prevents any automatic start.
echo "[2/4] Masking and stopping ollama service…"
if ! sudo -n systemctl mask ollama >/dev/null 2>&1; then
    echo "✗ Could not mask the ollama service. Do you have passwordless sudo?"
    exit 1
fi
sudo systemctl stop ollama 2>/dev/null || true
sleep 2
pkill -f "ollama serve" 2>/dev/null || true
sleep 2
pkill -9 -f "ollama serve" 2>/dev/null || true
sleep 2

# Verify nothing is on :11434 or :$OLLAMA_INTERNAL_PORT
for port in "$OLLAMA_PUBLIC_PORT" "$OLLAMA_INTERNAL_PORT"; do
    if ss -tlnp 2>/dev/null | grep -q ":${port} "; then
        echo "✗ Something is still using :$port. Aborting and restoring ollama."
        sudo systemctl unmask ollama 2>/dev/null || true
        sudo systemctl start ollama 2>/dev/null || true
        exit 1
    fi
done

# 3. Start Ollama on internal port
echo "[3/4] Starting Ollama on :$OLLAMA_INTERNAL_PORT…"
nohup env OLLAMA_HOST=":$OLLAMA_INTERNAL_PORT" ollama serve >> "$LOG" 2>&1 &
OLLAMA_PID=$!
sleep 3

# Verify Ollama is alive
if ! curl -sf "http://localhost:$OLLAMA_INTERNAL_PORT/api/tags" >/dev/null; then
    echo "✗ Ollama did not start on :$OLLAMA_INTERNAL_PORT. Check $LOG"
    exit 1
fi
echo "    ✓ Ollama OK on :$OLLAMA_INTERNAL_PORT"

# 4. Start the monitor on :11434, upstream :11435
echo "[4/4] Starting monitor on :$OLLAMA_PUBLIC_PORT (upstream :$OLLAMA_INTERNAL_PORT)…"
AUTH_ARGS=()
if [[ -n "$AUTH_TOKEN" ]]; then
    AUTH_ARGS+=(--auth-token "$AUTH_TOKEN")
fi
nohup "$BIN" \
    --bind ":$OLLAMA_PUBLIC_PORT" \
    --upstream "http://localhost:$OLLAMA_INTERNAL_PORT" \
    --dashboard "127.0.0.1:$DASH_PORT" \
    "${AUTH_ARGS[@]}" \
    >> "$LOG" 2>&1 &
MON_PID=$!
sleep 2

if ! ss -tlnp | grep -q ":$OLLAMA_PUBLIC_PORT "; then
    echo "✗ Monitor did not start on :$OLLAMA_PUBLIC_PORT. Check $LOG"
    kill $OLLAMA_PID 2>/dev/null || true
    sudo systemctl unmask ollama 2>/dev/null || true
    sudo systemctl start ollama 2>/dev/null || true
    exit 1
fi

echo
echo "✓ All OK"
echo "  Real Ollama    : http://localhost:$OLLAMA_INTERNAL_PORT (internal)"
echo "  Monitor proxy  : http://localhost:$OLLAMA_PUBLIC_PORT  ← use this"
echo "  Dashboard      : http://127.0.0.1:$DASH_PORT"
echo
echo "  The authentication token will be shown on startup."
echo "  You can now run:"
echo "    ollama run ministral-3:8b"
echo "  and EVERYTHING will be measured in the dashboard."
echo
echo "To restore:      $0 --stop"
echo "Full log:        $LOG"
echo "Monitor PID:     $MON_PID (save this PID to stop it)"
