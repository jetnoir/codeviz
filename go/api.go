package main

// The local HTTP API, and the back end of the desktop app (which is this same API plus a home screen).
// It listens on this computer only. There is no login, so it refuses requests that come from web pages
// (wrong Host, a foreign Origin, or a body that is not application/json). Jobs run one at a time.

import (
	"crypto/rand"
	_ "embed"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
)

//go:embed assets/three.min.js
var libThree []byte

//go:embed assets/OrbitControls.js
var libOrbit []byte

//go:embed assets/home.html
var homePage []byte

const (
	cdnThree = "https://cdnjs.cloudflare.com/ajax/libs/three.js/r128/three.min.js"
	cdnOrbit = "https://cdn.jsdelivr.net/npm/three@0.128.0/examples/js/controls/OrbitControls.js"
	homeLink = `<a href="/" style="position:fixed;right:16px;top:14px;z-index:20;font:500 14px Inter,system-ui,sans-serif;padding:9px 14px;border:1px solid var(--rule);border-radius:8px;background:var(--bg);color:var(--ink);text-decoration:none">← All pages</a>`
)

type Job struct {
	ID       string         `json:"id"`
	Kind     string         `json:"kind"`
	Name     string         `json:"name"`
	Status   string         `json:"status"` // queued running done failed
	Message  string         `json:"message,omitempty"`
	Error    string         `json:"error,omitempty"`
	BadInput bool           `json:"bad_input,omitempty"`
	Request  map[string]any `json:"request"`
	Created  float64        `json:"created"`
	Started  float64        `json:"started,omitempty"`
	Finished float64        `json:"finished,omitempty"`
	Seconds  float64        `json:"seconds,omitempty"`
	Result   map[string]any `json:"result,omitempty"`
	done     chan struct{}
}

type server struct {
	mu     sync.Mutex
	jobs   map[string]*Job
	order  []string
	queue  chan *Job
	app    bool
	origin []string
	owner  func() uintptr
}

type httpErr struct {
	status int
	msg    string
}

func (e *httpErr) Error() string { return e.msg }
func bad(status int, format string, a ...any) error {
	return &httpErr{status, fmt.Sprintf(format, a...)}
}

var safePage = regexp.MustCompile(`^[A-Za-z0-9_.-]+$`)

func now() float64 { return float64(time.Now().UnixMilli()) / 1000 }

func rstr(r map[string]any, k string) string { s, _ := r[k].(string); return s }
func rint(r map[string]any, k string) int {
	if f, ok := r[k].(float64); ok {
		return int(f)
	}
	return 0
}
func rflags(r map[string]any) []string {
	var out []string
	if a, ok := r["flags"].([]any); ok {
		for _, f := range a {
			if s, ok := f.(string); ok {
				out = append(out, s)
			}
		}
	}
	return out
}

func (s *server) snapshot(j *Job) Job {
	s.mu.Lock()
	defer s.mu.Unlock()
	return *j
}

func (s *server) set(j *Job, f func()) {
	s.mu.Lock()
	f()
	s.mu.Unlock()
}

// run does one job. Pages always land in the output folder under the job's name: the API never writes elsewhere.
func (s *server) run(j *Job) (*Result, error) {
	r := j.Request
	oo := OutOpts{Name: j.Name, Out: filepath.Join(cfg.OutDir, j.Name), Extras: rstr(r, "extras")}
	progress := func(m string) { s.set(j, func() { j.Message = m }) }
	switch j.Kind {
	case "source":
		progress("Compiling " + baseOf(rstr(r, "file")))
		ds, err := doSource(SourceOpts{File: rstr(r, "file"), Cwd: rstr(r, "cwd"), CC: rstr(r, "cc"), Levels: rstr(r, "levels"), Name: j.Name, Flags: rflags(r)})
		if err != nil {
			return nil, err
		}
		return finish(ds, oo, j.Name)
	case "binary":
		ds, err := doBinary(BinaryOpts{File: rstr(r, "file"), Name: j.Name, Keep: rstr(r, "keep"), Reuse: rstr(r, "reuse"), Max: rint(r, "max")}, progress)
		if err != nil {
			return nil, err
		}
		return finish(ds, oo, j.Name)
	default:
		progress("Comparing " + baseOf(rstr(r, "old")) + " with " + baseOf(rstr(r, "new")))
		ds, _, err := doDiff(DiffOpts{Kind: rstr(r, "kind"), Old: rstr(r, "old"), New: rstr(r, "new"), OldLabel: rstr(r, "old_label"), NewLabel: rstr(r, "new_label"),
			Source: SourceOpts{Cwd: rstr(r, "cwd"), CC: rstr(r, "cc"), Levels: rstr(r, "levels"), Flags: rflags(r)}, Max: rint(r, "max"),
			KeepOld: rstr(r, "keep_old"), KeepNew: rstr(r, "keep_new"), ReuseOld: rstr(r, "reuse_old"), ReuseNew: rstr(r, "reuse_new")}, progress)
		if err != nil {
			return nil, err
		}
		return finish(ds, oo, j.Name)
	}
}

