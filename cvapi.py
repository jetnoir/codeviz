"""cvapi - the local HTTP API for codeviz. Start it with:  codeviz serve [--port 8770] [--offline]

It listens on this computer only (127.0.0.1). There is no login: anything that can reach the port can ask it
to read and compile files, so it refuses requests that come from web pages (wrong Host, an Origin header, or a
body that is not application/json). Jobs run one at a time. Full instructions: API.md.
"""
import http.server, json, os, queue, re, threading, time, traceback, uuid
import codeviz

OUT = os.path.join(codeviz.HERE, 'out')
LIB = os.path.join(codeviz.HERE, 'tests', 'lib')
SWAP = {b'https://cdnjs.cloudflare.com/ajax/libs/three.js/r128/three.min.js': b'/_lib/three.min.js',
        b'https://cdn.jsdelivr.net/npm/three@0.128.0/examples/js/controls/OrbitControls.js': b'/_lib/OrbitControls.js'}
JOBS, ORDER, Q, LOCK = {}, [], queue.Queue(), threading.Lock()
OFFLINE = False
SAFE = re.compile(r'^[A-Za-z0-9_.-]+$')

HELP = {
    'service': 'codeviz', 'docs': 'API.md',
    'endpoints': {
        'GET /api/health': 'is it up',
        'POST /api/source': '{file, flags?, levels?, cwd?, cc?, name?, extras?, wait?} -> job',
        'POST /api/binary': '{file, max?, name?, extras?, reuse?, keep?, wait?} -> job',
        'POST /api/diff': '{kind: source|binary, old, new, flags?, levels?, cwd?, old_label?, new_label?, reuse_old?, reuse_new?, keep_old?, keep_new?, name?, wait?} -> job',
        'GET /api/jobs': 'all jobs, newest first',
        'GET /api/jobs/<id>': 'one job (add ?wait=30 to wait up to 30 s for it to finish)',
        'GET /api/pages': 'every page that has been built',
        'GET /api/pages/<name>/summary': 'short JSON: functions, sizes, calls, diff signals',
        'GET /api/pages/<name>/data': 'the full dataset the page draws',
        'GET /pages/<name>/': 'the page itself',
    },
}


class Bad(Exception):
    def __init__(self, status, msg):
        super().__init__(msg); self.status = status


def _name(req, default):
    n = re.sub(r'[^A-Za-z0-9_.-]+', '_', str(req.get('name') or default)).strip('.')
    if not n or not SAFE.match(n): raise Bad(400, 'bad name')
    return n


def _need(req, *keys):
    for k in keys:
        if not isinstance(req.get(k), str) or not req[k]: raise Bad(400, 'missing "%s"' % k)


def _base(p):
    return os.path.basename(codeviz.wpath(p))


def _run(job):
    """Do one job. Pages always land in out/<name>: the HTTP API never writes anywhere else."""
    r, kind = job['request'], job['kind']
    out = os.path.join(OUT, job['name'])
    common = dict(name=job['name'], out=out, extras=r.get('extras'))
    if kind == 'source':
        res = codeviz.analyze_source(r['file'], flags=r.get('flags'), levels=r.get('levels') or 'O0,O2', cwd=r.get('cwd'), cc=r.get('cc'), **common)
    elif kind == 'binary':
        res = codeviz.analyze_binary(r['file'], max=r.get('max'), reuse=r.get('reuse'), keep=r.get('keep'), **common)
    else:
        res = codeviz.diff(r['kind'], r['old'], r['new'], flags=r.get('flags'), levels=r.get('levels') or 'O0,O2', cwd=r.get('cwd'), cc=r.get('cc'),
                           max=r.get('max'), old_label=r.get('old_label'), new_label=r.get('new_label'),
                           reuse_old=r.get('reuse_old'), reuse_new=r.get('reuse_new'), keep_old=r.get('keep_old'), keep_new=r.get('keep_new'), **common)
    return {'name': job['name'], 'folder': out, 'page': '/pages/%s/' % job['name'], 'data': '/api/pages/%s/data' % job['name'],
            'summary_url': '/api/pages/%s/summary' % job['name'], 'summary': res['summary']}


