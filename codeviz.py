#!/usr/bin/env python3
"""codeviz - turn source code or a binary into an explorable 3D "source vs machine code" page.

  codeviz.py source <file.c> [--levels O0,O2] [--cwd DIR] [--extras x.json] [--out DIR] -- <compiler flags>
  codeviz.py binary <file>   [--max N] [--extras x.json] [--out DIR]
  codeviz.py diff source <old.c> <new.c> [--levels O0,O2] [--cwd DIR] [--out DIR] -- <compiler flags>
  codeviz.py diff binary <old> <new> [--keep-old f --keep-new f | --reuse-old f --reuse-new f] [--out DIR]

source : compiles one C/C++ file with debug info at each level; the compiler's own line table
         ties every instruction to its source line.
binary : no source needed. Ghidra decompiles each function; its decompiler says which addresses
         each line of pseudo-C came from. Instructions it does not tag are attached to the
         nearest tagged neighbour and marked as "nearby".

Run it with the WSL python3 (it needs gcc/objdump, and Ghidra for `binary`). Windows-style
paths (D:\\x) are accepted. Exits non-zero, loudly, if a step fails or finds nothing.
"""
import argparse, hashlib, json, os, re, shutil, subprocess, sys, tempfile

HERE = os.path.dirname(os.path.abspath(__file__))
sys.path.insert(0, HERE)   # for cvdiff (python -I does not add the script folder)
RISKY = {'strcpy', 'strcat', 'sprintf', 'vsprintf', 'gets', 'scanf', 'sscanf', 'fscanf', 'memcpy', 'memmove',
         'strncpy', 'strncat', 'alloca', 'system', 'popen', 'execl', 'execlp', 'execv', 'execvp', 'execve',
         'realloc', 'read', 'recv', 'recvfrom', 'recvmsg', 'snprintf', 'vsnprintf', 'memset', 'bcopy', 'strlen'}
RISKY_STRONG = {'strcpy', 'strcat', 'sprintf', 'vsprintf', 'gets', 'scanf', 'sscanf', 'fscanf', 'system', 'popen',
                'alloca', 'memcpy', 'memmove', 'strncpy', 'strncat', 'bcopy', 'recv', 'recvfrom', 'recvmsg', 'read'}


class CodevizError(Exception):
    """Anything codeviz refuses or fails to do. .code is the exit status the command line would use (2 = bad input)."""
    def __init__(self, msg, code=1):
        super().__init__(msg); self.code = code


def die(msg, code=1):
    raise CodevizError(msg, code)


def wpath(p):
    """Accept D:\\x or D:/x as well as POSIX paths."""
    m = re.match(r'^([A-Za-z]):[\\/](.*)$', p)
    return '/mnt/%s/%s' % (m.group(1).lower(), m.group(2).replace('\\', '/')) if m else p


def run(cmd, cwd=None, what=None):
    p = subprocess.run(cmd, cwd=cwd, capture_output=True, text=True, errors='replace')
    if p.returncode:
        die('%s failed (exit %d)\n%s' % (what or cmd[0], p.returncode, (p.stderr or p.stdout)[-3000:]))
    return p.stdout


# ---------------------------------------------------------------- instruction classes
X86_ALU = {'add', 'sub', 'inc', 'dec', 'neg', 'imul', 'mul', 'div', 'idiv', 'and', 'or', 'xor', 'not', 'shl', 'shr',
           'sar', 'sal', 'rol', 'ror', 'adc', 'sbb', 'bswap', 'andn', 'shlx', 'shrx', 'sarx', 'pxor', 'paddd', 'psubd',
           'addsd', 'subsd', 'mulsd', 'divsd', 'addss', 'subss', 'mulss', 'divss', 'xorps', 'xorpd', 'andps', 'andpd'}


