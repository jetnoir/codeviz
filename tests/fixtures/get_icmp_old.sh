#!/bin/bash
# Fetch an older lwIP icmp.c (2.1.0) beside the 2.2.0 checkout, for the source-diff example. Prints the path.
set -e
L=~/icmpviz/lwip; O=~/icmpviz/old; mkdir -p "$O"
if [ ! -s "$O/icmp.c" ]; then
  git -C "$L" fetch -q --depth 1 origin tag STABLE-2_1_0_RELEASE
  git -C "$L" show STABLE-2_1_0_RELEASE:src/core/ipv4/icmp.c > "$O/icmp.c"
fi
diff <(cat "$O/icmp.c") "$L/src/core/ipv4/icmp.c" | grep -c '^[<>]' || true
echo "$O/icmp.c"