def _worker():
    while True:
        job = Q.get()
        job['status'] = 'running'; job['started'] = time.time()
        try:
            job['result'] = _run(job); job['status'] = 'done'
        except codeviz.CodevizError as e:
            job['status'] = 'failed'; job['error'] = str(e); job['bad_input'] = e.code == 2
        except Exception as e:                                   # a bug: say so, keep serving
            job['status'] = 'failed'; job['error'] = 'internal error: %s' % e; traceback.print_exc()
        job['finished'] = time.time(); job['seconds'] = round(job['finished'] - job['started'], 1)
        job['event'].set()


def _public(job):
    return {k: v for k, v in job.items() if k != 'event'}


def _submit(kind, req):
    if not isinstance(req, dict): raise Bad(400, 'the body must be a JSON object')
    if 'flags' in req and not (isinstance(req['flags'], list) and all(isinstance(f, str) for f in req['flags'])):
        raise Bad(400, '"flags" must be a list of strings')
    if kind == 'diff':
        _need(req, 'kind', 'old', 'new')
        if req['kind'] not in ('source', 'binary'): raise Bad(400, '"kind" must be "source" or "binary"')
        default = re.sub(r'\.[A-Za-z0-9]+$', '', _base(req['new'])) + '_diff'
        slow = req['kind'] == 'binary' and not (req.get('reuse_old') and req.get('reuse_new'))
    else:
        _need(req, 'file')
        default = _base(req['file']); slow = kind == 'binary' and not req.get('reuse')
    job = {'id': uuid.uuid4().hex[:12], 'kind': kind, 'name': _name(req, default), 'status': 'queued', 'request': req,
           'created': time.time(), 'event': threading.Event()}
    with LOCK:
        JOBS[job['id']] = job; ORDER.insert(0, job['id'])
        for old in ORDER[200:]: JOBS.pop(old, None)
        del ORDER[200:]
    Q.put(job)
    wait = req.get('wait', not slow)
    if wait: job['event'].wait(600 if wait is True else float(wait))
    return job


def _page_info(name):
    p = os.path.join(OUT, name, 'data.json')
    if not SAFE.match(name) or not os.path.isfile(p): raise Bad(404, 'no such page: %s' % name)
    return json.load(open(p, encoding='utf-8'))


