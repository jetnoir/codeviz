"""cvdiff - the patch-diff engine for codeviz.

Takes two codeviz datasets (old and new) and produces one, in the same format, where:
  * each unit's source is a merged old+new listing, every line marked same / added (+) / removed (-);
  * each function has two towers, "(old)" and "(new)", both tied to that merged listing;
  * every instruction that is not common to both versions carries d=1.
Functions are paired by name when they have real names, else by identical code, else by similarity.
Addresses are masked before comparing, so code that merely moved does not count as changed.
"""
import difflib, re
from collections import Counter

PLACEHOLDER = re.compile(r'^(FUN|thunk_FUN|SUB)_[0-9a-fA-F]+$')
ADDR_SUFFIX = re.compile(r'_[0-9a-fA-F]{5,16}\b')
HEXNUM = re.compile(r'0x[0-9a-fA-F]+')


def norm_line(s):
    """A line of code with address-derived names neutralised (FUN_00103b90 -> FUN_@)."""
    return ADDR_SUFFIX.sub('_@', ' '.join(s.split()))


def norm_ins(x, base):
    """An instruction reduced to what matters for comparison. `base`: mask numbers >= this (image addresses)."""
    c = x['c']
    if c == 'pad': return 'pad'          # padding is filler, however the assembler happened to spell it
    callee = x.get('s')
    if callee and PLACEHOLDER.match(callee): callee = 'FUN_@'
    if c == 'call': return 'call ' + (callee or '?')
    if c in ('jcc', 'jmp'): return x['m'] + (' ' + callee if callee else '')
    o = x['o']
    if base:
        o = HEXNUM.sub(lambda m: '@' if int(m.group(0), 16) >= base else m.group(0), o)
    return '%s %s%s' % (x['m'], o, ' [' + x['r'] + ']' if x.get('r') else '')


def image_base(units, lv):
    """Lowest function address rounded down: numbers at or above it are treated as addresses. 0 = do not mask."""
    lo = min((f['addr'] for u in units for f in u['asm'].get(lv, [])), default=0)
    return lo & ~0xffff


def pair_functions(A, B):
    """A, B: [(name, normalised instruction tuple, callee set)]. Returns (pairs [(ia, ib, how)], only_a, only_b)."""
    pairs, ua, ub = [], set(range(len(A))), set(range(len(B)))
    byname = {}
    for j, (n, _, _) in enumerate(B):
        if not PLACEHOLDER.match(n): byname.setdefault(n, []).append(j)
    for i, (n, _, _) in enumerate(A):                       # 1. real names
        if n in byname and len(byname[n]) == 1 and byname[n][0] in ub:
            j = byname[n][0]; pairs.append((i, j, 'name')); ua.discard(i); ub.discard(j)
    hb = {}
    for j in sorted(ub): hb.setdefault(B[j][1], []).append(j)
    for i in sorted(ua):                                    # 2. identical code (in address order for twins)
        js = hb.get(A[i][1])
        if js:
            j = js.pop(0); pairs.append((i, j, 'identical')); ua.discard(i); ub.discard(j)
    cands = []                                              # 3. similar code
    mn = lambda seq: [s.split(' ', 1)[0] for s in seq]
    ma = {i: mn(A[i][1]) for i in ua}; mb = {j: mn(B[j][1]) for j in ub}
    for i in ua:
        for j in ub:
            la, lb = len(ma[i]), len(mb[j])
            if not la or not lb or min(la, lb) / max(la, lb) < .5: continue
            sm = difflib.SequenceMatcher(None, ma[i], mb[j], autojunk=False)
            if sm.real_quick_ratio() < .6 or sm.quick_ratio() < .6: continue
            r = sm.ratio()
            ca, cb = A[i][2], B[j][2]
            jac = len(ca & cb) / len(ca | cb) if (ca | cb) else 1.0
            score = .75 * r + .25 * jac
            if r >= .6 and score >= .62: cands.append((score, i, j))
    for score, i, j in sorted(cands, reverse=True):
        if i in ua and j in ub:
            pairs.append((i, j, 'similar')); ua.discard(i); ub.discard(j)
    return pairs, sorted(ua), sorted(ub)


def diff_ins(a, b, base_a, base_b):
    """Mark d=1 on instructions not shared by both. Returns (removed, added) lists of instructions."""
    na, nb = [norm_ins(x, base_a) for x in a], [norm_ins(x, base_b) for x in b]
    rem, add = [], []
    if na == nb: return rem, add
    for tag, i1, i2, j1, j2 in difflib.SequenceMatcher(None, na, nb, autojunk=False).get_opcodes():
        if tag == 'equal': continue
        for x in a[i1:i2]: x['d'] = 1; rem.append(x)
        for x in b[j1:j2]: x['d'] = 1; add.append(x)
    return rem, add


