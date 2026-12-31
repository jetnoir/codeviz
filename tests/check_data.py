"""Check a codeviz data.json is well formed. Usage: check_data.py <data.json> demo|binary. Exit 1 on any problem."""
import json, sys
d = json.load(open(sys.argv[1], encoding='utf-8'))
what = sys.argv[2]
assert d['format'] == 1 and d['units'] and d['levels'], 'bad header'
tot = 0
for u in d['units']:
    n = len(u['src'])
    assert len(u['kinds']) == n, 'kinds/src length'
    for f in u['funcs']:
        assert 1 <= f['start'] <= f['end'] <= n, ('function range', f)
    for lv in d['levels']:
        for f in u['asm'][lv['id']]:
            last = -1
            for x in f['ins']:
                assert x['a'] > last, 'addresses must increase'; last = x['a']
                assert x['c'] in ('move', 'alu', 'cmp', 'jcc', 'jmp', 'call', 'ret', 'stack', 'pad', 'other'), x
                assert x['n'] >= 1
                if 'l' in x: assert 1 <= x['l'] <= n, ('line out of range', x, n)
                tot += 1
    assert 'stats' in u
assert tot > 0
if what == 'demo':
    u = d['units'][0]
    assert [f['name'] for f in u['funcs']] == ['helper', 'copy_name'], u['funcs']
    assert u['kinds'][1] == 'comment' and u['kinds'][11] == 'dead' and u['kinds'][10] == 'pp', u['kinds']
    o0 = [x for f in u['asm']['O0'] for x in f['ins']]
    assert any(x.get('s') == 'strcpy' and x.get('w') and x.get('l') == 14 for x in o0), 'strcpy call at line 14 flagged'
    assert any(x['c'] == 'jcc' or x['c'] == 'jmp' for x in o0), 'loop has a jump'
    assert not any(x.get('l') == 12 for x in o0), 'dead line must have no code'
    assert u['stats']['watch'] == ['strcpy']
if what == 'binary':
    assert d['kind'] == 'binary' and len(d['units']) > 10
    ins = [x for u in d['units'] for x in u['asm']['bin'][0]['ins']]
    exact = sum(1 for x in ins if 'l' in x and not x.get('g'))
    assert exact / len(ins) > .3, 'too few instructions tied to a line'
    assert any(x.get('s') and x.get('x') for x in ins), 'no library calls resolved'
if what == 'srcdiff':
    u = d['units'][0]; fns = {f['name']: f for f in u['stats']['d']['fns']}
    assert fns['keep']['status'] == 'same' and fns['fix']['status'] == 'changed', fns
    assert fns['fresh']['status'] == 'added' and fns['gone']['status'] == 'removed', fns
    assert fns['fix']['check'] == 1, 'the added bounds check should register as a new compare-and-branch'
    assert u['marks'].count('+') >= 2 and u['marks'].count('-') >= 1, u['marks']
    o0 = u['asm']['O0']
    assert not any(x.get('d') for f in o0 if f['of'] == 'keep' for x in f['ins']), 'keep must have no changed instructions'
    assert any(x.get('d') and x['c'] == 'cmp' for f in o0 if f['of'] == 'fix' and f['ver'] == 'new' for x in f['ins']), 'new cmp flagged'
print('data ok: %d units, %d instructions' % (len(d['units']), tot))
