package main

// Reads a compiled ELF object (.o) natively: instructions via Go's x86 disassembler, source lines and
// inlining via DWARF, call targets via the relocation table. This replaces objdump.

import (
	"debug/dwarf"
	"debug/elf"
	"encoding/binary"
	"fmt"
	"path"
	"sort"
	"strings"

	"golang.org/x/arch/x86/x86asm"
)

type reloc struct {
	sym    int // 1-based index into the symbol table
	typ    uint32
	addend int64
}

type lineRow struct {
	addr uint64
	file string
	line int
	end  bool
}

type inlined struct {
	ranges [][2]uint64
	file   string
	line   int
	depth  int
}

type object struct {
	f       *elf.File
	syms    []elf.Symbol
	base    map[elf.SectionIndex]uint64 // where each executable section sits in our flat address space
	rows    []lineRow
	inlines []inlined
}

func (o *object) symAddr(s elf.Symbol) uint64 { return o.base[s.Section] + s.Value }

func (o *object) relocs(target elf.SectionIndex) map[uint64]reloc {
	out := map[uint64]reloc{}
	for _, s := range o.f.Sections {
		if s.Type != elf.SHT_RELA || elf.SectionIndex(s.Info) != target {
			continue
		}
		d, err := s.Data()
		if err != nil {
			continue
		}
		for i := 0; i+24 <= len(d); i += 24 {
			info := o.f.ByteOrder.Uint64(d[i+8:])
			out[o.f.ByteOrder.Uint64(d[i:])] = reloc{int(info >> 32), uint32(info), int64(o.f.ByteOrder.Uint64(d[i+16:]))}
		}
	}
	return out
}

// loadDWARF applies the object's relocations to its debug sections ourselves, so that addresses in the
// line table land in the same flat address space as the code (debug/elf would leave every section at 0).
func (o *object) loadDWARF() (*dwarf.Data, error) {
	secs := map[string][]byte{}
	for i, s := range o.f.Sections {
		if !strings.HasPrefix(s.Name, ".debug_") {
			continue
		}
		d, err := s.Data()
		if err != nil {
			return nil, err
		}
		d = append([]byte(nil), d...)
		for off, r := range o.relocs(elf.SectionIndex(i)) {
			if r.sym < 1 || r.sym > len(o.syms) {
				continue
			}
			v := o.symAddr(o.syms[r.sym-1]) + uint64(r.addend)
			switch elf.R_X86_64(r.typ) {
			case elf.R_X86_64_64:
				if off+8 <= uint64(len(d)) {
					binary.LittleEndian.PutUint64(d[off:], v)
				}
			case elf.R_X86_64_32, elf.R_X86_64_32S:
				if off+4 <= uint64(len(d)) {
					binary.LittleEndian.PutUint32(d[off:], uint32(v))
				}
			}
		}
		secs[strings.TrimPrefix(s.Name, ".debug_")] = d
	}
	if secs["info"] == nil || secs["line"] == nil {
		return nil, fmt.Errorf("no debug information in the object file")
	}
	dw, err := dwarf.New(secs["abbrev"], nil, nil, secs["info"], secs["line"], nil, secs["ranges"], secs["str"])
	if err != nil {
		return nil, err
	}
	for name, d := range secs {
		switch name {
		case "abbrev", "info", "line", "ranges", "str":
		default:
			if err := dw.AddSection(".debug_"+name, d); err != nil {
				return nil, err
			}
		}
	}
	return dw, nil
}

