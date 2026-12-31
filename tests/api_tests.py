r"""Tests for the Python API and the HTTP API. Starts its own server on a spare port. Exit 1 on any failure.
Usage (WSL, Python reference):  python3 -I tests/api_tests.py
Usage (Windows, the Go program): python -I tests\api_tests.py --exe D:\codeviz\codeviz-cli.exe"""
import json, os, subprocess, sys, tempfile, time, urllib.request, urllib.error
ROOT = os.path.dirname(os.path.dirname(os.path.abspath(__file__)))
sys.path.insert(0, ROOT)
EXE = sys.argv[sys.argv.index('--exe') + 1] if '--exe' in sys.argv else None
if not EXE: import codeviz
if hasattr(sys.stdout, 'reconfigure'): sys.stdout.reconfigure(encoding='utf-8')

PORT = 8791
BASE = 'http://127.0.0.1:%d' % PORT
T = tempfile.mkdtemp()
OLD = os.path.join(T, 'old.c'); NEW = os.path.join(T, 'new.c')
open(OLD, 'w').write('int keep(int a) { return a + 1; }\nint fix(char *d, const char *s, int n) {\n  for (int i = 0; i < n; i++) d[i] = s[i];\n  return n;\n}\n')
open(NEW, 'w').write('int keep(int a) { return a + 1; }\nint fix(char *d, const char *s, int n) {\n  if (n > 16) return -1;\n  for (int i = 0; i < n; i++) d[i] = s[i];\n  return n;\n}\n')
fails = []


def check(name, cond, detail=''):
    print('  %s  %s' % ('ok   ' if cond else 'FAIL ', name) + ('' if cond else '  ' + str(detail)[:300]))
    if not cond: fails.append(name)


def call(method, path, body=None, headers=None):
    h = {'Content-Type': 'application/json'} if body is not None else {}
    h.update(headers or {})
    data = body if isinstance(body, bytes) else json.dumps(body).encode() if body is not None else None
    req = urllib.request.Request(BASE + path, data=data, method=method, headers=h)
    try:
        with urllib.request.urlopen(req, timeout=120) as r:
            raw = r.read(); return r.status, (json.loads(raw) if 'json' in r.headers.get('Content-Type', '') else raw)
    except urllib.error.HTTPError as e:
        raw = e.read()
        try: return e.code, json.loads(raw)
        except ValueError: return e.code, raw


if not EXE:
  print('Python API')
  r = codeviz.analyze_source(NEW, out=os.path.join(T, 'p1'))
  check('analyze_source returns out, page, summary, data', os.path.isfile(r['page']) and r['summary']['unit_count'] == 1 and r['data']['format'] == 1)
  check('summary lists the functions', r['summary']['units'][0]['functions'] == ['keep', 'fix'], r['summary']['units'][0]['functions'])
  r = codeviz.diff('source', OLD, NEW, out=os.path.join(T, 'p2'))
  check('diff summary names the function that gained a check', r['summary']['diff']['gained_check'] == ['fix'], r['summary']['diff'])
  try:
      codeviz.analyze_source('/nonexistent.c'); check('missing file raises CodevizError', False)
  except codeviz.CodevizError as e:
      check('missing file raises CodevizError with code 2', e.code == 2, e.code)