func (s *server) worker() {
	for j := range s.queue {
		s.set(j, func() { j.Status, j.Started = "running", now() })
		res, err := func() (res *Result, err error) {
			defer func() { // a bug in one job must not take the server down
				if p := recover(); p != nil {
					err = fmt.Errorf("internal error: %v", p)
				}
			}()
			return s.run(j)
		}()
		s.set(j, func() {
			if err != nil {
				j.Status, j.Error = "failed", err.Error()
				if e, ok := err.(*Error); ok && e.Code == 2 {
					j.BadInput = true
				}
			} else {
				j.Status = "done"
				j.Result = map[string]any{"name": j.Name, "folder": res.Out, "page": "/pages/" + j.Name + "/",
					"data": "/api/pages/" + j.Name + "/data", "summary_url": "/api/pages/" + j.Name + "/summary", "summary": res.Summary}
			}
			j.Message = ""
			j.Finished = now()
			j.Seconds = float64(int((j.Finished-j.Started)*10)) / 10
		})
		close(j.done)
	}
}

func (s *server) submit(kind string, req map[string]any) (*Job, error) {
	need := func(keys ...string) error {
		for _, k := range keys {
			if rstr(req, k) == "" {
				return bad(400, `missing "%s"`, k)
			}
		}
		return nil
	}
	if f, ok := req["flags"]; ok {
		a, isList := f.([]any)
		for _, x := range a {
			if _, ok := x.(string); !ok {
				isList = false
			}
		}
		if !isList {
			return nil, bad(400, `"flags" must be a list of strings`)
		}
	}
	def, slow := "", false
	if kind == "diff" {
		if err := need("kind", "old", "new"); err != nil {
			return nil, err
		}
		if k := rstr(req, "kind"); k != "source" && k != "binary" {
			return nil, bad(400, `"kind" must be "source" or "binary"`)
		}
		def = extRe.ReplaceAllString(baseOf(rstr(req, "new")), "") + "_diff"
		slow = rstr(req, "kind") == "binary" && !(rstr(req, "reuse_old") != "" && rstr(req, "reuse_new") != "")
	} else {
		if err := need("file"); err != nil {
			return nil, err
		}
		def = baseOf(rstr(req, "file"))
		slow = kind == "binary" && rstr(req, "reuse") == ""
	}
	name := rstr(req, "name")
	if name == "" {
		name = def
	}
	name = strings.Trim(safeName(name), ".")
	if name == "" || !safePage.MatchString(name) {
		return nil, bad(400, "bad name")
	}
	id := make([]byte, 6)
	rand.Read(id)
	j := &Job{ID: hex.EncodeToString(id), Kind: kind, Name: name, Status: "queued", Request: req, Created: now(), done: make(chan struct{})}
	s.mu.Lock()
	s.jobs[j.ID] = j
	s.order = append([]string{j.ID}, s.order...)
	if len(s.order) > 200 {
		for _, old := range s.order[200:] {
			delete(s.jobs, old)
		}
		s.order = s.order[:200]
	}
	s.mu.Unlock()
	s.queue <- j
	wait := 0.0
	switch w := req["wait"].(type) {
	case bool:
		if w {
			wait = 600
		}
	case float64:
		wait = w
	default:
		if !slow {
			wait = 600
		}
	}
	if wait > 0 {
		select {
		case <-j.done:
		case <-time.After(time.Duration(wait * float64(time.Second))):
		}
	}
	return j, nil
}

