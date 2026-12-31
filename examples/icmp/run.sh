#!/bin/bash
# The original worked example: lwIP's icmp.c at -O0 and -O2, with the hand-written tour and security lens.
set -e
L=~/icmpviz/lwip
[ -d "$L" ] || git clone -q --depth 1 --branch STABLE-2_2_0_RELEASE https://github.com/lwip-tcpip/lwip.git "$L"
[ -f "$L/contrib/examples/example_app/lwipcfg.h" ] || cp "$L/contrib/examples/example_app/lwipcfg.h.example" "$L/contrib/examples/example_app/lwipcfg.h"
python3 -I /mnt/d/codeviz/codeviz.py source "$L/src/core/ipv4/icmp.c" --cwd "$L" --extras /mnt/d/codeviz/examples/icmp/extras.json --out /mnt/d/codeviz/out/icmp -- \
  -fno-stack-protector -fcf-protection=none -fno-asynchronous-unwind-tables \
  -I src/include -I contrib/ports/unix/port/include -I contrib/examples/example_app
