package main

// Turning a dataset into a page on disk, plus the short summary and the diff front door.

import (
	"bytes"
	_ "embed"
	"encoding/json"
	"fmt"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
)

//go:embed assets/template.html
var viewerTemplate string

type OutOpts struct {
	Name, Out, Extras string
	Inline            bool
}

type Result struct {
	Out     string         `json:"out"`
	Page    string         `json:"page"`
	Summary map[string]any `json:"summary"`
	Data    map[string]any `json:"-"`
	Note    string         `json:"note"`
}

var unsafeName = regexp.MustCompile(`[^A-Za-z0-9_.-]+`)

func safeName(s string) string { return unsafeName.ReplaceAllString(s, "_") }

func sortedKeys(m map[string]bool) []string {
	out := []string{}
	for k := range m {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

// addStats fills in the per-unit numbers the overview and the summary use.
func addStats(ds *Dataset) {
	for _, u := range ds.Units {
		st := map[string]any{}
		lines := 0
		for _, k := range u.Kinds {
			if k == "code" {
				lines++
			}
		}
		st["lines"] = lines
		for lv, fns := range u.Asm {
			n := 0
			for _, f := range fns {
				n += len(f.Ins)
			}
			st[lv] = n
		}
		first := u.Asm[ds.Levels[0].ID]
		bytesN, calls, watch := 0, map[string]bool{}, map[string]bool{}
		for _, f := range first {
			for _, x := range f.Ins {
				bytesN += x.N
				if x.C == "call" && x.S != "" {
					calls[x.S] = true
				}
				if x.W != 0 {
					watch[x.S] = true
				}
			}
		}
		st["bytes"], st["calls"], st["watch"] = bytesN, sortedKeys(calls), sortedKeys(watch)
		if len(first) > 0 {
			st["addr"] = first[0].Addr
		}
		if u.dstat != nil {
			st["d"] = u.dstat
			for lv, fns := range u.Asm { // size of the new version, not both added up
				n := 0
				for _, f := range fns {
					if f.Ver != "old" {
						n += len(f.Ins)
					}
				}
				if n > 0 {
					st[lv] = n
				}
			}
			newest := []*Fn{}
			for _, f := range first {
				if f.Ver != "old" {
					newest = append(newest, f)
				}
			}
			if len(newest) == 0 {
				newest = first
			}
			b := 0
			for _, f := range newest {
				for _, x := range f.Ins {
					b += x.N
				}
			}
			st["bytes"] = b
		}
		u.Stats = st
	}
}

func marshal(v any) ([]byte, error) {
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(v); err != nil {
		return nil, err
	}
	return bytes.TrimRight(buf.Bytes(), "\n"), nil
}

// toMap gives the dataset as plain JSON data (so extras can be laid over it).
func toMap(ds *Dataset) (map[string]any, error) {
	b, err := marshal(ds)
	if err != nil {
		return nil, err
	}
	var m map[string]any
	dec := json.NewDecoder(bytes.NewReader(b))
	dec.UseNumber()
	err = dec.Decode(&m)
	return m, err
}

func htmlEscape(s string) string {
	return strings.ReplaceAll(strings.ReplaceAll(s, "&", "&amp;"), "<", "&lt;")
}

// finish writes the page (index.html, and data.json beside it) and returns where it went.
func finish(ds *Dataset, o OutOpts, defaultName string) (*Result, error) {
	addStats(ds)
	data, err := toMap(ds)
	if err != nil {
		return nil, err
	}
	if o.Extras != "" {
		b, err := os.ReadFile(hostPath(toWSL(o.Extras)))
		if err != nil {
			return nil, fail(2, "cannot read the extras file: %v", err)
		}
		var ex map[string]any
		dec := json.NewDecoder(bytes.NewReader(b))
		dec.UseNumber()
		if err := dec.Decode(&ex); err != nil {
			return nil, fail(2, "the extras file is not valid JSON: %v", err)
		}
		for k, v := range ex {
			data[k] = v
		}
	}
	name := o.Name
	if name == "" {
		name = defaultName
	}
	name = safeName(name)
	out := filepath.Join(cfg.OutDir, name)
	if o.Out != "" {
		out = hostPath(toWSL(o.Out))
	}
	if err := os.MkdirAll(out, 0o755); err != nil {
		return nil, err
	}
	blob, err := marshal(data)
	if err != nil {
		return nil, err
	}
	title, _ := data["title"].(string)
	tpl := strings.ReplaceAll(viewerTemplate, "<!--TITLE-->", htmlEscape(title))
	inline := len(blob) < 200_000 || o.Inline
	page := tpl
	if inline {
		page = strings.Replace(tpl, "/*DATA*/", strings.ReplaceAll(string(blob), "</", `<\/`), 1)
	}
	if err := os.WriteFile(filepath.Join(out, "data.json"), blob, 0o644); err != nil {
		return nil, err
	}
	if err := os.WriteFile(filepath.Join(out, "index.html"), []byte(page), 0o644); err != nil {
		return nil, err
	}
	n := 0
	for _, u := range ds.Units {
		for _, f := range u.Asm[ds.Levels[0].ID] {
			n += len(f.Ins)
		}
	}
	how := "inlined data"
	if !inline {
		how = fmt.Sprintf("data.json beside the page, %d KB data", len(blob)/1024)
	}
	return &Result{Out: out, Page: filepath.Join(out, "index.html"), Summary: summary(data), Data: data,
		Note: fmt.Sprintf("%d unit(s), %d instructions -> %s  (%s)", len(ds.Units), n, out, how)}, nil
}

func num(v any) int {
	switch x := v.(type) {
	case json.Number:
		i, _ := x.Int64()
		return int(i)
	case float64:
		return int(x)
	case int:
		return x
	}
	return 0
}

func strs(v any) []any {
	if a, ok := v.([]any); ok {
		return a
	}
	return []any{}
}

// summary is the short version of a dataset: no source text, no instructions.
func summary(data map[string]any) map[string]any {
	levels, _ := data["levels"].([]any)
	var ids, labels []string
	for _, l := range levels {
		m := l.(map[string]any)
		ids = append(ids, m["id"].(string))
		labels = append(labels, m["label"].(string))
	}
	units := []any{}
	total := 0
	gained := []any{}
	for _, uu := range strs(data["units"]) {
		u := uu.(map[string]any)
		st, _ := u["stats"].(map[string]any)
		if st == nil {
			st = map[string]any{}
		}
		ins := map[string]any{}
		for _, id := range ids {
			ins[id] = st[id]
		}
		fnames := []any{}
		for _, f := range strs(u["funcs"]) {
			fnames = append(fnames, f.(map[string]any)["name"])
		}
		row := map[string]any{"name": u["name"], "lines": st["lines"], "bytes": st["bytes"], "instructions": ins,
			"functions": fnames, "calls": strs(st["calls"]), "calls_worth_a_look": strs(st["watch"])}
		if len(ids) > 0 {
			total += num(st[ids[0]])
		}
		if d, ok := st["d"].(map[string]any); ok {
			dd := map[string]any{"status": d["status"], "instructions_added": d["ia"], "instructions_removed": d["ir"],
				"lines_added": d["la"], "lines_removed": d["lr"], "gained_check": num(d["check"]) != 0, "lost_check": num(d["uncheck"]) != 0,
				"calls_added": strs(d["calls_add"]), "calls_removed": strs(d["calls_rem"])}
			if was, ok := d["was"]; ok && was != nil {
				dd["paired_with_old"], dd["paired_by"] = was, d["how"]
			}
			if fns := strs(d["fns"]); len(fns) > 0 {
				list := []any{}
				for _, ff := range fns {
					f := ff.(map[string]any)
					list = append(list, map[string]any{"name": f["name"], "status": f["status"], "instructions_added": f["ia"],
						"instructions_removed": f["ir"], "gained_check": num(f["check"]) != 0})
					if num(f["check"]) != 0 && f["status"] == "changed" {
						gained = append(gained, f["name"])
					}
				}
				dd["functions"] = list
			} else if num(d["check"]) != 0 && d["status"] == "changed" {
				gained = append(gained, u["name"])
			}
			row["diff"] = dd
		}
		units = append(units, row)
	}
	out := map[string]any{"title": data["title"], "kind": data["kind"], "levels": labels,
		"unit_count": len(units), "instruction_count": total, "units": units}
	if d, ok := data["diff"].(map[string]any); ok {
		dd := map[string]any{}
		for k, v := range d {
			dd[k] = v
		}
		dd["gained_check"] = gained
		out["diff"] = dd
	}
	return out
}

type DiffOpts struct {
	Kind, Old, New, OldLabel, NewLabel string
	Source                             SourceOpts // Levels, Cwd, CC, Flags
	Max                                int
	KeepOld, KeepNew, ReuseOld, ReuseNew string
}

func baseOf(p string) string { return path.Base(strings.ReplaceAll(toWSL(p), `\`, "/")) }

var extRe = regexp.MustCompile(`\.[A-Za-z0-9]+$`)

// doDiff builds both sides and compares them. Returns the dataset and the default page name.
func doDiff(o DiffOpts, progress func(string)) (*Dataset, string, error) {
	if o.Kind != "source" && o.Kind != "binary" {
		return nil, "", fail(2, "kind must be 'source' or 'binary'")
	}
	var A, B *Dataset
	var err error
	if o.Kind == "source" {
		so := o.Source
		so.File, so.Name = o.Old, ""
		if A, err = doSource(so); err != nil {
			return nil, "", err
		}
		so.File = o.New
		if B, err = doSource(so); err != nil {
			return nil, "", err
		}
	} else {
		if A, err = doBinary(BinaryOpts{File: o.Old, Max: o.Max, Reuse: o.ReuseOld, Keep: o.KeepOld}, progress); err != nil {
			return nil, "", err
		}
		if B, err = doBinary(BinaryOpts{File: o.New, Max: o.Max, Reuse: o.ReuseNew, Keep: o.KeepNew}, progress); err != nil {
			return nil, "", err
		}
	}
	la, lb := baseOf(o.Old), baseOf(o.New)
	if la == lb { // same file name: tell them apart by folder
		la = baseOf(path.Dir(strings.ReplaceAll(toWSL(o.Old), `\`, "/"))) + "/" + la
		lb = baseOf(path.Dir(strings.ReplaceAll(toWSL(o.New), `\`, "/"))) + "/" + lb
	}
	if o.OldLabel != "" {
		la = o.OldLabel
	}
	if o.NewLabel != "" {
		lb = o.NewLabel
	}
	ds, err := diffDatasets(A, B, la, lb)
	if err != nil {
		return nil, "", err
	}
	return ds, extRe.ReplaceAllString(baseOf(o.New), "") + "_diff", nil
}
