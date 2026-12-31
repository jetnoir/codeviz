# codeviz API

Two ways to drive codeviz from your own scripts or from an AI agent:

1. **HTTP API**: start a small local server and send it JSON. Works from anything (PowerShell, curl, Python, another Claude session). This is built into `codeviz.exe`.
2. **Command line**: `codeviz-cli.exe source|binary|diff …`, with exit codes. See the README.
3. **Python API**: the original Python version can still be imported inside WSL. It is the reference implementation, kept for testing.

Both do the same three jobs as the command line: `source`, `binary`, `diff`.

---

## HTTP API

### 1. Start it

```powershell
D:\codeviz\codeviz-cli.exe serve
```

It prints `codeviz API on http://127.0.0.1:8770` and keeps running in that window. Press Ctrl+C to stop it. Use `--port 9000` for a different port. Pages it serves use the built-in copy of the 3D library, so they work with no internet.

The desktop app runs this same API for itself on a private port, so you don't need `serve` just to use the app.

### 2. Check it's up

```powershell
Invoke-RestMethod http://127.0.0.1:8770/api/health
```

Opening http://127.0.0.1:8770/api in a browser lists every endpoint.

### 3. Build a page

From source (takes a second or two, so it waits and returns the finished job):

```powershell
$r = Invoke-RestMethod -Method Post -Uri http://127.0.0.1:8770/api/source -ContentType 'application/json' -Body (@{ file = 'D:\some\file.c'; flags = @('-ID:\some\include') } | ConvertTo-Json)
```

Then `$r.status` is `done`, `$r.result.page` is the page's address (add it to `http://127.0.0.1:8770`), and `$r.result.summary` is the short JSON summary.

From a binary (Ghidra takes a minute or two, so this returns straight away with a job id):

```powershell
$j = Invoke-RestMethod -Method Post -Uri http://127.0.0.1:8770/api/binary -ContentType 'application/json' -Body (@{ file = 'D:\some\program.exe' } | ConvertTo-Json)
```

Wait for it (up to 300 seconds here):

```powershell
$r = Invoke-RestMethod "http://127.0.0.1:8770/api/jobs/$($j.id)?wait=300"
```

Compare two versions:

```powershell
$r = Invoke-RestMethod -Method Post -Uri http://127.0.0.1:8770/api/diff -ContentType 'application/json' -Body (@{ kind = 'source'; old = 'D:\v1\file.c'; new = 'D:\v2\file.c' } | ConvertTo-Json)
```

`$r.result.summary.diff.gained_check` lists the functions that gained a compare-and-branch: the first place to look for a security fix.

The same thing with curl:

```
curl -s -X POST http://127.0.0.1:8770/api/source -H "Content-Type: application/json" -d "{\"file\": \"D:/some/file.c\"}"
```

### Endpoints

| Call | Body / notes | Returns |
|---|---|---|
| `GET /api/health` | | `{ok, queued, jobs, tools}`: `tools` says whether the compiler, Ghidra and Java were found |
| `GET /api` | | The list of endpoints |
| `POST /api/source` | `file` (required), `flags` (list), `levels` (`"O0,O2"`), `cwd`, `cc`, `name`, `extras`, `wait` | A job |
| `POST /api/binary` | `file` (required), `max`, `keep`, `reuse`, `name`, `extras`, `wait` | A job |
| `POST /api/diff` | `kind` (`source` or `binary`), `old`, `new` (all required); `flags`, `levels`, `cwd`, `old_label`, `new_label`, `keep_old`, `keep_new`, `reuse_old`, `reuse_new`, `name`, `wait` | A job |
| `GET /api/jobs` | | All jobs, newest first (last 200) |
| `GET /api/jobs/<id>` | `?wait=30` waits up to 30 s for it to finish | One job |
| `GET /api/pages` | | Every page built so far |
| `GET /api/pages/<name>/summary` | | The short summary |
| `GET /api/pages/<name>/data` | | The full dataset the page draws |
| `POST /api/pages/<name>/delete` | `{}` | Deletes that page's folder |
| `GET /api/settings` / `POST /api/settings` | `ghidra_dir`, `java_home`, `wsl_distro`, `out_dir` | The settings, and the tools found with them |
| `GET /pages/<name>/` | | The page itself |

- **Paths** can be Windows (`D:\x\y.c`, `D:/x/y.c`) or WSL (`/mnt/d/x/y.c`, `/home/me/y.c`).
- **Every POST needs `Content-Type: application/json`**, even with an empty body (`{}`).
- **`name`** is the page's folder under `D:\codeviz\out\`. If you leave it out, it's taken from the file name. Building again with the same name replaces that page.
- **`wait`**: `true` waits for the job (up to 10 minutes), `false` returns at once, a number waits that many seconds. Default: wait for everything except a binary that needs a fresh Ghidra run.
- **`keep` / `reuse`** (and the `_old` / `_new` versions) save and reload the slow Ghidra step, as on the command line.

### A job

