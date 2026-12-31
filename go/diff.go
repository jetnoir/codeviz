package main

// The patch-diff engine. Takes two datasets (old and new) and produces one where each unit's source is a
// merged old+new listing (lines marked + / -), each changed function has an "(old)" and a "(new)" tower,
// and every instruction not common to both carries d=1. Functions are paired by name when they have real
// names, else by identical code, else by similarity. Addresses are masked before comparing, so code that
// merely moved does not count as changed.

import (
	"fmt"
	"regexp"
	"sort"
	"strconv"
	"strings"

	"github.com/pmezard/go-difflib/difflib"
)

var (
	placeholder = regexp.MustCompile(`^(FUN|thunk_FUN|SUB)_[0-9a-fA-F]+$`)
	addrSuffix  = regexp.MustCompile(`_[0-9a-fA-F]{5,16}\b`)
	hexNum      = regexp.MustCompile(`0x[0-9a-fA-F]+`)
)

func opcodes(a, b []string) []difflib.OpCode {
	return difflib.NewMatcherWithJunk(a, b, false, nil).GetOpCodes()
}

// normLine is a line of code with address-derived names neutralised (FUN_00103b90 -> FUN_@).
func normLine(s string) string {
	return addrSuffix.ReplaceAllString(strings.Join(strings.Fields(s), " "), "_@")
}

// normIns reduces an instruction to what matters for comparison. Numbers >= base are image addresses.
func normIns(x *Ins, base uint64) string {
	callee := x.S
	if callee != "" && placeholder.MatchString(callee) {
		callee = "FUN_@"
	}
	switch x.C {
	case "pad":
		return "pad" // padding is filler, however the assembler happened to spell it
	case "call":
		if callee == "" {
			callee = "?"
		}
		return "call " + callee
	case "jcc", "jmp":
		if callee != "" {
			return x.M + " " + callee
		}
		return x.M
	}
	o := x.O
	if base != 0 {
		o = hexNum.ReplaceAllStringFunc(o, func(m string) string {
			if v, err := strconv.ParseUint(m[2:], 16, 64); err != nil || v >= base {
				return "@"
			}
			return m
		})
	}
	if x.R != "" {
		return x.M + " " + o + " [" + x.R + "]"
	}
	return x.M + " " + o
}

func imageBase(units []*Unit, lv string) uint64 {
	lo, any := uint64(0), false
	for _, u := range units {
		for _, f := range u.Asm[lv] {
			if !any || f.Addr < lo {
				lo, any = f.Addr, true
			}
		}
	}
	return lo &^ 0xffff
}

type fsig struct {
	name    string
	seq     []string
	key     string
	callees map[string]bool
}

type fpair struct {
	a, b int
	how  string
}

