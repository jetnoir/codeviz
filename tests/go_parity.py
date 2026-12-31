"""Compare a page built by the Go program with the same page built by the Python reference.
Usage: python -I go_parity.py exact|source <python data.json> <go data.json>

exact  : the two must be the same data (binary and binary-diff pages: both read the same Ghidra export).
source : pages built from source. The Go program disassembles for itself rather than reading objdump's
         text, so operand spelling differs; everything structural must match: lines, kinds, functions,
         addresses, classes, source lines, inlining, callees, flags, diff marks and diff statistics.
Exit 1 on any difference."""
import json, sys
sys.stdout.reconfigure(encoding='utf-8')
mode, pa, pb = sys.argv[1:4]
P = json.load(open(pa, encoding='utf-8')); G = json.load(open(pb, encoding='utf-8'))
bad, notes, better = [], [], []


def norm(d):
    d = json.loads(json.dumps(d))
    d.setdefault('tour', {})
    d.pop('internal', None) if not d.get('internal') else None
    return d


def walk(a, b, where):
    if len(bad) > 40: return
    if isinstance(a, dict) and isinstance(b, dict):
        for k in sorted(set(a) | set(b)):
            if k not in a: bad.append('%s.%s: only in Go (%r)' % (where, k, str(b[k])[:60]))
            elif k not in b: bad.append('%s.%s: only in Python (%r)' % (where, k, str(a[k])[:60]))
            else: walk(a[k], b[k], where + '.' + k)
    elif isinstance(a, list) and isinstance(b, list):
        if len(a) != len(b): bad.append('%s: %d items in Python, %d in Go' % (where, len(a), len(b))); return
        for i, (x, y) in enumerate(zip(a, b)): walk(x, y, '%s[%d]' % (where, i))
    elif a != b:
        bad.append('%s: Python %r, Go %r' % (where, str(a)[:70], str(b)[:70]))


P, G = norm(P), norm(G)
if mode == 'exact':
    walk(P, G, 'data')
else:
    for k in ('format', 'kind', 'title', 'lede', 'levels', 'tour', 'diff'):
        if P.get(k) != G.get(k): bad.append('%s differs: %r vs %r' % (k, str(P.get(k))[:80], str(G.get(k))[:80]))
    if len(P['units']) != len(G['units']): bad.append('unit count')
    tot = mn = ops = 0
    for u, v in zip(P['units'], G['units']):
        for k in ('id', 'name', 'src', 'kinds', 'funcs'):
            if u[k] != v[k]: bad.append('%s: %s differs' % (u['name'], k))
        if u.get('marks') != v.get('marks'): bad.append('%s: diff line marks differ' % u['name'])
        sp, sg = dict(u['stats']), dict(v['stats'])
        dp, dg = sp.pop('d', None), sg.pop('d', None)
        sp.pop('bytes'); sg.pop('bytes')          # Python's objdump parse counts the last instruction of a function as 1 byte
        if sp != sg: bad.append('%s: stats differ: %s vs %s' % (u['name'], sp, sg))
        if dp != dg: walk(dp, dg, u['name'] + '.diffstats')
        for lv in u['asm']:
            fp, fg = u['asm'][lv], v['asm'].get(lv, [])
            if [f['name'] for f in fp] != [f['name'] for f in fg]:
                bad.append('%s %s: functions %s vs %s' % (u['name'], lv, [f['name'] for f in fp], [f['name'] for f in fg])); continue
            for f, g in zip(fp, fg):
                if f.get('of') != g.get('of') or f.get('ver') != g.get('ver') or f['addr'] != g['addr']: bad.append('%s %s: tower header' % (lv, f['name']))
                if len(f['ins']) != len(g['ins']): bad.append('%s %s: %d vs %d instructions' % (lv, f['name'], len(f['ins']), len(g['ins']))); continue
                for k, (x, y) in enumerate(zip(f['ins'], g['ins'])):
                    tot += 1
                    last = k == len(f['ins']) - 1
                    for key in ('a', 'c', 'l', 'f', 's', 'x', 'w', 'r', 'd', 'g'):
                        if x.get(key) != y.get(key):
                            # known improvements in the Go version: "xchg ax,ax" is recognised as padding, and a
                            # tail-call jump to a function in the same file gets that function's name
                            if (key == 'c' and x['m'] == 'xchg' and y.get('c') == 'pad') or (key == 's' and x.get('s') is None and x['c'] in ('jmp', 'jcc')):
                                better.append(key); continue
                            bad.append('%s %s +%x (%s %s | %s %s): %s Python %r, Go %r' % (lv, f['name'], x['a'] - f['addr'], x['m'], x['o'], y['m'], y['o'], key, x.get(key), y.get(key)))
                    if not last and x['n'] != y['n']: bad.append('%s %s +%x: length %d vs %d' % (lv, f['name'], x['a'] - f['addr'], x['n'], y['n']))
                    if x['m'] != y['m']: mn += 1; notes.append((x['m'], y['m']))
                    if 't' in x and x['t'] != y.get('t'): bad.append('%s %s +%x: target %r vs %r' % (lv, f['name'], x['a'] - f['addr'], x.get('t'), y.get('t')))
    from collections import Counter
    print('instructions compared: %d; mnemonic spelling differs on %d: %s' % (tot, mn, dict(Counter(notes).most_common(8))))
if bad:
    print('GO PARITY FAILED (%d)' % len(bad)); [print('  ' + b) for b in bad[:30]]; sys.exit(1)
print('GO PARITY OK (%s)%s' % (mode, ', %d known improvements' % len(better) if better else ''))
