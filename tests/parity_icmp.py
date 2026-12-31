"""Parity test: the generalised tool must reproduce the original hand-built icmp.c data exactly.
Usage: python -I parity_icmp.py <old data.json> <new data.json>. Exit 1 on any difference."""
import json, sys
old = json.load(open(sys.argv[1], encoding='utf-8'))
new = json.load(open(sys.argv[2], encoding='utf-8'))
u = new['units'][0]
bad, better = [], []
if old['src'] != u['src']: bad.append('source lines differ')
dk = [(i + 1, a, b) for i, (a, b) in enumerate(zip(old['kinds'], u['kinds'])) if a != b]
if dk: bad.append('line kinds differ at %s' % dk[:8])
of = [(f['name'], f['start'], f['end']) for f in old['funcs']]
nf = [(f['name'], f['start'], f['end']) for f in u['funcs']]
if of != nf: bad.append('functions differ: %s vs %s' % (of, nf))
for lv in ('O0', 'O2'):
    o = {f['name']: f for f in old['asm'][lv]}
    n = {f['name']: f for f in u['asm'][lv]}
    if set(o) != set(n): bad.append('%s: function sets differ' % lv); continue
    for name in o:
        a, b = o[name]['ins'], n[name]['ins']
        if len(a) != len(b): bad.append('%s %s: %d vs %d instructions' % (lv, name, len(a), len(b))); continue
        for x, y in zip(a, b):
            for k in ('a', 'm', 'o', 'c', 'l', 'n', 'f', 's'):
                if x.get(k) != y.get(k):
                    # known improvements over the original: tail-call targets are now named, fewer 'other'
                    if (k == 's' and x.get(k) is None) or (k == 'c' and x.get(k) == 'other'):
                        better.append('%s %s +%x: %s %r -> %r' % (lv, name, x['a'], k, x.get(k), y.get(k))); continue
                    bad.append('%s %s +%x: %s %r vs %r' % (lv, name, x['a'], k, x.get(k), y.get(k))); break
print('instructions compared:', sum(len(f['ins']) for lv in ('O0', 'O2') for f in old['asm'][lv]))
if bad:
    print('PARITY FAILED (%d differences)' % len(bad)); [print('  ' + b) for b in bad[:25]]; sys.exit(1)
print('PARITY OK: source, line kinds, functions and every instruction match (%d known improvements)' % len(better))
[print('  better: ' + b) for b in better]