func (o *object) readDebug() error {
	dw, err := o.loadDWARF()
	if err != nil {
		return err
	}
	rd := dw.Reader()
	var files []*dwarf.LineFile
	depth := 0
	for {
		e, err := rd.Next()
		if err != nil {
			return err
		}
		if e == nil {
			break
		}
		if e.Tag == 0 { // end of a sibling list
			depth--
			continue
		}
		switch e.Tag {
		case dwarf.TagCompileUnit:
			files = nil
			if lr, err := dw.LineReader(e); err == nil && lr != nil {
				var le dwarf.LineEntry
				for lr.Next(&le) == nil {
					name := ""
					if le.File != nil {
						name = le.File.Name
					}
					o.rows = append(o.rows, lineRow{le.Address, name, le.Line, le.EndSequence})
				}
				files = lr.Files()
			}
		case dwarf.TagInlinedSubroutine:
			cf, _ := e.Val(dwarf.AttrCallFile).(int64)
			cl, _ := e.Val(dwarf.AttrCallLine).(int64)
			if rs, err := dw.Ranges(e); err == nil && len(rs) > 0 && cf >= 0 && int(cf) < len(files) && files[cf] != nil {
				o.inlines = append(o.inlines, inlined{rs, files[cf].Name, int(cl), depth})
			}
		}
		if e.Children {
			depth++
		}
	}
	sort.SliceStable(o.rows, func(i, j int) bool {
		a, b := o.rows[i], o.rows[j]
		if a.addr != b.addr {
			return a.addr < b.addr
		}
		return a.end && !b.end // an end-of-sequence marker sorts before code that starts at the same address
	})
	return nil
}

// lineAt returns the file and line the line table gives for pc.
func (o *object) lineAt(pc uint64) (string, int, bool) {
	i := sort.Search(len(o.rows), func(i int) bool { return o.rows[i].addr > pc }) - 1
	if i < 0 || o.rows[i].end {
		return "", 0, false
	}
	return o.rows[i].file, o.rows[i].line, true
}

// inlinedInto walks outward through the inlined calls covering pc and returns the first call site in the source file.
func (o *object) inlinedInto(pc uint64, isSrc func(string) bool) int {
	best, bestDepth := 0, -1
	for _, in := range o.inlines {
		if !isSrc(in.file) || in.depth <= bestDepth {
			continue
		}
		for _, r := range in.ranges {
			if pc >= r[0] && pc < r[1] {
				best, bestDepth = in.line, in.depth
				break
			}
		}
	}
	return best
}