def classify(m, flow=None):
    """One of: move alu cmp jcc jmp call ret stack pad other. `flow` (from Ghidra) wins when given."""
    m = m.lower()
    if flow in ('call', 'ret', 'jcc', 'jmp'):
        return flow
    if m in ('call', 'bl', 'blr', 'jal', 'jalr'): return 'call'
    if m in ('ret', 'retq', 'retn', 'iret'): return 'ret'
    if m in ('jmp', 'b', 'br', 'j'): return 'jmp'
    if (m.startswith('j') and len(m) <= 5) or m.startswith('b.') or m in ('cbz', 'cbnz', 'tbz', 'tbnz', 'loop'): return 'jcc'
    if m in ('push', 'pop', 'leave', 'enter', 'stp', 'ldp') or m.startswith('push') or m.startswith('pop'): return 'stack'
    if m in ('cmp', 'test', 'cmn', 'tst', 'ccmp', 'comisd', 'comiss', 'ucomisd', 'ucomiss') or m.startswith('set') \
            or m.startswith('cmov') or m.startswith('csel') or m.startswith('cset') or m.startswith('pcmp'): return 'cmp'
    if m.startswith('nop') or m in ('endbr64', 'endbr32', 'int3', 'hlt', 'ud2') or m.startswith('data16') or m == 'cs': return 'pad'
    if m.startswith('mov') or m in ('lea', 'xchg', 'ldr', 'str', 'ldrb', 'strb', 'ldrh', 'strh', 'adrp', 'adr', 'ldur', 'stur',
                                    'cdqe', 'cdq', 'cqo', 'cwde', 'cbw', 'cwd', 'cltq', 'stos', 'lods', 'movs') \
            or m.startswith('cvt') or m.startswith('rep') or m.startswith('unpck') or m.startswith('punpck'): return 'move'
    if m in X86_ALU or m in ('adds', 'subs', 'mul', 'madd', 'msub', 'udiv', 'sdiv', 'lsl', 'lsr', 'asr', 'orr', 'eor', 'bic', 'mvn'): return 'alu'
    return 'other'


# ---------------------------------------------------------------- C lexing helpers
def strip_c(lines):
    """Blank out comments, strings and chars, keeping line structure. Returns (clean_lines, comment_only_flags)."""
    out, only, st = [], [], None
    for t in lines:
        res, i, n, had_code, had_comment = [], 0, len(t), False, st == 'c'
        while i < n:
            c, d = t[i], t[i:i + 2]
            if st == 'c':
                had_comment = True
                if d == '*/': st = None; i += 2; res.append('  ')
                else: i += 1; res.append(' ')
            elif st in ('"', "'"):
                if c == '\\': res.append('  '); i += 2; continue
                if c == st: st = None
                res.append(' '); i += 1
            elif d == '/*': st = 'c'; had_comment = True; res.append('  '); i += 2
            elif d == '//': had_comment = True; break
            elif c in '"\'': st = c; had_code = True; res.append(' '); i += 1
            else:
                if not c.isspace(): had_code = True
                res.append(c); i += 1
        if st in ('"', "'"): st = None  # unterminated on this line: don't poison the rest
        out.append(''.join(res))
        only.append(had_comment and not had_code)
    return out, only


def find_functions(names_first_line, clean, kinds):
    """names_first_line: {name: a line known to be inside/at the start of the definition}. Brace-match for the extent."""
    n, funcs = len(clean), []
    live = [clean[i] if kinds[i] == 'code' else '' for i in range(n)]
    for name, hint in names_first_line.items():
        pat = re.compile(r'\b%s\s*\(' % re.escape(name))
        d = None
        for i in range(min(hint, n) - 1, max(-1, hint - 60), -1):   # walk back from the hint to the header
            if pat.search(live[i]):
                d = i; break
        if d is None:
            continue
        depth, end, seen = 0, None, False
        for i in range(d, n):
            for ch in live[i]:
                if ch == '{': depth += 1; seen = True
                elif ch == '}': depth -= 1
                elif ch == ';' and not seen and depth == 0: seen = None   # a prototype, not a definition
            if seen is None: break
            if seen and depth <= 0: end = i; break
        if end is None:
            continue
        start = d
        if d > 0 and kinds[d - 1] == 'code' and re.match(r'^[A-Za-z_][\w\s\*]*$', live[d - 1].strip() or '!') \
                and not live[d - 1].rstrip().endswith((';', '}', '{')):
            start = d - 1
        funcs.append({'name': name, 'start': start + 1, 'def': d + 1, 'end': end + 1})
    funcs.sort(key=lambda f: f['start'])
    return funcs