print('HTTP API')
srv = subprocess.Popen(([EXE] if EXE else [sys.executable, '-I', os.path.join(ROOT, 'codeviz.py')]) + ['serve', '--port', str(PORT)], stdout=subprocess.DEVNULL, stderr=subprocess.DEVNULL)
made = []
try:
    for _ in range(50):
        try:
            if call('GET', '/api/health')[0] == 200: break
        except Exception: time.sleep(.1)
    s, b = call('GET', '/api/health'); check('health', s == 200 and b['ok'] is True, b)
    s, b = call('GET', '/api'); check('GET /api lists endpoints', s == 200 and 'POST /api/diff' in b['endpoints'], b)
    s, b = call('POST', '/api/source', {'file': NEW, 'name': '_apitest_src'}); made.append('_apitest_src')
    check('POST /api/source waits and finishes', s == 200 and b['status'] == 'done' and b['result']['summary']['unit_count'] == 1, b)
    jid = b['id']
    s, b2 = call('GET', '/api/jobs/' + jid); check('GET /api/jobs/<id>', s == 200 and b2['status'] == 'done' and 'event' not in b2, b2)
    s, b2 = call('GET', '/api/jobs'); check('GET /api/jobs lists it', s == 200 and any(j['id'] == jid for j in b2))
    s, page = call('GET', b['result']['page']); check('the page is served', s == 200 and b'<canvas' in page)
    s, b2 = call('GET', b['result']['summary_url']); check('summary endpoint', s == 200 and b2['units'][0]['functions'] == ['keep', 'fix'], b2)
    s, b2 = call('GET', b['result']['data']); check('data endpoint', s == 200 and b2['format'] == 1)
    s, b = call('POST', '/api/diff', {'kind': 'source', 'old': OLD, 'new': NEW, 'name': '_apitest_diff'}); made.append('_apitest_diff')
    check('POST /api/diff finds the fix', s == 200 and b['result']['summary']['diff']['gained_check'] == ['fix'], b)
    s, b = call('POST', '/api/source', {'file': NEW, 'name': '_apitest_async', 'wait': False}); made.append('_apitest_async')
    check('wait:false returns 202 straight away', s == 202 and b['status'] in ('queued', 'running'), (s, b.get('status')))
    s, b = call('GET', '/api/jobs/%s?wait=60' % b['id']); check('?wait= blocks until done', s == 200 and b['status'] == 'done', b.get('status'))
    s, b = call('GET', '/api/pages'); check('GET /api/pages', s == 200 and any(p['name'] == '_apitest_diff' and p['is_diff'] for p in b))
    s, b = call('POST', '/api/source', {'file': '/nonexistent.c'}); check('missing file -> 400 with the reason', s == 400 and 'no such source file' in b.get('error', ''), (s, b))
    open(os.path.join(T, 'broken.c'), 'w').write('int f( {')
    s, b = call('POST', '/api/source', {'file': os.path.join(T, 'broken.c'), 'name': '_apitest_broken'})
    check('compile error -> 422 with the compiler output', s == 422 and b['status'] == 'failed' and 'error' in b, (s, b))
    check('a failed job writes no page', not os.path.exists(os.path.join(ROOT, 'out', '_apitest_broken', 'index.html')))
    s, b = call('POST', '/api/source', {}); check('missing "file" -> 400', s == 400, (s, b))
    s, b = call('POST', '/api/source', b'{not json'); check('bad JSON -> 400', s == 400, (s, b))
    s, b = call('POST', '/api/source', {'file': NEW}, {'Content-Type': 'text/plain'}); check('non-JSON content type refused (415)', s == 415, s)
    s, b = call('POST', '/api/source', {'file': NEW}, {'Origin': 'https://evil.example'}); check('requests from a web page refused (403)', s == 403, s)
    s, b = call('GET', '/api/health', headers={'Host': 'evil.example'}); check('wrong Host refused (403)', s == 403, s)
    s, b = call('GET', '/pages/..%2f..%2fcodeviz.py'); check('no path escape from /pages', s == 404, s)
    s, b = call('GET', '/api/pages/nope/summary'); check('unknown page -> 404', s == 404, s)
    s, b = call('POST', '/api/source', {'file': NEW, 'name': '../../x'}); made.append('.._.._x')
    check('a name cannot leave out/', s == 200 and os.path.realpath(b['result']['folder']).startswith(os.path.realpath(os.path.join(ROOT, 'out')) + os.sep), b.get('result', b))
    made.append(os.path.basename(b['result']['folder']) if s == 200 else '')
finally:
    srv.terminate()
    import shutil
    for n in set(made):
        if n and (n.startswith('_apitest') or n.strip('._') == 'x' or n == '_x' or 'x' == n.replace('.', '').replace('_', '')):
            shutil.rmtree(os.path.join(ROOT, 'out', n), ignore_errors=True)
    shutil.rmtree(T, ignore_errors=True)
print()
if fails: print('API TESTS FAILED: %s' % fails); sys.exit(1)
print('api tests passed')