func (s *server) pageData(name string) (map[string]any, error) {
	p := filepath.Join(cfg.OutDir, name, "data.json")
	if !safePage.MatchString(name) || !exists(p) {
		return nil, bad(404, "no such page: %s", name)
	}
	b, err := os.ReadFile(p)
	if err != nil {
		return nil, err
	}
	var d map[string]any
	if err := json.Unmarshal(b, &d); err != nil {
		return nil, bad(500, "that page's data is damaged")
	}
	return d, nil
}

func send(w http.ResponseWriter, status int, body any) {
	b, ok := body.([]byte)
	ctype := "application/json; charset=utf-8"
	if !ok {
		b, _ = json.MarshalIndent(body, "", " ")
	}
	w.Header().Set("Content-Type", ctype)
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.WriteHeader(status)
	w.Write(b)
}

func sendRaw(w http.ResponseWriter, ctype string, b []byte) {
	w.Header().Set("Content-Type", ctype)
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Write(b)
}

func (s *server) guard(r *http.Request) error {
	host, _, err := net.SplitHostPort(r.Host)
	if err != nil {
		host = r.Host
	}
	if host != "127.0.0.1" && host != "localhost" && host != "::1" {
		return bad(403, "this API only answers on localhost")
	}
	if r.Method != http.MethodGet {
		if o := r.Header.Get("Origin"); o != "" {
			ok := false
			for _, mine := range s.origin {
				ok = ok || o == mine
			}
			if !ok {
				return bad(403, "requests from web pages are refused")
			}
		}
		if ct, _, _ := strings.Cut(r.Header.Get("Content-Type"), ";"); strings.ToLower(strings.TrimSpace(ct)) != "application/json" {
			return bad(415, "send the body as application/json")
		}
	}
	return nil
}

func readBody(r *http.Request) (map[string]any, error) {
	b, err := io.ReadAll(io.LimitReader(r.Body, 1_000_001))
	if err != nil || len(b) > 1_000_000 {
		return nil, bad(413, "body too large")
	}
	if len(strings.TrimSpace(string(b))) == 0 {
		return map[string]any{}, nil
	}
	var v any
	if err := json.Unmarshal(b, &v); err != nil {
		return nil, bad(400, "the body is not valid JSON")
	}
	m, ok := v.(map[string]any)
	if !ok {
		return nil, bad(400, "the body must be a JSON object")
	}
	return m, nil
}

var (
	jobPath  = regexp.MustCompile(`^/api/jobs/([0-9a-f]+)$`)
	pageAPI  = regexp.MustCompile(`^/api/pages/([^/]+)/(summary|data|delete|open)$`)
	pageFile = regexp.MustCompile(`^/pages/([^/]+)(?:/(index\.html|data\.json)?)?$`)
)

var apiHelp = map[string]any{
	"service": "codeviz", "docs": "API.md",
	"endpoints": map[string]string{
		"GET /api/health":               "is it up, and which helper tools were found",
		"POST /api/source":              "{file, flags?, levels?, cwd?, cc?, name?, extras?, wait?} -> job",
		"POST /api/binary":              "{file, max?, name?, extras?, reuse?, keep?, wait?} -> job",
		"POST /api/diff":                "{kind: source|binary, old, new, flags?, levels?, cwd?, old_label?, new_label?, reuse_old?, reuse_new?, keep_old?, keep_new?, name?, wait?} -> job",
		"GET /api/jobs":                 "all jobs, newest first",
		"GET /api/jobs/<id>":            "one job (add ?wait=30 to wait up to 30 s for it to finish)",
		"GET /api/pages":                "every page that has been built",
		"GET /api/pages/<name>/summary": "short JSON: functions, sizes, calls, diff signals",
		"GET /api/pages/<name>/data":    "the full dataset the page draws",
		"POST /api/pages/<name>/delete": "delete that page's folder",
		"GET /pages/<name>/":            "the page itself",
	},
}

