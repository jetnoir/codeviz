#!/bin/bash
# codeviz tests. Run in WSL:  bash /mnt/d/codeviz/tests/run_tests.sh
# Prints ALL GREEN and exits 0 only if everything passes. Does not run Ghidra (uses a saved export).
cd "$(dirname "$0")/.." || exit 1
CV="python3 -I codeviz.py"
T="$(mktemp -d)"; trap 'rm -rf "$T"' EXIT
fail=0
ok()  { echo "  ok    $1"; }
bad() { echo "  FAIL  $1"; fail=1; }

echo "1. unit tests"
python3 -I tests/unit_tests.py && ok "lexer, function finder, classifier" || bad "unit tests"

echo "2. fails loudly"
$CV source /nonexistent.c >/dev/null 2>&1; [ $? -eq 2 ] && ok "missing file -> exit 2" || bad "missing file should exit 2"
printf 'int f( { syntax error\n' > "$T/broken.c"
$CV source "$T/broken.c" --out "$T/o1" >/dev/null 2>&1; [ $? -eq 1 ] && ok "compile error -> exit 1" || bad "compile error should exit 1"
printf '#define X 1\n' > "$T/empty.c"
$CV source "$T/empty.c" --out "$T/o2" >/dev/null 2>&1; [ $? -ne 0 ] && ok "no code -> non-zero" || bad "no code should fail"
[ ! -e "$T/o1/index.html" ] && [ ! -e "$T/o2/index.html" ] && ok "no page written on failure" || bad "wrote a page despite failing"

echo "3. a small fresh C file"
cat > "$T/demo.c" <<'EOF'
#include <string.h>
/* copy a name */
static int helper(int a) { return a * 3 + 1; }

int copy_name(char *dst, const char *src, int n)
{
  int i;
  for (i = 0; i < n; i++) {
    dst[i] = src[i];   /* a loop */
  }
#if 0
  dst[0] = 'x';
#endif
  strcpy(dst, src);
  return helper(n);
}
EOF
$CV source "$T/demo.c" --out "$T/demo" > "$T/log" 2>&1 && python3 -I tests/check_data.py "$T/demo/data.json" demo && ok "demo.c" || { bad "demo.c"; cat "$T/log"; }

echo "4. icmp.c parity with the original hand-built data"
if [ -d ~/icmpviz/lwip ] && [ -f /mnt/d/icmp_viz/build/data.json ]; then
  bash examples/icmp/run.sh > "$T/log" 2>&1 && python3 -I tests/parity_icmp.py /mnt/d/icmp_viz/build/data.json out/icmp/data.json | head -2 | sed 's/^/        /' \
    && python3 -I tests/parity_icmp.py /mnt/d/icmp_viz/build/data.json out/icmp/data.json >/dev/null && ok "icmp parity" || { bad "icmp parity"; cat "$T/log"; }
else echo "  skip  (lwIP checkout or original data not present)"; fi

echo "5. binary backend on a saved Ghidra export"
if [ -f out/ping/ghidra.json ] && [ -f /usr/bin/ping ]; then
  $CV binary /usr/bin/ping --reuse out/ping/ghidra.json --out "$T/ping" > "$T/log" 2>&1 && python3 -I tests/check_data.py "$T/ping/data.json" binary && ok "ping (stripped)" || { bad "ping"; cat "$T/log"; }
  cp /usr/bin/ls "$T/other"; $CV binary "$T/other" --reuse out/ping/ghidra.json --out "$T/o3" >/dev/null 2>&1; [ $? -ne 0 ] && ok "export for a different file is refused" || bad "sha mismatch not caught"
else echo "  skip  (no saved export; make one with: codeviz.py binary /usr/bin/ping --keep out/ping/ghidra.json)"; fi

echo "6. diff mode"
cat > "$T/old.c" <<'EOF'
int keep(int a) { return a + 1; }
int fix(char *d, const char *s, int n) {
  for (int i = 0; i < n; i++) d[i] = s[i];
  return n;
}
int gone(int a) { return a * 7; }
EOF
cat > "$T/new.c" <<'EOF'
int keep(int a) { return a + 1; }
int fix(char *d, const char *s, int n) {
  if (n > 16) return -1;   /* the fix */
  for (int i = 0; i < n; i++) d[i] = s[i];
  return n;
}
int fresh(int a) { return a - 3; }
EOF
$CV diff source "$T/old.c" "$T/new.c" --out "$T/d1" > "$T/log" 2>&1 && python3 -I tests/check_data.py "$T/d1/data.json" srcdiff && ok "source diff: fix found, keep untouched, added/removed seen" || { bad "source diff"; cat "$T/log"; }
$CV diff source "$T/new.c" "$T/new.c" --out "$T/d2" > "$T/log" 2>&1 && grep -q "3 unchanged, 0 changed, 0 added, 0 removed" "$T/log" && ok "a file against itself: nothing changed" || { bad "self diff"; cat "$T/log"; }
P=tests/fixtures/pair
if [ -f $P/v1.ghidra.json ] && [ -f $P/v2.ghidra.json ]; then
  $CV diff binary $P/v1 $P/v2 --reuse-old $P/v1.ghidra.json --reuse-new $P/v2.ghidra.json --out "$T/d3" > "$T/log" 2>&1     && python3 -I tests/check_diff.py "$T/d3/data.json" $P/truth_v1.txt $P/truth_v2.txt | sed 's/^/        /'     && python3 -I tests/check_diff.py "$T/d3/data.json" $P/truth_v1.txt $P/truth_v2.txt > /dev/null && ok "stripped binary diff matches ground truth" || { bad "binary diff"; cat "$T/log"; }
  $CV diff binary $P/v1 $P/v1 --reuse-old $P/v1.ghidra.json --reuse-new $P/v1.ghidra.json --out "$T/d4" > "$T/log" 2>&1 && grep -q " 0 changed, 0 added, 0 removed" "$T/log" && ok "a binary against itself: nothing changed" || { bad "binary self diff"; cat "$T/log"; }
else echo "  skip  (no saved exports; run examples/diffs.sh once)"; fi

echo "7. Python API and HTTP API"
python3 -I tests/api_tests.py > "$T/log" 2>&1 && ok "$(grep -c "  ok " "$T/log") API checks" || { bad "API"; grep -v "^codeviz:" "$T/log"; }

echo
[ $fail -eq 0 ] && echo "ALL GREEN" || { echo "SOME TESTS FAILED"; exit 1; }
