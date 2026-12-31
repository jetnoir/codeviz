"""Unit tests for the pure helpers in codeviz.py."""
import os, sys
sys.path.insert(0, os.path.dirname(os.path.dirname(os.path.abspath(__file__))))
import codeviz as cv

# lexer: comments and strings are blanked, structure kept
src = ['int a; /* { */', 'char *s = "}{"; // {', '/* multi', '   line { */ int b;', "char c = '{';"]
clean, only = cv.strip_c(src)
assert [len(x) for x in clean[:1]] == [len(src[0])], clean
assert '{' not in ''.join(clean) and '}' not in ''.join(clean), clean
assert only == [False, False, True, False, False], only
assert 'int b;' in clean[3]

# function finder: lwIP style (type on its own line), prototypes skipped, braces in dead code ignored
code = ['static void later(int x);', '', 'void', 'first(int a)', '{', '  if (a) { a++; }', '}', '',
        'static void later(int x) {', '  x++;', '}']
clean, _ = cv.strip_c(code)
kinds = ['code' if c.strip() else 'blank' for c in clean]
fs = cv.find_functions({'first': 6, 'later': 10}, clean, kinds)
assert [(f['name'], f['start'], f['end']) for f in fs] == [('first', 3, 7), ('later', 9, 11)], fs

# classifier
for m, want in [('mov', 'move'), ('lea', 'move'), ('add', 'alu'), ('cmp', 'cmp'), ('je', 'jcc'), ('jmp', 'jmp'),
                ('call', 'call'), ('ret', 'ret'), ('push', 'stack'), ('nop', 'pad'), ('cmovbe', 'cmp'), ('bl', 'call')]:
    assert cv.classify(m) == want, (m, cv.classify(m))
assert cv.classify('jmp', 'call') == 'call'       # Ghidra's flow kind wins

# Windows paths
assert cv.wpath(r'D:\a\b.c') == '/mnt/d/a/b.c' and cv.wpath('/x/y') == '/x/y'
print('unit tests passed')