func (s *server) handle(w http.ResponseWriter, r *http.Request) error {
	if err := s.guard(r); err != nil {
		return err
	}
	p := r.URL.Path
	if len(p) > 1 {
		p = strings.TrimRight(p, "/")
	}
	if r.Method == http.MethodPost {
		req, err := readBody(r)
		if err != nil {
			return err
		}
		switch p {
		case "/api/source", "/api/binary", "/api/diff":
			j, err := s.submit(strings.TrimPrefix(p, "/api/"), req)
			if err != nil {
				return err
			}
			snap := s.snapshot(j)
			code := 202
			switch {
			case snap.Status == "done":
				code = 200
			case snap.Status == "failed" && snap.BadInput:
				code = 400
			case snap.Status == "failed":
				code = 422
			}
			send(w, code, snap)
			return nil
		case "/api/settings":
			for k, dst := range map[string]*string{"ghidra_dir": &cfg.GhidraDir, "java_home": &cfg.JavaHome, "wsl_distro": &cfg.WSLDistro, "out_dir": &cfg.OutDir, "upx_path": &cfg.UPXPath} {
				if v, ok := req[k].(string); ok {
					*dst = strings.TrimSpace(v)
				}
			}
			if cfg.OutDir == "" {
				cfg.OutDir = defaultOutDir()
			}
			pickedDistro = ""
			wslUPXChecked = false
			if err := saveSettings(); err != nil {
				return bad(500, "could not save settings: %v", err)
			}
			send(w, 200, map[string]any{"settings": cfg, "tools": toolStatus()})
			return nil
		case "/api/pick":
			if !s.app {
				return bad(404, "file dialogs are only available inside the desktop app")
			}
			owner := uintptr(0)
			if s.owner != nil {
				owner = s.owner()
			}
			send(w, 200, map[string]any{"path": pickFile(owner, rstr(req, "title"), rstr(req, "kind"))})
			return nil
		}
		if m := pageAPI.FindStringSubmatch(p); m != nil && (m[2] == "delete" || m[2] == "open") {
			dir := filepath.Join(cfg.OutDir, m[1])
			if !safePage.MatchString(m[1]) || !exists(filepath.Join(dir, "data.json")) {
				return bad(404, "no such page: %s", m[1])
			}
			if m[2] == "open" {
				if !s.app {
					return bad(404, "only available inside the desktop app")
				}
				openInShell(dir)
			} else if err := os.RemoveAll(dir); err != nil {
				return bad(500, "could not delete: %v", err)
			}
			send(w, 200, map[string]any{"ok": true})
			return nil
		}
		return bad(404, "no such endpoint (GET /api lists them)")
	}
	if r.Method != http.MethodGet {
		return bad(405, "use GET or POST")
	}
	switch p {
	case "/":
		if s.app {
			sendRaw(w, "text/html; charset=utf-8", homePage)
			return nil
		}
		send(w, 200, apiHelp)
		return nil
	case "/api":
		send(w, 200, apiHelp)
		return nil
	case "/api/health":
		s.mu.Lock()
		n := len(s.jobs)
		s.mu.Unlock()
		send(w, 200, map[string]any{"ok": true, "queued": len(s.queue), "jobs": n, "tools": toolStatus()})
		return nil
	case "/api/settings":
		send(w, 200, map[string]any{"settings": cfg, "tools": toolStatus(), "file": settingsPath()})
		return nil
	case "/api/jobs":
		s.mu.Lock()
		out := []Job{}
		for _, id := range s.order {
			if j := s.jobs[id]; j != nil {
				out = append(out, *j)
			}
		}
		s.mu.Unlock()
		send(w, 200, out)
		return nil
	case "/api/pages":
		rows := []map[string]any{}
		ents, _ := os.ReadDir(cfg.OutDir)
		for _, e := range ents {
			n := e.Name()
			f := filepath.Join(cfg.OutDir, n, "data.json")
			st, err := os.Stat(f)
			if !e.IsDir() || !safePage.MatchString(n) || err != nil {
				continue
			}
			d, err := s.pageData(n)
			if err != nil {
				continue
			}
			units, _ := d["units"].([]any)
			rows = append(rows, map[string]any{"name": n, "title": d["title"], "kind": d["kind"], "is_diff": d["diff"] != nil, "units": len(units),
				"page": "/pages/" + n + "/", "summary_url": "/api/pages/" + n + "/summary", "built": st.ModTime().Unix()})
		}
		sort.Slice(rows, func(i, j int) bool { return rows[i]["name"].(string) < rows[j]["name"].(string) })
		send(w, 200, rows)
		return nil
	case "/_lib/three.min.js":
		sendRaw(w, "text/javascript", libThree)
		return nil
	case "/_lib/OrbitControls.js":
		sendRaw(w, "text/javascript", libOrbit)
		return nil
	}
	if m := jobPath.FindStringSubmatch(p); m != nil {
		s.mu.Lock()
		j := s.jobs[m[1]]
		s.mu.Unlock()
		if j == nil {
			return bad(404, "no such job")
		}
		if ws := r.URL.Query().Get("wait"); ws != "" {
			if n, err := strconv.Atoi(ws); err == nil && n > 0 {
				if n > 600 {
					n = 600
				}
				select {
				case <-j.done:
				case <-time.After(time.Duration(n) * time.Second):
				}
			}
		}
		send(w, 200, s.snapshot(j))
		return nil
	}
	if m := pageAPI.FindStringSubmatch(p); m != nil && (m[2] == "summary" || m[2] == "data") {
		d, err := s.pageData(m[1])
		if err != nil {
			return err
		}
		if m[2] == "summary" {
			send(w, 200, summary(d))
		} else {
			send(w, 200, d)
		}
		return nil
	}
	if m := pageFile.FindStringSubmatch(r.URL.Path); m != nil {
		name, fname := m[1], m[2]
		if fname == "" {
			fname = "index.html"
		}
		f := filepath.Join(cfg.OutDir, name, fname)
		if !safePage.MatchString(name) || !exists(f) {
			return bad(404, "no such page: %s", name)
		}
		if m[2] == "" && !strings.HasSuffix(r.URL.Path, "/") { // so data.json resolves beside the page
			http.Redirect(w, r, "/pages/"+name+"/", http.StatusMovedPermanently)
			return nil
		}
		b, err := os.ReadFile(f)
		if err != nil {
			return err
		}
		if fname == "index.html" {
			// Show the page with the viewer built into this program, not the copy saved when the page was made:
			// pages built long ago get every new feature. The data is fetched from data.json beside it.
			page := string(b)
			if d, err := s.pageData(name); err == nil {
				title, _ := d["title"].(string)
				page = strings.ReplaceAll(viewerTemplate, "<!--TITLE-->", htmlEscape(title))
			}
			// and always the built-in copy of the 3D library: works with no internet
			t := strings.Replace(strings.Replace(page, cdnThree, "/_lib/three.min.js", 1), cdnOrbit, "/_lib/OrbitControls.js", 1)
			if s.app {
				t = strings.Replace(t, "</body>", homeLink+"</body>", 1)
			}
			sendRaw(w, "text/html; charset=utf-8", []byte(t))
		} else {
			sendRaw(w, "application/json; charset=utf-8", b)
		}
		return nil
	}
	return bad(404, "no such endpoint (GET /api lists them)")
}

// serve runs the API. port 0 picks a free one. ready, if given, is told the address once it is listening.
func serve(port int, app bool, ready func(url string, s *server)) error {
	ln, err := net.Listen("tcp", fmt.Sprintf("127.0.0.1:%d", port))
	if err != nil {
		return fail(1, "cannot listen on port %d: %v", port, err)
	}
	port = ln.Addr().(*net.TCPAddr).Port
	os.MkdirAll(cfg.OutDir, 0o755)
	s := &server{jobs: map[string]*Job{}, queue: make(chan *Job, 256), app: app,
		origin: []string{fmt.Sprintf("http://127.0.0.1:%d", port), fmt.Sprintf("http://localhost:%d", port)}}
	go s.worker()
	url := fmt.Sprintf("http://127.0.0.1:%d", port)
	if ready != nil {
		ready(url, s)
	} else {
		fmt.Printf("codeviz API on %s  (this computer only; Ctrl+C to stop; GET /api for the list of endpoints)\n", url)
	}
	return http.Serve(ln, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if err := s.handle(w, r); err != nil {
			status := 500
			if he, ok := err.(*httpErr); ok {
				status = he.status
			}
			send(w, status, map[string]any{"error": err.Error()})
		}
	}))
}