```json
{
  "id": "3f9c2a71b0de", "kind": "diff", "name": "file_diff",
  "status": "done",
  "seconds": 0.4,
  "result": {
    "page": "/pages/file_diff/",
    "summary_url": "/api/pages/file_diff/summary",
    "data": "/api/pages/file_diff/data",
    "folder": "D:\\codeviz\\out\\file_diff",
    "summary": { "...": "see below" }
  }
}
```

`status` is `queued`, `running`, `done` or `failed`. While it runs, `message` says what it is doing (for example "Ghidra is analysing program.exe"). A failed job has `error` with the reason (for a compile error, the compiler's own message). Jobs run one at a time, in order.

### The summary

Small enough to read or hand to a model. No source text, no instructions. This shows the shape; the numbers are only examples.

```json
{
  "title": "old.c → new.c: what changed", "kind": "source", "levels": ["gcc -O0", "gcc -O2"],
  "unit_count": 1, "instruction_count": 137,
  "diff": { "same": 1, "changed": 1, "added": 0, "removed": 0, "gained_check": ["fix"] },
  "units": [{
    "name": "new.c", "lines": 6, "bytes": 310, "instructions": {"O0": 60, "O2": 41},
    "functions": ["keep", "fix"], "calls": [], "calls_worth_a_look": [],
    "diff": { "status": "changed", "instructions_added": 9, "instructions_removed": 2, "lines_added": 1, "lines_removed": 0,
              "gained_check": true, "lost_check": false, "calls_added": [], "calls_removed": [],
              "functions": [{"name": "fix", "status": "changed", "instructions_added": 9, "instructions_removed": 2, "gained_check": true}] }
  }]
}
```

For a binary there is one unit per function, and `diff.paired_with_old` / `paired_by` say how a nameless function was matched.

### Status codes

| Code | Meaning |
|---|---|
| 200 | Done (or a plain read worked) |
| 202 | Accepted, still queued or running: poll `GET /api/jobs/<id>` |
| 400 | Bad request: missing field, bad JSON, or the input file doesn't exist |
| 403 | Refused: not from this computer, or from a web page |
| 404 | No such endpoint, job or page |
| 415 | The body wasn't sent as `application/json` |
| 422 | The job ran and failed (for example a compile error). The reason is in `error` |

### Safety

- It listens on **this computer only** (127.0.0.1). Other machines can't reach it.
- There's **no login**. Any program on this PC can use it, and it will read and compile whatever file it's pointed at. Don't forward the port or run it on a shared machine.
- It **refuses web pages**: requests with an `Origin` header, a wrong `Host`, or a body that isn't `application/json` get 403 or 415. That stops a site you happen to visit from driving it.
- It **only writes inside the output folder** (`D:\codeviz\out\` unless you changed it in Settings). A `name` can't escape that folder, and delete only removes a page folder inside it.
- Nothing is published or sent anywhere. Pages stay local until you publish one yourself.

---

## Python API (the reference version)

The Go program has no Python bindings: from Python, call the HTTP API or run `codeviz-cli.exe`. The original Python implementation can still be imported. Run it inside WSL (it needs gcc, and Ghidra for binaries):

```python
import sys; sys.path.insert(0, '/mnt/d/codeviz')
import codeviz

r = codeviz.analyze_source('/mnt/d/some/file.c', flags=['-I/mnt/d/some/include'])
r = codeviz.analyze_binary('/mnt/d/some/program', keep='/tmp/program.ghidra.json')
r = codeviz.diff('binary', '/mnt/d/old/prog', '/mnt/d/new/prog')
```

Each returns a dict:

| Key | What |
|---|---|
| `out` | The folder the page was written to |
| `page` | Path to `index.html` |
| `summary` | The short summary (same as the HTTP one) |
| `data` | The full dataset |

Options are keyword arguments with the same names as the command line, with underscores: `levels='O0,O2'`, `cwd`, `cc`, `name`, `out`, `extras`, `inline`, `max`, `keep`, `reuse`, `old_label`, `new_label`, `keep_old`, `keep_new`, `reuse_old`, `reuse_new`. Windows-style paths work here too.

Failures raise `codeviz.CodevizError`. Its `.code` is 2 for bad input (such as a missing file) and 1 for a step that failed (such as a compile error). Nothing is written when it raises.

`codeviz.summary(data)` turns any dataset (for example a saved `data.json`) into the short summary.

### The same question from any language, through the HTTP API

```python
import json, urllib.request
def post(path, body):
    req = urllib.request.Request('http://127.0.0.1:8770' + path, json.dumps(body).encode(), {'Content-Type': 'application/json'})
    return json.load(urllib.request.urlopen(req))
job = post('/api/diff', {'kind': 'binary', 'old': r'D:\old\prog.exe', 'new': r'D:\new\prog.exe', 'wait': True})
print(job['result']['summary']['diff']['gained_check'])
```

### Example (Python reference version): which functions did a patch harden?

```python
r = codeviz.diff('binary', 'old/prog', 'new/prog')
for u in r['summary']['units']:
    d = u['diff']
    if d['status'] == 'changed' and d['gained_check']:
        print(u['name'], '+%d -%d instructions' % (d['instructions_added'], d['instructions_removed']))
print('page:', r['page'])
```