# ---------------------------------------------------------------- source backend
def parse_objdump(text, srcreal):
    """GNU objdump -dlr --inlines -M intel --no-show-raw-insn -> [{name, addr, ins:[...]}]"""
    base = os.path.basename(srcreal)
    is_src = lambda p: os.path.realpath(p) == srcreal or (not os.path.isabs(p) and os.path.basename(p) == base)
    out, fn, curline, curfile, cur_is, inl = [], None, None, None, False, None
    for l in text.split('\n'):
        m = re.match(r'^([0-9a-f]+) <([^>]+)>:$', l)
        if m:
            fn = {'name': m.group(2), 'addr': int(m.group(1), 16), 'ins': []}
            out.append(fn); curline = None; curfile = None; cur_is = False; inl = None
            continue
        m = re.match(r'^inlined by (/.*?|\S+):(\d+)', l)
        if m:
            if inl is None and not cur_is and is_src(m.group(1)):
                inl = int(m.group(2))
            continue
        m = re.match(r'^(/.*?|[A-Za-z]:[\\/].*?):(\d+)(?: \(discriminator \d+\))?$', l)
        if m:
            curfile, curline, inl = m.group(1), int(m.group(2)), None
            cur_is = is_src(curfile)
            continue
        m = re.match(r'^\s+([0-9a-f]+):\t(\S+)\s*(.*)$', l)
        if m and fn is not None:
            mn, ops = m.group(2), re.sub(r'\s+#.*$', '', m.group(3).strip())
            ins = {'a': int(m.group(1), 16), 'm': mn, 'o': ops, 'c': classify(mn)}
            if cur_is: ins['l'] = curline
            elif curfile:
                ins['f'] = os.path.basename(curfile)
                if inl: ins['l'] = inl
            t = re.match(r'^([0-9a-f]+) <([^+>]+)(\+0x[0-9a-f]+)?>', ops)
            if t and ins['c'] in ('jmp', 'jcc', 'call'):
                ins['t'] = int(t.group(1), 16)
                if ins['c'] == 'call': ins['s'] = t.group(2)
            fn['ins'].append(ins)
            continue
        m = re.match(r'^\s+[0-9a-f]+: (R_\S+)\s+(\S+)', l)
        if m and fn and fn['ins']:
            sym = re.sub(r'[-+]0x[0-9a-f]+$', '', m.group(2))
            last = fn['ins'][-1]
            if last['c'] == 'call':
                if not sym.startswith('.'):
                    last['s'] = sym; last.pop('t', None); last['x'] = 1
            elif last['c'] in ('jmp', 'jcc') and not sym.startswith('.'):
                last['s'] = sym; last.pop('t', None); last['x'] = 1     # tail call to another object file
            elif not sym.startswith('.'):
                last['r'] = sym
    for fn in out:
        for k, ins in enumerate(fn['ins']):
            ins['n'] = (fn['ins'][k + 1]['a'] - ins['a']) if k + 1 < len(fn['ins']) else 1
    names = {f['addr']: f['name'] for f in out}
    local = set(names.values())
    for fn in out:
        for ins in fn['ins']:
            if ins['c'] == 'call' and 't' in ins and ins['t'] in names:
                ins['s'] = names[ins['t']]; ins.pop('x', None)
            if ins.get('s') in local:
                ins.pop('x', None)
            if ins.get('s') in RISKY_STRONG or (ins.get('s') or '').replace('__', '').replace('_chk', '') in RISKY_STRONG:
                ins['w'] = 1
    return [f for f in out if f['ins']]


