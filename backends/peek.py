"""Quick look at a CodevizExport json: sizes and how many instructions get a line."""
import json, sys
d = json.load(open(sys.argv[1], encoding='utf-8'))
print({k: d[k] for k in ('program', 'language', 'compiler', 'format', 'ghidra', 'failed')})
tot = hit = 0
rows = []
for f in d['functions']:
    addrs = [i['a'] for i in f['ins']]
    m = set()
    for ln in f['lines']:
        for lo, hi in ln['r']:
            m.update(a for a in addrs if lo <= a <= hi)
    tot += len(addrs); hit += len(m)
    rows.append((len(addrs), f['name'], len(f['lines']), len(m)))
rows.sort(reverse=True)
print('functions', len(rows), 'instructions', tot, 'with a line', hit, f'{hit/tot:.0%}')
for r in rows[:8]:
    print(r)
f = next(x for x in d['functions'] if 30 < len(x['ins']) < 80)
print('---', f['name'])
for i, ln in enumerate(f['lines'][:25], 1):
    print(i, repr(ln['t'][:70]), ln['r'][:3])
print([(hex(i['a']), i['m'], i['o'], i.get('k'), i.get('s'), i.get('x')) for i in f['ins'] if i.get('k')][:12])
