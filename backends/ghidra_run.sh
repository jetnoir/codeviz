#!/bin/bash
# Run Ghidra headless on one binary with CodevizExport. Usage: ghidra_run.sh <binary> <out.json> [max]
# Copies the binary into a fresh work dir first (never analyses in place). Fails loudly.
set -euo pipefail
BIN="$1"; OUT="$2"; MAX="${3:-}"
GH="${GHIDRA_INSTALL_DIR:-/opt/ghidra}"
HERE="$(cd "$(dirname "$0")/.." && pwd)"
[ -x "$GH/support/analyzeHeadless" ] || { echo "codeviz: Ghidra not found at $GH (set GHIDRA_INSTALL_DIR)" >&2; exit 2; }
[ -f "$BIN" ] || { echo "codeviz: no such binary: $BIN" >&2; exit 2; }
WORK="$(mktemp -d "${TMPDIR:-/tmp}/codeviz_gh.XXXXXX")"
trap 'rm -rf "$WORK"' EXIT
cp "$BIN" "$WORK/$(basename "$BIN")"
LOG="$WORK/run.log"
ARGS=("out=$OUT"); [ -n "$MAX" ] && ARGS+=("max=$MAX")
"$GH/support/analyzeHeadless" "$WORK" proj -import "$WORK/$(basename "$BIN")" \
    -scriptPath "$HERE/ghidra" -postScript CodevizExport.java "${ARGS[@]}" -deleteProject \
    -analysisTimeoutPerFile 900 > "$LOG" 2>&1 || { tail -30 "$LOG" >&2; exit 1; }
grep -h "codeviz:" "$LOG" || true
if grep -qE "SCRIPT ERROR|Script execution failed|ERROR Abort" "$LOG"; then
  grep -E "SCRIPT ERROR|Exception|error:" "$LOG" | head -20 >&2; exit 1
fi
[ -s "$OUT" ] || { echo "codeviz: Ghidra produced no output" >&2; tail -20 "$LOG" >&2; exit 1; }