def do_source(a, cflags):
    src = os.path.realpath(wpath(a.file))
    if not os.path.isfile(src): die('no such source file: ' + src, 2)
    cwd = wpath(a.cwd) if a.cwd else os.path.dirname(src)
    cc = a.cc or ('g++' if src.endswith(('.cc', '.cpp', '.cxx', '.C')) else 'gcc')
    levels = [x.strip().lstrip('-') for x in a.levels.split(',') if x.strip()]
    if not levels: die('no optimisation levels given')
    work = tempfile.mkdtemp(prefix='codeviz_src.')
    try:
        text = open(src, encoding='utf-8', errors='replace').read().replace('\r\n', '\n').split('\n')
        if text and text[-1] == '': text.pop()
        # which lines survive the preprocessor
        pre = run([cc, '-E'] + cflags + [src], cwd, 'preprocessing')
        active, cur, line = set(), None, 0
        for l in pre.split('\n'):
            m = re.match(r'# (\d+) "([^"]+)"', l)
            if m:
                line, cur = int(m.group(1)), m.group(2); continue
            if cur and (os.path.realpath(os.path.join(cwd, cur)) == src) and l.strip(): active.add(line)
            line += 1
        clean, only = strip_c(text)
        kinds = []
        for i, t in enumerate(text, 1):
            s = clean[i - 1].strip()
            if not t.strip(): k = 'blank'
            elif only[i - 1] or not s: k = 'comment'
            elif s.startswith('#'): k = 'pp'
            else: k = 'code' if i in active else 'dead'
            kinds.append(k)
        # continuation lines of a multi-line #define are preprocessor too
        for i in range(1, len(text)):
            if kinds[i - 1] == 'pp' and text[i - 1].rstrip().endswith('\\') and kinds[i] in ('dead', 'code'): kinds[i] = 'pp'
        asm = {}
        for lv in levels:
            obj = os.path.join(work, lv + '.o')
            run([cc, '-' + lv, '-g', '-c', src, '-o', obj] + cflags, cwd, 'compiling at -' + lv)
            dis = run(['objdump', '-dlr', '--inlines', '--no-show-raw-insn', '-M', 'intel', obj], cwd, 'objdump')
            asm[lv] = parse_objdump(dis, src)
            if not asm[lv]: die('no code was generated at -%s (is everything #if-ed out?)' % lv)
        ccver = run([cc, '--version'], cwd).split('\n')[0]
    finally:
        shutil.rmtree(work, ignore_errors=True)
    hints = {}
    for lv in levels:
        for f in asm[lv]:
            ls = [x['l'] for x in f['ins'] if 'l' in x and 'f' not in x]
            if ls: hints.setdefault(f['name'], ls[0])
    funcs = find_functions(hints, clean, kinds)
    if not funcs: die('compiled fine, but could not locate any function body in the source')
    name = a.name or os.path.basename(src)
    unit = {'id': name, 'name': name, 'src': [t.replace('\t', '    ') for t in text], 'kinds': kinds, 'funcs': funcs, 'asm': asm}
    return {
        'format': 1, 'kind': 'source', 'title': name + ', before and after the compiler',
        'lede': 'The strip on the ground is the source: one bar per line, raised by how many machine instructions that line '
                'became. The towers are the compiled functions, one block per instruction, entry point at the bottom. The thin '
                "threads are the compiler's own debug line table: its record of which line each instruction came from.",
        'footer': 'Source: %s. Compiled with %s, flags: -g %s. Instructions and line mapping from objdump -dlr --inlines. '
                  'Call targets come from the relocation table.' % (name, ccver, ' '.join(cflags) or '(none)'),
        'levels': [{'id': lv, 'label': '%s -%s' % (cc, lv)} for lv in levels],
        'units': [unit],
    }