func pairFunctions(A, B []fsig) (pairs []fpair, onlyA, onlyB []int) {
	ua, ub := map[int]bool{}, map[int]bool{}
	for i := range A {
		ua[i] = true
	}
	for j := range B {
		ub[j] = true
	}
	byname := map[string][]int{}
	for j, s := range B {
		if !placeholder.MatchString(s.name) {
			byname[s.name] = append(byname[s.name], j)
		}
	}
	for i, s := range A { // 1. real names
		if js := byname[s.name]; len(js) == 1 && ub[js[0]] {
			pairs = append(pairs, fpair{i, js[0], "name"})
			delete(ua, i)
			delete(ub, js[0])
		}
	}
	hb := map[string][]int{}
	for j := range B {
		if ub[j] {
			hb[B[j].key] = append(hb[B[j].key], j)
		}
	}
	for i := range A { // 2. identical code (in address order for twins)
		if !ua[i] {
			continue
		}
		if js := hb[A[i].key]; len(js) > 0 {
			pairs = append(pairs, fpair{i, js[0], "identical"})
			hb[A[i].key] = js[1:]
			delete(ua, i)
			delete(ub, js[0])
		}
	}
	type cand struct {
		score float64
		i, j  int
	}
	var cands []cand
	mn := func(seq []string) []string {
		out := make([]string, len(seq))
		for k, s := range seq {
			out[k], _, _ = strings.Cut(s, " ")
		}
		return out
	}
	ma, mb := map[int][]string{}, map[int][]string{}
	for i := range ua {
		ma[i] = mn(A[i].seq)
	}
	for j := range ub {
		mb[j] = mn(B[j].seq)
	}
	for i := range ua { // 3. similar code
		for j := range ub {
			la, lb := len(ma[i]), len(mb[j])
			if la == 0 || lb == 0 {
				continue
			}
			lo, hi := la, lb
			if lo > hi {
				lo, hi = hi, lo
			}
			if float64(lo)/float64(hi) < .5 {
				continue
			}
			sm := difflib.NewMatcherWithJunk(ma[i], mb[j], false, nil)
			if sm.RealQuickRatio() < .6 || sm.QuickRatio() < .6 {
				continue
			}
			r := sm.Ratio()
			ca, cb := A[i].callees, B[j].callees
			inter, union := 0, len(cb)
			for c := range ca {
				if cb[c] {
					inter++
				} else {
					union++
				}
			}
			jac := 1.0
			if union > 0 {
				jac = float64(inter) / float64(union)
			}
			score := .75*r + .25*jac
			if r >= .6 && score >= .62 {
				cands = append(cands, cand{score, i, j})
			}
		}
	}
	sort.Slice(cands, func(x, y int) bool { // best first; ties broken the same way every run
		a, b := cands[x], cands[y]
		if a.score != b.score {
			return a.score > b.score
		}
		if a.i != b.i {
			return a.i > b.i
		}
		return a.j > b.j
	})
	for _, c := range cands {
		if ua[c.i] && ub[c.j] {
			pairs = append(pairs, fpair{c.i, c.j, "similar"})
			delete(ua, c.i)
			delete(ub, c.j)
		}
	}
	for i := range ua {
		onlyA = append(onlyA, i)
	}
	for j := range ub {
		onlyB = append(onlyB, j)
	}
	sort.Ints(onlyA)
	sort.Ints(onlyB)
	return
}

// diffIns marks d=1 on instructions not shared by both versions.
func diffIns(a, b []*Ins, baseA, baseB uint64) (rem, add []*Ins) {
	na, nb := make([]string, len(a)), make([]string, len(b))
	same := len(a) == len(b)
	for i, x := range a {
		na[i] = normIns(x, baseA)
	}
	for i, x := range b {
		nb[i] = normIns(x, baseB)
		if same && nb[i] != na[i] {
			same = false
		}
	}
	if same {
		return
	}
	for _, op := range opcodes(na, nb) {
		if op.Tag == 'e' {
			continue
		}
		for _, x := range a[op.I1:op.I2] {
			x.D = 1
			rem = append(rem, x)
		}
		for _, x := range b[op.J1:op.J2] {
			x.D = 1
			add = append(add, x)
		}
	}
	return
}

// mergeSrc merges two listings into one, marking each line "", "+" or "-".
func mergeSrc(ua, ub *Unit) (src, kinds, marks []string, ma, mb map[int]int) {
	var sa, ka, sb, kb []string
	if ua != nil {
		sa, ka = ua.Src, ua.Kinds
	}
	if ub != nil {
		sb, kb = ub.Src, ub.Kinds
	}
	na, nb := make([]string, len(sa)), make([]string, len(sb))
	for i, s := range sa {
		na[i] = normLine(s)
	}
	for i, s := range sb {
		nb[i] = normLine(s)
	}
	ma, mb = map[int]int{}, map[int]int{}
	src, kinds, marks = []string{}, []string{}, []string{}
	mark := func(s, m string) string {
		if strings.TrimSpace(s) == "" {
			return ""
		}
		return m
	}
	for _, op := range opcodes(na, nb) {
		if op.Tag == 'e' {
			for i, j := op.I1, op.J1; i < op.I2 && j < op.J2; i, j = i+1, j+1 {
				src, kinds, marks = append(src, sb[j]), append(kinds, kb[j]), append(marks, "")
				ma[i+1], mb[j+1] = len(src), len(src)
			}
			continue
		}
		for i := op.I1; i < op.I2; i++ {
			src, kinds, marks = append(src, sa[i]), append(kinds, ka[i]), append(marks, mark(sa[i], "-"))
			ma[i+1] = len(src)
		}
		for j := op.J1; j < op.J2; j++ {
			src, kinds, marks = append(src, sb[j]), append(kinds, kb[j]), append(marks, mark(sb[j], "+"))
			mb[j+1] = len(src)
		}
	}
	return
}

