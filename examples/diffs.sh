#!/bin/bash
# The two diff examples. Ghidra exports are kept in tests/fixtures/pair so reruns are fast.
set -e
cd /mnt/d/codeviz
L=~/icmpviz/lwip
OLD="$(bash tests/fixtures/get_icmp_old.sh | tail -1)"
python3 -I codeviz.py diff source "$OLD" "$L/src/core/ipv4/icmp.c" --cwd "$L" --old-label "icmp.c (lwIP 2.1.0)" --new-label "icmp.c (lwIP 2.2.0)" \
  --name icmp_diff --out out/icmp_diff -- \
  -fno-stack-protector -fcf-protection=none -fno-asynchronous-unwind-tables \
  -I src/include -I contrib/ports/unix/port/include -I contrib/examples/example_app
P=tests/fixtures/pair
[ -f $P/v1 ] || bash tests/fixtures/make_pair.sh
if [ -f $P/v1.ghidra.json ] && [ -f $P/v2.ghidra.json ]; then R="--reuse-old $P/v1.ghidra.json --reuse-new $P/v2.ghidra.json"
else R="--keep-old $P/v1.ghidra.json --keep-new $P/v2.ghidra.json"; fi
python3 -I codeviz.py diff binary $P/v1 $P/v2 $R --old-label "demo v1 (stripped)" --new-label "demo v2 (stripped)" --name pair_diff --out out/pair_diff
