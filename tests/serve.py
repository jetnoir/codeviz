"""Local test server: serves out/ and swaps the CDN three.js for the local copy, so pages work offline.
Usage: python -I serve.py [port]"""
import http.server, os, sys

ROOT = os.path.join(os.path.dirname(os.path.dirname(os.path.abspath(__file__))), 'out')
LIB = os.path.join(os.path.dirname(os.path.abspath(__file__)), 'lib')
SWAP = {b'https://cdnjs.cloudflare.com/ajax/libs/three.js/r128/three.min.js': b'/_lib/three.min.js',
        b'https://cdn.jsdelivr.net/npm/three@0.128.0/examples/js/controls/OrbitControls.js': b'/_lib/OrbitControls.js'}


class H(http.server.SimpleHTTPRequestHandler):
    def __init__(self, *a, **k):
        super().__init__(*a, directory=ROOT, **k)

    def do_GET(self):
        path = self.path.split('?')[0].split('#')[0]
        if path.startswith('/_lib/'):
            return self.send_bytes(open(os.path.join(LIB, os.path.basename(path)), 'rb').read(), 'text/javascript')
        if path.endswith('/'):
            path += 'index.html'
        full = os.path.normpath(os.path.join(ROOT, path.lstrip('/')))
        if full.startswith(ROOT) and full.endswith('.html') and os.path.isfile(full):
            body = open(full, 'rb').read()
            for a, b in SWAP.items():
                body = body.replace(a, b)
            return self.send_bytes(body, 'text/html; charset=utf-8')
        return super().do_GET()

    def send_bytes(self, body, ctype):
        self.send_response(200)
        self.send_header('Content-Type', ctype)
        self.send_header('Content-Length', str(len(body)))
        self.send_header('Cache-Control', 'no-store')
        self.end_headers()
        self.wfile.write(body)

    def log_message(self, *a):
        pass


http.server.ThreadingHTTPServer(('127.0.0.1', int(sys.argv[1]) if len(sys.argv) > 1 else 8766), H).serve_forever()