def merge_src(ua, ub):
    """Merge two listings. ua/ub: units (or None). Returns src, kinds, marks, map_a, map_b (1-based old/new line -> merged)."""
    sa, ka = (ua['src'], ua['kinds']) if ua else ([], [])
    sb, kb = (ub['src'], ub['kinds']) if ub else ([], [])
    src, kinds, marks, ma, mb = [], [], [], {}, {}
    ops = difflib.SequenceMatcher(None, [norm_line(s) for s in sa], [norm_line(s) for s in sb], autojunk=False).get_opcodes()
    for tag, i1, i2, j1, j2 in ops:
        if tag == 'equal':
            for i, j in zip(range(i1, i2), range(j1, j2)):
                src.append(sb[j]); kinds.append(kb[j]); marks.append('')
                ma[i + 1] = mb[j + 1] = len(src)
        else:
            for i in range(i1, i2):
                src.append(sa[i]); kinds.append(ka[i]); marks.append('-' if sa[i].strip() else ''); ma[i + 1] = len(src)
            for j in range(j1, j2):
                src.append(sb[j]); kinds.append(kb[j]); marks.append('+' if sb[j].strip() else ''); mb[j + 1] = len(src)
    return src, kinds, marks, ma, mb


def _remap(fn, m, ver, of):
    out = dict(fn); out['name'] = '%s (%s)' % (fn['name'], ver); out['of'] = of; out['ver'] = ver
    out['ins'] = [dict(x) for x in fn['ins']]
    for x in out['ins']:
        if 'l' in x:
            if x['l'] in m: x['l'] = m[x['l']]
            else: x.pop('l'); x.pop('g', None)
    return out


def _stat(rem, add, lines_rem, lines_add, calls_a, calls_b):
    ca, cr = Counter(x['c'] for x in add), Counter(x['c'] for x in rem)
    net_checks = (ca['cmp'] + ca['jcc']) - (cr['cmp'] + cr['jcc'])
    return {'ia': len(add), 'ir': len(rem), 'la': lines_add, 'lr': lines_rem,
            'cls_add': dict(ca), 'cls_rem': dict(cr),
            'calls_add': sorted(calls_b - calls_a), 'calls_rem': sorted(calls_a - calls_b),
            'check': 1 if ca['cmp'] and ca['jcc'] and net_checks > 0 else 0,
            'uncheck': 1 if cr['cmp'] and cr['jcc'] and net_checks < 0 else 0}


def _calls(fn, rename=None):
    out = set()
    for x in fn['ins']:
        if x['c'] == 'call' and x.get('s'):
            out.add((rename or {}).get(x['s'], x['s']))
    return out


def _tour(marks, kinds):
    """Named stops at the start of each run of changed lines."""
    stops, i, n = [], 0, len(marks)
    while i < n and len(stops) < 8:
        if marks[i] and kinds[i] in ('code', 'dead'):
            j = i; has = set()
            while j < n and (marks[j] or not kinds[j] in ('code', 'dead')) and j - i < 400:
                if marks[j]: has.add(marks[j]); last = j
                j += 1
                if j < n and not marks[j] and kinds[j] == 'code': break
            stops.append([i + 1, 'Changed' if has == {'+', '-'} else 'Added' if has == {'+'} else 'Removed'])
            i = j
        else: i += 1
    return stops