func remap(fn *Fn, m map[int]int, ver, of string) *Fn {
	out := &Fn{Name: fmt.Sprintf("%s (%s)", fn.Name, ver), Addr: fn.Addr, Of: of, Ver: ver, Ins: make([]*Ins, len(fn.Ins))}
	for i, x := range fn.Ins {
		c := *x
		if c.T != nil {
			t := *c.T
			c.T = &t
		}
		if c.L != 0 {
			if l, ok := m[c.L]; ok {
				c.L = l
			} else {
				c.L, c.G = 0, 0
			}
		}
		out.Ins[i] = &c
	}
	return out
}

func countMarks(marks []string, m string) int {
	n := 0
	for _, x := range marks {
		if x == m {
			n++
		}
	}
	return n
}

func sortedDiff(a, b map[string]bool) []string {
	out := []string{}
	for k := range a {
		if !b[k] {
			out = append(out, k)
		}
	}
	sort.Strings(out)
	return out
}

func dstat(rem, add []*Ins, linesRem, linesAdd int, callsA, callsB map[string]bool) map[string]any {
	ca, cr := map[string]int{}, map[string]int{}
	for _, x := range add {
		ca[x.C]++
	}
	for _, x := range rem {
		cr[x.C]++
	}
	net := (ca["cmp"] + ca["jcc"]) - (cr["cmp"] + cr["jcc"])
	b2i := func(b bool) int {
		if b {
			return 1
		}
		return 0
	}
	return map[string]any{"ia": len(add), "ir": len(rem), "la": linesAdd, "lr": linesRem,
		"cls_add": ca, "cls_rem": cr, "calls_add": sortedDiff(callsB, callsA), "calls_rem": sortedDiff(callsA, callsB),
		"check": b2i(ca["cmp"] > 0 && ca["jcc"] > 0 && net > 0), "uncheck": b2i(cr["cmp"] > 0 && cr["jcc"] > 0 && net < 0)}
}

func callSet(fn *Fn, rename map[string]string) map[string]bool {
	out := map[string]bool{}
	if fn == nil {
		return out
	}
	for _, x := range fn.Ins {
		if x.C == "call" && x.S != "" {
			if r, ok := rename[x.S]; ok {
				out[r] = true
			} else {
				out[x.S] = true
			}
		}
	}
	return out
}

func isCodeish(k string) bool { return k == "code" || k == "dead" }

// tourStops names a stop at the start of each run of changed lines.
func tourStops(marks, kinds []string) []any {
	stops := []any{}
	n := len(marks)
	for i := 0; i < n && len(stops) < 8; {
		if marks[i] == "" || !isCodeish(kinds[i]) {
			i++
			continue
		}
		j := i
		has := map[string]bool{}
		for j < n && (marks[j] != "" || !isCodeish(kinds[j])) && j-i < 400 {
			if marks[j] != "" {
				has[marks[j]] = true
			}
			j++
			if j < n && marks[j] == "" && kinds[j] == "code" {
				break
			}
		}
		label := "Removed"
		if has["+"] && has["-"] {
			label = "Changed"
		} else if has["+"] {
			label = "Added"
		}
		stops = append(stops, []any{i + 1, label})
		i = j
	}
	return stops
}

func markAll(ins []*Ins) {
	for _, x := range ins {
		x.D = 1
	}
}

func firstCode(kinds []string) int {
	for i, k := range kinds {
		if k == "code" {
			return i + 1
		}
	}
	return 1
}