// loadObject returns the functions of an x86-64 ELF object with every instruction tied to its source line.
// src is the source file's path as the compiler saw it.
func loadObject(objPath, src string) ([]*Fn, error) {
	f, err := elf.Open(objPath)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	if f.Machine != elf.EM_X86_64 {
		return nil, fmt.Errorf("only x86-64 objects are supported for source mode (this one is %s)", f.Machine)
	}
	o := &object{f: f, base: map[elf.SectionIndex]uint64{}}
	o.syms, _ = f.Symbols()
	type xsec struct {
		idx  elf.SectionIndex
		base uint64
		data []byte
	}
	var xs []xsec
	var next uint64
	for i, s := range f.Sections {
		if s.Type == elf.SHT_PROGBITS && s.Flags&elf.SHF_EXECINSTR != 0 && s.Flags&elf.SHF_ALLOC != 0 && s.Size > 0 {
			d, err := s.Data()
			if err != nil {
				return nil, err
			}
			next = (next + 15) &^ 15
			o.base[elf.SectionIndex(i)] = next
			xs = append(xs, xsec{elf.SectionIndex(i), next, d})
			next += uint64(len(d))
		}
	}
	if err := o.readDebug(); err != nil {
		return nil, err
	}
	srcBase := path.Base(src)
	isSrc := func(p string) bool {
		return path.Clean(p) == path.Clean(src) || (!path.IsAbs(p) && path.Base(p) == srcBase)
	}
	// function symbols, in address order, each running up to the next one (so padding stays with its function)
	type fsym struct {
		name string
		addr uint64
		sec  elf.SectionIndex
	}
	var fs []fsym
	seen := map[uint64]bool{}
	for _, s := range o.syms {
		if elf.ST_TYPE(s.Info) == elf.STT_FUNC {
			if _, ok := o.base[s.Section]; ok && !seen[o.symAddr(s)] {
				seen[o.symAddr(s)] = true
				fs = append(fs, fsym{s.Name, o.symAddr(s), s.Section})
			}
		}
	}
	sort.SliceStable(fs, func(i, j int) bool { return fs[i].addr < fs[j].addr })
	nameAt := map[uint64]string{}
	for _, s := range fs {
		nameAt[s.addr] = s.name
	}
	within := func(pc uint64) (string, uint64) { // enclosing function, for display
		i := sort.Search(len(fs), func(i int) bool { return fs[i].addr > pc }) - 1
		if i < 0 {
			return "", 0
		}
		return fs[i].name, fs[i].addr
	}
	var out []*Fn
	for k, s := range fs {
		var sec xsec
		for _, x := range xs {
			if x.idx == s.sec {
				sec = x
			}
		}
		end := sec.base + uint64(len(sec.data))
		if k+1 < len(fs) && fs[k+1].sec == s.sec {
			end = fs[k+1].addr
		}
		rel := o.relocs(s.sec)
		fn := &Fn{Name: s.name, Addr: s.addr}
		for pc := s.addr; pc < end; {
			off := pc - sec.base
			inst, err := x86asm.Decode(sec.data[off:end-sec.base], 64)
			n := inst.Len
			in := &Ins{A: pc}
			if err != nil || n == 0 {
				n = 1
				in.M, in.O = ".byte", fmt.Sprintf("0x%02x", sec.data[off])
			} else {
				text := strings.ToLower(x86asm.IntelSyntax(inst, pc, nil))
				in.M, in.O, _ = strings.Cut(text, " ")
				in.M, in.O = spell(in.M), strings.TrimSpace(in.O)
			}
			in.N = n
			in.C = classify(in.M, "")
			var r *reloc
			for q := off; q < off+uint64(n); q++ {
				if rr, ok := rel[q]; ok {
					r = &rr
					break
				}
			}
			branch := in.C == "call" || in.C == "jmp" || in.C == "jcc"
			var target *uint64
			if branch && err == nil {
				for _, a := range inst.Args {
					if d, ok := a.(x86asm.Rel); ok {
						t := pc + uint64(n) + uint64(int64(d))
						target = &t
					}
				}
			}
			if r != nil && r.sym >= 1 && r.sym <= len(o.syms) {
				sym := o.syms[r.sym-1]
				named := elf.ST_TYPE(sym.Info) != elf.STT_SECTION && sym.Name != "" && !strings.HasPrefix(sym.Name, ".")
				switch {
				case branch && sym.Section == elf.SHN_UNDEF && named: // a call out of this file
					in.S, in.X, target = sym.Name, 1, nil
				case branch && target != nil: // a branch to something in this file: S + A, measured from the next instruction
					t := o.symAddr(sym) + uint64(r.addend+4)
					target = &t
					if named {
						in.S = sym.Name
					}
				case !branch && named:
					in.R = sym.Name
				}
			}
			if target != nil {
				in.T = target
				if in.S == "" {
					if nm, ok := nameAt[*target]; ok && (in.C == "call" || nm != fn.Name) {
						in.S = nm
					}
				}
				if enc, start := within(*target); enc != "" {
					if *target == start {
						in.O = fmt.Sprintf("%x <%s>", *target, enc)
					} else {
						in.O = fmt.Sprintf("%x <%s+0x%x>", *target, enc, *target-start)
					}
				}
			}
			if isRisky(in.S) {
				in.W = 1
			}
			if file, line, ok := o.lineAt(pc); ok {
				if isSrc(file) {
					in.L = line
				} else if file != "" {
					in.F = path.Base(file)
					in.L = o.inlinedInto(pc, isSrc)
				}
			}
			fn.Ins = append(fn.Ins, in)
			pc += uint64(n)
		}
		if len(fn.Ins) > 0 {
			out = append(out, fn)
		}
	}
	return out, nil
}

// spell uses the everyday names for condition codes (je, jne, ja...) rather than the disassembler's (jz, jnz, jnbe...).
func spell(m string) string {
	for _, p := range []string{"cmov", "set", "j"} {
		if strings.HasPrefix(m, p) {
			if cc, ok := map[string]string{"z": "e", "nz": "ne", "nb": "ae", "nbe": "a", "nl": "ge", "nle": "g",
				"nae": "b", "na": "be", "nge": "l", "ng": "le", "c": "b", "nc": "ae"}[m[len(p):]]; ok {
				return p + cc
			}
			return m
		}
	}
	return m
}