def diff_datasets(A, B, label_a, label_b):
    kind = B['kind']
    levels = [l for l in B['levels'] if any(l['id'] == m['id'] for m in A['levels'])]
    if not levels: raise ValueError('the two sides share no build level')
    lv0 = levels[0]['id']
    units, tour = [], {}
    if kind == 'source':
        ua, ub = A['units'][0], B['units'][0]
        src, kinds, marks, ma, mb = merge_src(ua, ub)
        asm, per_fn, tot_rem, tot_add = {}, {}, [], []
        names = []
        for lv in levels:
            fa = {f['name']: f for f in ua['asm'][lv['id']]}; fb = {f['name']: f for f in ub['asm'][lv['id']]}
            out = []
            for n in list(fb) + [n for n in fa if n not in fb]:
                if n not in names: names.append(n)
                oa = _remap(fa[n], ma, 'old', n) if n in fa else None
                ob = _remap(fb[n], mb, 'new', n) if n in fb else None
                if oa and ob: rem, add = diff_ins(oa['ins'], ob['ins'], 0, 0)
                elif ob:
                    add, rem = ob['ins'], []
                    for x in add: x['d'] = 1
                else:
                    rem, add = oa['ins'], []
                    for x in rem: x['d'] = 1
                if lv['id'] == lv0:
                    st = _stat(rem, add, 0, 0, _calls(oa) if oa else set(), _calls(ob) if ob else set())
                    st['status'] = 'added' if not oa else 'removed' if not ob else 'changed' if (rem or add) else 'same'
                    per_fn[n] = st; tot_rem += rem; tot_add += add
                if oa and (not ob or rem or add): out.append(oa)      # unchanged: one tower is enough
                if ob: out.append(ob)
            asm[lv['id']] = out
        funcs = []
        for n in names:
            fo = next((f for f in ua['funcs'] if f['name'] == n), None); fn = next((f for f in ub['funcs'] if f['name'] == n), None)
            pts = ([ma[fo['start']], ma[fo['end']]] if fo else []) + ([mb[fn['start']], mb[fn['end']]] if fn else [])
            if pts: funcs.append({'name': n, 'start': min(pts), 'def': min(pts), 'end': max(pts)})
        funcs.sort(key=lambda f: f['start'])
        st = _stat(tot_rem, tot_add, marks.count('-'), marks.count('+'),
                   set().union(*[_calls(f) for f in ua['asm'][lv0]] or [set()]), set().union(*[_calls(f) for f in ub['asm'][lv0]] or [set()]))
        st['status'] = 'changed' if (tot_rem or tot_add or '+' in marks or '-' in marks) else 'same'
        st['fns'] = [dict(per_fn[n], name=n) for n in names]
        u = {'id': ub['id'], 'name': ub['name'], 'src': src, 'kinds': kinds, 'marks': marks, 'funcs': funcs, 'asm': asm, 'dstat': st}
        units.append(u); tour[u['id']] = _tour(marks, kinds)
    else:
        lv = lv0
        base_a, base_b = image_base(A['units'], lv), image_base(B['units'], lv)
        fa = [(u, u['asm'][lv][0]) for u in A['units']]; fb = [(u, u['asm'][lv][0]) for u in B['units']]
        sig = lambda fn, base: (fn['name'], tuple(norm_ins(x, base) for x in fn['ins']),
                                frozenset(s for s in _calls(fn) if not PLACEHOLDER.match(s)))
        pairs, only_a, only_b = pair_functions([sig(f, base_a) for _, f in fa], [sig(f, base_b) for _, f in fb])
        rename = {fa[i][1]['name']: fb[j][1]['name'] for i, j, _ in pairs}
        how = {j: h for _, j, h in pairs}; back = {j: i for i, j, _ in pairs}
        for j, (ub, fnb) in enumerate(fb):                  # everything in the new file, in its order
            ua = fa[back[j]][0] if j in back else None
            src, kinds, marks, ma, mb = merge_src(ua, ub)
            ob = _remap(fnb, mb, 'new', fnb['name'])
            if ua:
                oa = _remap(ua['asm'][lv][0], ma, 'old', fnb['name'])
                rem, add = diff_ins(oa['ins'], ob['ins'], base_a, base_b)
                st = _stat(rem, add, marks.count('-'), marks.count('+'), _calls(oa, rename), _calls(ob))
                st['status'] = 'changed' if (rem or add) else 'same'; st['how'] = how[j]
                if ua['name'] != ub['name']: st['was'] = ua['name']
                fns = [oa, ob] if (rem or add) else [ob]
                if not (rem or add): marks = [''] * len(marks)    # same machine code: only renamed addresses differ
            else:
                for x in ob['ins']: x['d'] = 1
                st = _stat([], ob['ins'], 0, marks.count('+'), set(), _calls(ob)); st['status'] = 'added'; fns = [ob]
            first = next((i + 1 for i, k in enumerate(kinds) if k == 'code'), 1)
            u = {'id': ub['id'], 'name': ub['name'], 'src': src, 'kinds': kinds, 'marks': marks,
                 'funcs': [{'name': fnb['name'], 'start': first, 'def': first, 'end': len(src)}], 'asm': {lv: fns}, 'dstat': st}
            units.append(u)
            if st['status'] == 'changed': tour[u['id']] = _tour(marks, kinds)
        for i in only_a:                                    # gone from the new file
            ua, fna = fa[i]
            src, kinds, marks, ma, _ = merge_src(ua, None)
            oa = _remap(fna, ma, 'old', fna['name'])
            for x in oa['ins']: x['d'] = 1
            st = _stat(oa['ins'], [], marks.count('-'), 0, _calls(oa), set()); st['status'] = 'removed'
            first = next((k + 1 for k, kd in enumerate(kinds) if kd == 'code'), 1)
            units.append({'id': ua['id'] + ' (removed)', 'name': ua['name'], 'src': src, 'kinds': kinds, 'marks': marks,
                          'funcs': [{'name': fna['name'], 'start': first, 'def': first, 'end': len(src)}], 'asm': {lv: [oa]}, 'dstat': st})
    n = Counter(u['dstat']['status'] for u in units)
    if kind == 'source':
        n = Counter(f['status'] for f in units[0]['dstat']['fns'])
    return {
        'format': 1, 'kind': kind, 'levels': levels, 'units': units, 'tour': tour,
        'diff': {'old': label_a, 'new': label_b, 'same': n['same'], 'changed': n['changed'], 'added': n['added'], 'removed': n['removed']},
        'title': '%s: what changed' % label_b if label_a == label_b else '%s → %s: what changed' % (label_a, label_b),
        'lede': ('Two versions of the same code, laid over each other. On the ground strip, green lines were added and red lines '
                 'were removed. Each changed function gets two towers, old and new, and only the instructions that differ are '
                 'lit: red ones exist only in the old build, green ones only in the new. Code that simply moved to a different '
                 'address does not count as changed.'),
        'footer': 'OLD: %s  NEW: %s' % (A.get('footer', ''), B.get('footer', '')),
    }