# ---------------------------------------------------------------- binary backend (Ghidra)
def do_binary(a):
    binp = os.path.realpath(wpath(a.file))
    if not os.path.isfile(binp): die('no such file: ' + binp, 2)
    sha = hashlib.sha256(open(binp, 'rb').read()).hexdigest()
    tmp = tempfile.mkdtemp(prefix='codeviz_bin.')
    try:
        raw = os.path.join(tmp, 'ghidra.json')
        if a.reuse:
            raw = wpath(a.reuse)          # a saved Ghidra export, to skip the slow step
        else:
            cmd = ['bash', os.path.join(HERE, 'backends', 'ghidra_run.sh'), binp, raw] + ([str(a.max)] if a.max else [])
            p = subprocess.run(cmd)
            if p.returncode: die('Ghidra export failed', p.returncode)
            if a.keep: shutil.copy(raw, wpath(a.keep))
        g = json.load(open(raw, encoding='utf-8'))
        if g.get('sha256') and g['sha256'] != sha: die('the saved Ghidra export is for a different file (sha256 mismatch)')
    finally:
        shutil.rmtree(tmp, ignore_errors=True)
    internal = {f['name'] for f in g['functions']}
    units, tot, exact, near = [], 0, 0, 0
    for f in g['functions']:
        if not f['ins']: continue
        src = [ln['t'].rstrip() for ln in f['lines']]
        kinds = ['blank' if not s.strip() else 'comment' if s.strip().startswith('/*') else 'code' for s in src]
        addr2line = {}
        addrs = [i['a'] for i in f['ins']]
        for li, ln in enumerate(f['lines'], 1):
            if kinds[li - 1] != 'code': continue
            for lo, hi in ln['r']:
                for ad in addrs:
                    if lo <= ad <= hi: addr2line.setdefault(ad, li)
        ins = []
        for i in f['ins']:
            x = {'a': i['a'], 'm': i['m'], 'o': i['o'], 'n': i['n'], 'c': classify(i['m'], i.get('k'))}
            if i['a'] in addr2line: x['l'] = addr2line[i['a']]
            if 't' in i and x['c'] in ('jcc', 'jmp', 'call'): x['t'] = i['t']
            if i.get('s'):
                x['s'] = i['s']
                if i.get('x'): x['x'] = 1
                if i['s'] in RISKY_STRONG or i['s'].replace('__', '').replace('_chk', '') in RISKY_STRONG: x['w'] = 1
            ins.append(x)
        # attach untagged instructions to a neighbour: forward to the next tagged one unless control flow intervenes
        nxt, last = [None] * len(ins), None
        for k in range(len(ins) - 1, -1, -1):
            if 'l' in ins[k]: last = ins[k]['l']
            nxt[k] = last
            if ins[k]['c'] in ('jmp', 'ret') and 'l' not in ins[k]: last = None
        prev = None
        for k, x in enumerate(ins):
            if 'l' in x: prev = x['l']; exact += 1
            else:
                blocked = k > 0 and ins[k - 1]['c'] in ('jmp', 'ret')
                cand = nxt[k] if nxt[k] is not None else (None if blocked else prev)
                if cand is not None: x['l'] = cand; x['g'] = 1; near += 1
        tot += len(ins)
        first = next((i + 1 for i, k in enumerate(kinds) if k == 'code'), 1)
        units.append({'id': f['name'], 'name': f['name'], 'src': src, 'kinds': kinds,
                      'funcs': [{'name': f['name'], 'start': first, 'def': first, 'end': len(src)}],
                      'asm': {'bin': [{'name': f['name'], 'addr': f['addr'], 'ins': ins}]}})
    if not units: die('Ghidra opened %s but found no code in it (%d import stubs, %d functions). It may hold only data or resources, or be packed.' % (os.path.basename(binp), g.get('thunks', 0), g.get('total', 0)))
    name = a.name or os.path.basename(binp)
    return {
        'format': 1, 'kind': 'binary', 'title': name + ', taken apart',
        'lede': 'There is no source here: this is a compiled program, decompiled by Ghidra. Each building is one function. Open '
                "one and the strip on the ground is Ghidra's reconstruction of its C, the tower is the real machine code, and "
                'the threads show which instructions each line was rebuilt from.',
        'footer': '%s (%s, %s, sha256 %s…). Decompiled with Ghidra %s; %d functions, %d failed. Of %d instructions, %d%% are tied '
                  'to a line by the decompiler and %d%% are attached to the nearest tagged neighbour (marked "nearby"). '
                  'Function and variable names are Ghidra\'s, not the author\'s.'
                  % (name, g['format'], g['language'], sha[:16], g['ghidra'], len(units), g.get('failed', 0), tot,
                     round(100 * exact / tot), round(100 * near / tot)),
        'levels': [{'id': 'bin', 'label': 'as shipped'}],
        'units': units, 'internal': sorted(internal),
    }