func diffDatasets(A, B *Dataset, labelA, labelB string) (*Dataset, error) {
	var levels []Level
	for _, l := range B.Levels {
		for _, m := range A.Levels {
			if l.ID == m.ID {
				levels = append(levels, l)
			}
		}
	}
	if len(levels) == 0 {
		return nil, fail(1, "the two sides share no build level")
	}
	lv0 := levels[0].ID
	var units []*Unit
	tour := map[string][]any{}
	counts := map[string]int{}
	if B.Kind == "source" {
		ua, ub := A.Units[0], B.Units[0]
		src, kinds, marks, ma, mb := mergeSrc(ua, ub)
		asm := map[string][]*Fn{}
		perFn := map[string]map[string]any{}
		var names []string
		seen := map[string]bool{}
		var totRem, totAdd []*Ins
		for _, lv := range levels {
			fa, fb := map[string]*Fn{}, map[string]*Fn{}
			var order []string
			for _, f := range ub.Asm[lv.ID] {
				fb[f.Name] = f
				order = append(order, f.Name)
			}
			for _, f := range ua.Asm[lv.ID] {
				fa[f.Name] = f
				if fb[f.Name] == nil {
					order = append(order, f.Name)
				}
			}
			out := []*Fn{}
			for _, n := range order {
				if !seen[n] {
					seen[n] = true
					names = append(names, n)
				}
				var oa, ob *Fn
				if fa[n] != nil {
					oa = remap(fa[n], ma, "old", n)
				}
				if fb[n] != nil {
					ob = remap(fb[n], mb, "new", n)
				}
				var rem, add []*Ins
				switch {
				case oa != nil && ob != nil:
					rem, add = diffIns(oa.Ins, ob.Ins, 0, 0)
				case ob != nil:
					add = ob.Ins
					markAll(add)
				default:
					rem = oa.Ins
					markAll(rem)
				}
				if lv.ID == lv0 {
					st := dstat(rem, add, 0, 0, callSet(oa, nil), callSet(ob, nil))
					switch {
					case oa == nil:
						st["status"] = "added"
					case ob == nil:
						st["status"] = "removed"
					case len(rem) > 0 || len(add) > 0:
						st["status"] = "changed"
					default:
						st["status"] = "same"
					}
					perFn[n] = st
					totRem, totAdd = append(totRem, rem...), append(totAdd, add...)
				}
				if oa != nil && (ob == nil || len(rem) > 0 || len(add) > 0) { // unchanged: one tower is enough
					out = append(out, oa)
				}
				if ob != nil {
					out = append(out, ob)
				}
			}
			asm[lv.ID] = out
		}
		var funcs []Func
		for _, n := range names {
			var pts []int
			for _, f := range ua.Funcs {
				if f.Name == n {
					pts = append(pts, ma[f.Start], ma[f.End])
					break
				}
			}
			for _, f := range ub.Funcs {
				if f.Name == n {
					pts = append(pts, mb[f.Start], mb[f.End])
					break
				}
			}
			if len(pts) > 0 {
				sort.Ints(pts)
				funcs = append(funcs, Func{n, pts[0], pts[0], pts[len(pts)-1]})
			}
		}
		sort.SliceStable(funcs, func(i, j int) bool { return funcs[i].Start < funcs[j].Start })
		allCalls := func(fns []*Fn) map[string]bool {
			out := map[string]bool{}
			for _, f := range fns {
				for k := range callSet(f, nil) {
					out[k] = true
				}
			}
			return out
		}
		st := dstat(totRem, totAdd, countMarks(marks, "-"), countMarks(marks, "+"), allCalls(ua.Asm[lv0]), allCalls(ub.Asm[lv0]))
		if len(totRem) > 0 || len(totAdd) > 0 || countMarks(marks, "+") > 0 || countMarks(marks, "-") > 0 {
			st["status"] = "changed"
		} else {
			st["status"] = "same"
		}
		fns := []any{}
		for _, n := range names {
			perFn[n]["name"] = n
			fns = append(fns, perFn[n])
			counts[perFn[n]["status"].(string)]++
		}
		st["fns"] = fns
		u := &Unit{ID: ub.ID, Name: ub.Name, Src: src, Kinds: kinds, Marks: marks, Funcs: funcs, Asm: asm, dstat: st}
		units = append(units, u)
		tour[u.ID] = tourStops(marks, kinds)
	} else {
		lv := lv0
		baseA, baseB := imageBase(A.Units, lv), imageBase(B.Units, lv)
		sig := func(u *Unit, base uint64) fsig {
			fn := u.Asm[lv][0]
			s := fsig{name: fn.Name, seq: make([]string, len(fn.Ins)), callees: map[string]bool{}}
			for i, x := range fn.Ins {
				s.seq[i] = normIns(x, base)
			}
			s.key = strings.Join(s.seq, "\n")
			for c := range callSet(fn, nil) {
				if !placeholder.MatchString(c) {
					s.callees[c] = true
				}
			}
			return s
		}
		sa, sb := make([]fsig, len(A.Units)), make([]fsig, len(B.Units))
		for i, u := range A.Units {
			sa[i] = sig(u, baseA)
		}
		for j, u := range B.Units {
			sb[j] = sig(u, baseB)
		}
		pairs, onlyA, _ := pairFunctions(sa, sb)
		rename := map[string]string{}
		how, back := map[int]string{}, map[int]int{}
		for _, p := range pairs {
			rename[A.Units[p.a].Asm[lv][0].Name] = B.Units[p.b].Asm[lv][0].Name
			how[p.b], back[p.b] = p.how, p.a
		}
		for j, ub := range B.Units { // everything in the new file, in its order
			fnb := ub.Asm[lv][0]
			var ua *Unit
			if i, ok := back[j]; ok {
				ua = A.Units[i]
			}
			src, kinds, marks, ma, mb := mergeSrc(ua, ub)
			ob := remap(fnb, mb, "new", fnb.Name)
			var st map[string]any
			var fns []*Fn
			if ua != nil {
				oa := remap(ua.Asm[lv][0], ma, "old", fnb.Name)
				rem, add := diffIns(oa.Ins, ob.Ins, baseA, baseB)
				st = dstat(rem, add, countMarks(marks, "-"), countMarks(marks, "+"), callSet(oa, rename), callSet(ob, nil))
				st["how"] = how[j]
				if ua.Name != ub.Name {
					st["was"] = ua.Name
				}
				if len(rem) > 0 || len(add) > 0 {
					st["status"] = "changed"
					fns = []*Fn{oa, ob}
				} else {
					st["status"] = "same"
					fns = []*Fn{ob}
					for i := range marks { // same machine code: only renamed addresses differ
						marks[i] = ""
					}
				}
			} else {
				markAll(ob.Ins)
				st = dstat(nil, ob.Ins, 0, countMarks(marks, "+"), map[string]bool{}, callSet(ob, nil))
				st["status"] = "added"
				fns = []*Fn{ob}
			}
			first := firstCode(kinds)
			u := &Unit{ID: ub.ID, Name: ub.Name, Src: src, Kinds: kinds, Marks: marks,
				Funcs: []Func{{fnb.Name, first, first, len(src)}}, Asm: map[string][]*Fn{lv: fns}, dstat: st}
			units = append(units, u)
			if st["status"] == "changed" {
				tour[u.ID] = tourStops(marks, kinds)
			}
			counts[st["status"].(string)]++
		}
		for _, i := range onlyA { // gone from the new file
			ua := A.Units[i]
			fna := ua.Asm[lv][0]
			src, kinds, marks, ma, _ := mergeSrc(ua, nil)
			oa := remap(fna, ma, "old", fna.Name)
			markAll(oa.Ins)
			st := dstat(oa.Ins, nil, countMarks(marks, "-"), 0, callSet(oa, nil), map[string]bool{})
			st["status"] = "removed"
			first := firstCode(kinds)
			units = append(units, &Unit{ID: ua.ID + " (removed)", Name: ua.Name, Src: src, Kinds: kinds, Marks: marks,
				Funcs: []Func{{fna.Name, first, first, len(src)}}, Asm: map[string][]*Fn{lv: {oa}}, dstat: st})
			counts["removed"]++
		}
	}
	title := labelA + " → " + labelB + ": what changed"
	if labelA == labelB {
		title = labelB + ": what changed"
	}
	return &Dataset{
		Format: 1, Kind: B.Kind, Levels: levels, Units: units, Tour: tour,
		Diff:  &DiffInfo{labelA, labelB, counts["same"], counts["changed"], counts["added"], counts["removed"]},
		Title: title,
		Lede: "Two versions of the same code, laid over each other. On the ground strip, green lines were added and red lines " +
			"were removed. Each changed function gets two towers, old and new, and only the instructions that differ are " +
			"lit: red ones exist only in the old build, green ones only in the new. Code that simply moved to a different " +
			"address does not count as changed.",
		Footer: "OLD: " + A.Footer + "  NEW: " + B.Footer,
	}, nil
}
