"""Check the diff of the test pair against ground truth (real names from the unstripped builds).
Usage: check_diff.py <pair_diff/data.json> <truth_v1.txt> <truth_v2.txt>. Exit 1 on any mismatch."""
import json, sys
d = json.load(open(sys.argv[1], encoding='utf-8'))
truth = lambda p: {int(a, 16): n for a, n in (l.split() for l in open(p) if l.strip())}
t1, t2 = truth(sys.argv[2]), truth(sys.argv[3])
real, got = {}, {}
for u in d['units']:
    st = u['stats']['d']
    fns = u['asm']['bin']
    new = next((f for f in fns if f.get('ver') == 'new'), None); old = next((f for f in fns if f.get('ver') == 'old'), None)
    # Ghidra loads a PIE at 0x100000; nm reports file offsets
    name = t2.get(new['addr'] - 0x100000) if new else t1.get(old['addr'] - 0x100000)
    if name: got[name] = (st['status'], st, u)
want = {'parse_name': 'changed', 'main': 'changed', 'checksum': 'same', 'show': 'same', 'audit_log': 'added', 'legacy_dump': 'removed'}
bad = []
for n, s in want.items():
    if n not in got: bad.append('%s: not found in the diff' % n)
    elif got[n][0] != s: bad.append('%s: expected %s, got %s' % (n, s, got[n][0]))
if 'parse_name' in got:
    st, u = got['parse_name'][1], got['parse_name'][2]
    if not st['check']: bad.append('parse_name: the added length check was not recognised as a new compare-and-branch')
    if st['ia'] < 2 or st['ia'] > 12: bad.append('parse_name: expected a handful of added instructions, got %d' % st['ia'])
    if '+' not in u['marks']: bad.append('parse_name: no added source line')
    if not any('0x1f' in x['o'] or '0x20' in x['o'] for f in u['asm']['bin'] if f.get('ver') == 'new' for x in f['ins'] if x.get('d')):
        bad.append('parse_name: the added compare against the buffer size (31/32) is not among the changed instructions')
if 'main' in got:
    st = got['main'][1]
    if not st['calls_add']: bad.append('main: no added call reported')
    if not st['calls_rem']: bad.append('main: no removed call reported')
other = [u for u in d['units'] if u['stats']['d']['status'] != 'same' and not any(g[2] is u for g in got.values())]
if other: bad.append('unexpected changes in: %s' % [u['name'] for u in other])
dd = d['diff']
print('diff: %d same, %d changed, %d added, %d removed; named ground truth matched: %s' % (dd['same'], dd['changed'], dd['added'], dd['removed'], sorted(got)))
if bad:
    print('DIFF CHECK FAILED'); [print('  ' + b) for b in bad]; sys.exit(1)
print('diff ok: every planted change found, nothing else flagged')