# ---------------------------------------------------------------- diff
def do_diff(a, cflags):
    import cvdiff
    from types import SimpleNamespace as NS
    la, lb = os.path.basename(wpath(a.old)), os.path.basename(wpath(a.new))
    if a.kind == 'source':
        mk = lambda f: do_source(NS(file=f, cwd=a.cwd, cc=a.cc, levels=a.levels, name=None), cflags)
    else:
        mk = None
    if a.kind == 'source':
        A, B = mk(a.old), mk(a.new)
    else:
        A = do_binary(NS(file=a.old, max=a.max, name=None, reuse=a.reuse_old, keep=a.keep_old))
        B = do_binary(NS(file=a.new, max=a.max, name=None, reuse=a.reuse_new, keep=a.keep_new))
    if la == lb:      # same file name: tell them apart by folder
        la = os.path.basename(os.path.dirname(os.path.realpath(wpath(a.old)))) + '/' + la
        lb = os.path.basename(os.path.dirname(os.path.realpath(wpath(a.new)))) + '/' + lb
    data = cvdiff.diff_datasets(A, B, a.old_label or la, a.new_label or lb)
    d = data['diff']
    print('codeviz: %d unchanged, %d changed, %d added, %d removed function(s)' % (d['same'], d['changed'], d['added'], d['removed']))
    a.file = a.new
    if not a.name: a.name = re.sub(r'\.[A-Za-z0-9]+$', '', os.path.basename(wpath(a.new))) + '_diff'
    return data