class H(http.server.BaseHTTPRequestHandler):
    server_version = 'codeviz'

    def log_message(self, fmt, *a):
        print('api: ' + fmt % a)

    def send(self, status, body, ctype='application/json; charset=utf-8'):
        if not isinstance(body, bytes): body = json.dumps(body, ensure_ascii=False, indent=1).encode('utf-8')
        self.send_response(status)
        self.send_header('Content-Type', ctype); self.send_header('Content-Length', str(len(body)))
        self.send_header('Cache-Control', 'no-store'); self.send_header('X-Content-Type-Options', 'nosniff')
        self.end_headers(); self.wfile.write(body)

    def guard(self, write):
        host = (self.headers.get('Host') or '').split(':')[0]
        if host not in ('127.0.0.1', 'localhost', '[::1]'): raise Bad(403, 'this API only answers on localhost')
        if write:
            if self.headers.get('Origin'): raise Bad(403, 'requests from web pages are refused')
            if (self.headers.get('Content-Type') or '').split(';')[0].strip().lower() != 'application/json':
                raise Bad(415, 'send the body as application/json')

    def handle_one(self, fn, write=False):
        try:
            self.guard(write); fn()
        except Bad as e:
            self.send(e.status, {'error': str(e)})
        except (BrokenPipeError, ConnectionResetError):
            pass
        except Exception as e:
            traceback.print_exc(); self.send(500, {'error': 'internal error: %s' % e})

    def do_GET(self): self.handle_one(self.get)
    def do_POST(self): self.handle_one(self.post, True)

    def post(self):
        path = self.path.split('?')[0].rstrip('/')
        kind = {'/api/source': 'source', '/api/binary': 'binary', '/api/diff': 'diff'}.get(path)
        if not kind: raise Bad(404, 'no such endpoint (GET /api lists them)')
        n = int(self.headers.get('Content-Length') or 0)
        if n > 1_000_000: raise Bad(413, 'body too large')
        try: req = json.loads(self.rfile.read(n).decode('utf-8') or '{}')
        except ValueError: raise Bad(400, 'the body is not valid JSON')
        job = _submit(kind, req)
        self.send(200 if job['status'] == 'done' else 202 if job['status'] in ('queued', 'running') else 400 if job.get('bad_input') else 422, _public(job))

    def get(self):
        path, _, qs = self.path.partition('?')
        path = path.rstrip('/') or '/'
        if path in ('/', '/api'): return self.send(200, HELP)
        if path == '/api/health': return self.send(200, {'ok': True, 'queued': Q.qsize(), 'jobs': len(JOBS)})
        if path == '/api/jobs': return self.send(200, [_public(JOBS[i]) for i in ORDER if i in JOBS])
        m = re.match(r'^/api/jobs/([0-9a-f]+)$', path)
        if m:
            job = JOBS.get(m.group(1))
            if not job: raise Bad(404, 'no such job')
            w = re.search(r'(?:^|&)wait=(\d+)', qs)
            if w: job['event'].wait(min(600, int(w.group(1))))
            return self.send(200, _public(job))
        if path == '/api/pages':
            rows = []
            for n in sorted(os.listdir(OUT)) if os.path.isdir(OUT) else []:
                p = os.path.join(OUT, n, 'data.json')
                if SAFE.match(n) and os.path.isfile(p):
                    try: d = json.load(open(p, encoding='utf-8'))
                    except ValueError: continue
                    rows.append({'name': n, 'title': d.get('title'), 'kind': d.get('kind'), 'is_diff': bool(d.get('diff')), 'units': len(d.get('units', [])),
                                 'page': '/pages/%s/' % n, 'summary_url': '/api/pages/%s/summary' % n, 'built': int(os.path.getmtime(p))})
            return self.send(200, rows)
        m = re.match(r'^/api/pages/([^/]+)/(summary|data)$', path)
        if m:
            d = _page_info(m.group(1))
            return self.send(200, codeviz.summary(d) if m.group(2) == 'summary' else d)
        if path.startswith('/_lib/') and OFFLINE:
            f = os.path.join(LIB, os.path.basename(path))
            if os.path.isfile(f): return self.send(200, open(f, 'rb').read(), 'text/javascript')
        m = re.match(r'^/pages/([^/]+)(?:/(index\.html|data\.json))?$', path)
        if m:
            name, fname = m.group(1), m.group(2) or 'index.html'
            f = os.path.join(OUT, name, fname)
            if not SAFE.match(name) or not os.path.isfile(f): raise Bad(404, 'no such page: %s' % name)
            if not m.group(2) and not self.path.split('?')[0].endswith('/'):       # so data.json resolves beside the page
                self.send_response(301); self.send_header('Location', '/pages/%s/' % name); self.send_header('Content-Length', '0'); self.end_headers(); return
            body = open(f, 'rb').read()
            if fname == 'index.html' and OFFLINE:
                for a, b in SWAP.items(): body = body.replace(a, b)
            return self.send(200, body, 'text/html; charset=utf-8' if fname == 'index.html' else 'application/json; charset=utf-8')
        raise Bad(404, 'no such endpoint (GET /api lists them)')


def serve(port=8770, offline=False):
    global OFFLINE
    OFFLINE = offline
    os.makedirs(OUT, exist_ok=True)
    threading.Thread(target=_worker, daemon=True).start()
    srv = http.server.ThreadingHTTPServer(('127.0.0.1', port), H)
    print('codeviz API on http://127.0.0.1:%d  (this computer only; Ctrl+C to stop; GET /api for the list of endpoints)' % port, flush=True)
    try: srv.serve_forever()
    except KeyboardInterrupt: print('\nstopped')
    return 0