# ---------------------------------------------------------------- output
def finish(data, a):
    if a.extras:
        ex = json.load(open(wpath(a.extras), encoding='utf-8'))
        for k, v in ex.items(): data[k] = v
    for u in data['units']:      # per-unit stats for the overview
        st = {'lines': sum(1 for k in u['kinds'] if k == 'code')}
        for lv, fns in u['asm'].items():
            st[lv] = sum(len(f['ins']) for f in fns)
        first = next(iter(u['asm'].values()))
        st['bytes'] = sum(x['n'] for f in first for x in f['ins'])
        st['calls'] = sorted({x['s'] for f in first for x in f['ins'] if x['c'] == 'call' and x.get('s')})
        st['watch'] = sorted({x['s'] for f in first for x in f['ins'] if x.get('w')})
        st['addr'] = first[0]['addr']
        if 'dstat' in u:
            st['d'] = u.pop('dstat')
            newest = [f for f in first if f.get('ver') != 'old'] or first      # size of the new version, not both added up
            for lv, fns in u['asm'].items():
                st[lv] = sum(len(f['ins']) for f in fns if f.get('ver') != 'old') or st[lv]
            st['bytes'] = sum(x['n'] for f in newest for x in f['ins'])
        u['stats'] = st
    name = re.sub(r'[^A-Za-z0-9_.-]+', '_', a.name or os.path.basename(wpath(a.file)))
    out = wpath(a.out) if a.out else os.path.join(HERE, 'out', name)
    os.makedirs(out, exist_ok=True)
    blob = json.dumps(data, separators=(',', ':'), ensure_ascii=False)
    tpl = open(os.path.join(HERE, 'viewer', 'template.html'), encoding='utf-8').read()
    tpl = tpl.replace('<!--TITLE-->', data['title'].replace('&', '&amp;').replace('<', '&lt;'))
    with open(os.path.join(out, 'data.json'), 'w', encoding='utf-8', newline='\n') as f: f.write(blob)
    with open(os.path.join(out, 'index.html'), 'w', encoding='utf-8', newline='\n') as f:
        f.write(tpl.replace('/*DATA*/', blob.replace('</', '<\\/')) if len(blob) < 200_000 or a.inline else tpl)
    n = sum(len(f['ins']) for u in data['units'] for f in next(iter(u['asm'].values())))
    print('codeviz: %d unit(s), %d instructions -> %s  (%s data)' % (
        len(data['units']), n, out, 'inlined' if len(blob) < 200_000 or a.inline else 'data.json beside the page, %d KB' % (len(blob) // 1024)))
    return out


# ---------------------------------------------------------------- Python API
# import codeviz; r = codeviz.analyze_source('x.c', flags=['-Iinc']); r['out'], r['summary'], r['data']
def _ns(**k):
    from types import SimpleNamespace
    base = dict(name=None, out=None, extras=None, inline=False, cwd=None, cc=None, levels='O0,O2', max=None, keep=None, reuse=None,
                old_label=None, new_label=None, keep_old=None, keep_new=None, reuse_old=None, reuse_new=None)
    base.update(k)
    return SimpleNamespace(**base)


def _flags(flags):
    return [re.sub(r'^(-I|-isystem|-include|-iquote)?([A-Za-z]:[\\/].*)$', lambda m: (m.group(1) or '') + wpath(m.group(2)), f) for f in (flags or [])]


def _done(data, a):
    out = finish(data, a)
    return {'out': out, 'page': os.path.join(out, 'index.html'), 'summary': summary(data), 'data': data}


def analyze_source(file, flags=None, **opts):
    """Compile one C/C++ file at each level and build its page. opts: levels='O0,O2', cwd, cc, name, out, extras, inline."""
    a = _ns(file=file, **opts)
    return _done(do_source(a, _flags(flags)), a)


def analyze_binary(file, **opts):
    """Decompile a binary with Ghidra and build its page. opts: max, keep, reuse, name, out, extras, inline."""
    a = _ns(file=file, **opts)
    return _done(do_binary(a), a)


def diff(kind, old, new, flags=None, **opts):
    """Compare two versions. kind: 'source' or 'binary'. opts: levels, cwd, cc, old_label, new_label, keep_old, keep_new,
    reuse_old, reuse_new, max, name, out, extras, inline."""
    if kind not in ('source', 'binary'): die("kind must be 'source' or 'binary'", 2)
    a = _ns(kind=kind, old=old, new=new, **opts)
    return _done(do_diff(a, _flags(flags)), a)


def summary(data):
    """The short version of a dataset: what a script or an agent usually wants. No source text, no instructions."""
    lv0 = data['levels'][0]['id']
    units = []
    for u in data['units']:
        st = u.get('stats', {})
        row = {'name': u['name'], 'lines': st.get('lines'), 'bytes': st.get('bytes'),
               'instructions': {l['id']: st.get(l['id']) for l in data['levels']},
               'functions': [f['name'] for f in u['funcs']], 'calls': st.get('calls', []), 'calls_worth_a_look': st.get('watch', [])}
        if 'd' in st:
            d = st['d']
            row['diff'] = {'status': d['status'], 'instructions_added': d['ia'], 'instructions_removed': d['ir'],
                           'lines_added': d['la'], 'lines_removed': d['lr'], 'gained_check': bool(d['check']), 'lost_check': bool(d['uncheck']),
                           'calls_added': d['calls_add'], 'calls_removed': d['calls_rem']}
            if d.get('was'): row['diff']['paired_with_old'] = d['was']; row['diff']['paired_by'] = d.get('how')
            if d.get('fns'):
                row['diff']['functions'] = [{'name': f['name'], 'status': f['status'], 'instructions_added': f['ia'],
                                             'instructions_removed': f['ir'], 'gained_check': bool(f['check'])} for f in d['fns']]
        units.append(row)
    out = {'title': data['title'], 'kind': data['kind'], 'levels': [l['label'] for l in data['levels']],
           'unit_count': len(units), 'instruction_count': sum((r['instructions'].get(lv0) or 0) for r in units), 'units': units}
    if data.get('diff'):
        out['diff'] = data['diff']
        fl = [(r['name'], f) for r in units for f in (r['diff'].get('functions') or [dict(r['diff'], name=r['name'])])]
        out['diff']['gained_check'] = [f['name'] for _, f in fl if f.get('gained_check') and f.get('status') == 'changed']
    return out


def main():
    argv = sys.argv[1:]
    cflags = []
    if '--' in argv:
        i = argv.index('--'); argv, cflags = argv[:i], argv[i + 1:]
        cflags = _flags(cflags)      # Windows paths inside compiler flags too: -ID:/inc, -I D:/inc
    ap = argparse.ArgumentParser(description=__doc__.split('\n')[0])
    sub = ap.add_subparsers(dest='cmd', required=True)
    for nm in ('source', 'binary'):
        s = sub.add_parser(nm)
        s.add_argument('file')
        s.add_argument('--name', help='display name (default: the file name)')
        s.add_argument('--out', help='output folder (default: out/<name>)')
        s.add_argument('--extras', help='JSON merged over the result: title, lede, tour, security, alias')
        s.add_argument('--inline', action='store_true', help='always put the data inside index.html')
        if nm == 'source':
            s.add_argument('--levels', default='O0,O2')
            s.add_argument('--cwd', help='directory to compile in (for relative -I flags)')
            s.add_argument('--cc', help='compiler (default gcc, or g++ for C++)')
        else:
            s.add_argument('--max', type=int, help='only the first N functions')
            s.add_argument('--keep', help='also save the raw Ghidra export here')
            s.add_argument('--reuse', help='use a raw Ghidra export saved with --keep instead of running Ghidra')
    s = sub.add_parser('diff')
    s.add_argument('kind', choices=['source', 'binary'])
    s.add_argument('old'); s.add_argument('new')
    for o in ('--name', '--out', '--extras', '--cwd', '--cc', '--old-label', '--new-label',
              '--keep-old', '--keep-new', '--reuse-old', '--reuse-new'):
        s.add_argument(o)
    s.add_argument('--levels', default='O0,O2'); s.add_argument('--max', type=int); s.add_argument('--inline', action='store_true')
    s = sub.add_parser('serve', help='run the local HTTP API (see API.md)')
    s.add_argument('--port', type=int, default=8770)
    s.add_argument('--offline', action='store_true', help='serve pages with a local copy of three.js')
    a = ap.parse_args(argv)
    try:
        if a.cmd == 'serve':
            import cvapi
            return cvapi.serve(a.port, a.offline)
        data = do_source(a, cflags) if a.cmd == 'source' else do_binary(a) if a.cmd == 'binary' else do_diff(a, cflags)
        finish(data, a)
    except CodevizError as e:
        print('codeviz: %s' % e, file=sys.stderr)
        sys.exit(e.code)


if __name__ == '__main__':
    main()
