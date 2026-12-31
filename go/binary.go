package main

// binary mode: no source. Ghidra decompiles each function and says which addresses each line came from.

import (
	"bytes"
	"debug/pe"
	"crypto/sha256"
	_ "embed"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
)

//go:embed assets/CodevizExport.java
var ghidraScript []byte

type BinaryOpts struct {
	File, Name, Keep, Reuse string
	Max                     int
}

type ghidraExport struct {
	Program, Language, Compiler, Format, Sha256, Ghidra string
	Failed, Total, Thunks                              int
	FirstError                                         string `json:"first_error"`
	Functions                                          []struct {
		Name  string
		Addr  uint64
		Lines []struct {
			T string
			R [][2]uint64
		}
		Ins []struct {
			A    uint64
			M, O string
			N    int
			K    string
			T    *uint64
			S    string
			X    int
		}
	}
}

func copyFile(src, dst string) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.Create(dst)
	if err != nil {
		return err
	}
	defer out.Close()
	_, err = io.Copy(out, in)
	return err
}

// runGhidra analyses a copy of the binary headlessly and writes the raw export. Fails loudly.
func runGhidra(bin, out string, max int, progress func(string)) error {
	gh := ghidraHeadless()
	if !exists(gh) {
		return fail(2, "Ghidra was not found (looked for %s). Set its folder in Settings, or the GHIDRA_INSTALL_DIR environment variable.", gh)
	}
	work, err := os.MkdirTemp("", "codeviz_gh")
	if err != nil {
		return err
	}
	defer os.RemoveAll(work)
	scripts := filepath.Join(work, "scripts")
	os.MkdirAll(scripts, 0o755)
	if err := os.WriteFile(filepath.Join(scripts, "CodevizExport.java"), ghidraScript, 0o644); err != nil {
		return err
	}
	local := filepath.Join(work, filepath.Base(bin)) // never analyse the original in place
	if err := copyFile(bin, local); err != nil {
		return err
	}
	args := []string{"/c", gh, work, "proj", "-import", local, "-scriptPath", scripts, "-postScript", "CodevizExport.java", "out=" + out}
	if max > 0 {
		args = append(args, fmt.Sprintf("max=%d", max))
	}
	args = append(args, "-deleteProject", "-analysisTimeoutPerFile", "900")
	cmd := exec.Command("cmd.exe", args...)
	hideWindow(cmd)
	cmd.Env = os.Environ()
	if cfg.JavaHome != "" {
		cmd.Env = append(cmd.Env, "JAVA_HOME="+cfg.JavaHome)
	}
	var log bytes.Buffer
	cmd.Stdout, cmd.Stderr = &log, &log
	if progress != nil {
		progress("Ghidra is analysing " + filepath.Base(bin) + " (a minute or two)")
	}
	runErr := cmd.Run()
	text := log.String()
	var bad []string
	for _, l := range strings.Split(text, "\n") {
		if strings.Contains(l, "SCRIPT ERROR") || strings.Contains(l, "Script execution failed") || strings.Contains(l, "ERROR Abort") {
			bad = append(bad, strings.TrimSpace(l))
		}
	}
	if strings.Contains(text, "No load spec found") {
		return fail(2, "%s is not a kind of program Ghidra can open.\n\ncodeviz needs a compiled program or library: an .exe, .dll or .sys from Windows, an ELF file or .so from Linux, a Mach-O file from macOS, or an object file (.o, .obj).", filepath.Base(bin))
	}
	if st, err := os.Stat(out); runErr != nil || len(bad) > 0 || err != nil || st.Size() == 0 {
		detail := strings.Join(bad, "\n")
		if detail == "" {
			detail = tail(text, 1500)
		}
		return fail(1, "Ghidra export failed\n%s", detail)
	}
	return nil
}

func fileSHA(p string) (string, error) {
	f, err := os.Open(p)
	if err != nil {
		return "", err
	}
	defer f.Close()
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return "", err
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

func pyRound(x float64) int { return int(math.RoundToEven(x)) }

func doBinary(o BinaryOpts, progress func(string)) (*Dataset, error) {
	bin := hostPath(toWSL(o.File))
	if abs, err := filepath.Abs(bin); err == nil {
		bin = abs
	}
	sha, err := fileSHA(bin)
	if err != nil {
		return nil, fail(2, "no such file: %s", o.File)
	}
	if err := preflight(bin); err != nil {
		return nil, err
	}
	raw := ""
	pk := detectPacker(bin)
	unpacked := false
	if o.Reuse != "" {
		raw = hostPath(toWSL(o.Reuse)) // a saved Ghidra export, to skip the slow step
	} else {
		tmp, err := os.MkdirTemp("", "codeviz_bin")
		if err != nil {
			return nil, err
		}
		defer os.RemoveAll(tmp)
		target := bin
		if pk.name != "" { // a known packer: do not waste a minute in Ghidra on scrambled bytes
			tool := ""
			if pk.upx {
				tool = findUPX()
			}
			if tool == "" {
				return nil, packedError(bin, pk)
			}
			if progress != nil {
				progress(filepath.Base(bin) + " is packed with UPX: unpacking a copy first")
			}
			target = filepath.Join(tmp, filepath.Base(bin))
			if err := unpackUPX(tool, bin, target); err != nil {
				return nil, err
			}
			unpacked = true
		}
		raw = filepath.Join(tmp, "ghidra.json")
		if err := runGhidra(target, raw, o.Max, progress); err != nil {
			return nil, err
		}
		if o.Keep != "" {
			if err := copyFile(raw, hostPath(toWSL(o.Keep))); err != nil {
				return nil, fail(1, "could not save the Ghidra export: %v", err)
			}
		}
	}
	b, err := os.ReadFile(raw)
	if err != nil {
		return nil, fail(2, "cannot read the Ghidra export: %v", err)
	}
	var g ghidraExport
	if err := json.Unmarshal(b, &g); err != nil {
		return nil, fail(1, "the Ghidra export is not valid JSON: %v", err)
	}
	if g.Sha256 != "" && g.Sha256 != sha && !unpacked && !pk.upx { // (an export made from an unpacked copy has that copy's hash)
		return nil, fail(1, "the saved Ghidra export is for a different file (sha256 mismatch)")
	}
	internal := map[string]bool{}
	var units []*Unit
	tot, exact, near := 0, 0, 0
	for _, f := range g.Functions {
		internal[f.Name] = true
		if len(f.Ins) == 0 {
			continue
		}
		src := make([]string, len(f.Lines))
		kinds := make([]string, len(f.Lines))
		for i, ln := range f.Lines {
			src[i] = strings.TrimRight(ln.T, " \t\r\n\v\f")
			s := strings.TrimSpace(src[i])
			switch {
			case s == "":
				kinds[i] = "blank"
			case strings.HasPrefix(s, "/*"):
				kinds[i] = "comment"
			default:
				kinds[i] = "code"
			}
		}
		addr2line := map[uint64]int{}
		for li, ln := range f.Lines {
			if kinds[li] != "code" {
				continue
			}
			for _, r := range ln.R {
				for _, in := range f.Ins {
					if r[0] <= in.A && in.A <= r[1] {
						if _, ok := addr2line[in.A]; !ok {
							addr2line[in.A] = li + 1
						}
					}
				}
			}
		}
		ins := make([]*Ins, len(f.Ins))
		for k, i := range f.Ins {
			x := &Ins{A: i.A, M: i.M, O: i.O, N: i.N, C: classify(i.M, i.K)}
			if l, ok := addr2line[i.A]; ok {
				x.L = l
			}
			if i.T != nil && (x.C == "jcc" || x.C == "jmp" || x.C == "call") {
				t := *i.T
				x.T = &t
			}
			if i.S != "" {
				x.S = i.S
				if i.X != 0 {
					x.X = 1
				}
				if isRisky(i.S) {
					x.W = 1
				}
			}
			ins[k] = x
		}
		// attach untagged instructions to a neighbour: forward to the next tagged one unless control flow intervenes
		n := len(ins)
		nxt := make([]int, n)
		last := 0
		for k := n - 1; k >= 0; k-- {
			if ins[k].L != 0 {
				last = ins[k].L
			}
			nxt[k] = last
			if (ins[k].C == "jmp" || ins[k].C == "ret") && ins[k].L == 0 {
				last = 0
			}
		}
		tagged := make([]bool, n)
		for k := range ins {
			tagged[k] = ins[k].L != 0
		}
		prev := 0
		for k, x := range ins {
			if tagged[k] {
				prev = x.L
				exact++
				continue
			}
			blocked := k > 0 && (ins[k-1].C == "jmp" || ins[k-1].C == "ret")
			cand := nxt[k]
			if cand == 0 && !blocked {
				cand = prev
			}
			if cand != 0 {
				x.L, x.G = cand, 1
				near++
			}
		}
		tot += n
		first := 1
		for i, k := range kinds {
			if k == "code" {
				first = i + 1
				break
			}
		}
		units = append(units, &Unit{ID: f.Name, Name: f.Name, Src: src, Kinds: kinds,
			Funcs: []Func{{f.Name, first, first, len(src)}},
			Asm:   map[string][]*Fn{"bin": {{Name: f.Name, Addr: f.Addr, Ins: ins}}}})
	}
	if len(units) == 0 {
		what := fmt.Sprintf("Ghidra opened %s (%s, %s) but found no code in it.", filepath.Base(bin), g.Format, g.Language)
		if g.Thunks > 0 {
			return nil, fail(1, "%s\n\nIt has %d entries that only pass calls on to other files (imports), and no functions of its own. There is nothing to take apart.", what, g.Thunks)
		}
		return nil, fail(1, "%s\n\nThat usually means one of these:\n  - the file holds only data or resources (a .mui language file, or a resource-only DLL)\n  - it is packed, compressed or encrypted, so the real code only appears when it runs\n  - it is an installer or archive that wraps the real program: unpack it and try the program inside%s", what, entropyNote(pk))
	}
	name := o.Name
	if name == "" {
		name = filepath.Base(bin)
	}
	var names []string
	for n := range internal {
		names = append(names, n)
	}
	sort.Strings(names)
	note := ""
	if unpacked {
		note = " This file was packed with UPX: codeviz unpacked a copy (without running it) and took that apart."
	}
	return &Dataset{
		Format: 1, Kind: "binary", Title: name + ", taken apart",
		Lede: "There is no source here: this is a compiled program, decompiled by Ghidra. Each building is one function. Open " +
			"one and the strip on the ground is Ghidra's reconstruction of its C, the tower is the real machine code, and " +
			"the threads show which instructions each line was rebuilt from.",
		Footer: fmt.Sprintf("%s (%s, %s, sha256 %s…). Decompiled with Ghidra %s; %d functions, %d failed. Of %d instructions, %d%% are tied "+
			"to a line by the decompiler and %d%% are attached to the nearest tagged neighbour (marked \"nearby\"). "+
			"Function and variable names are Ghidra's, not the author's.",
			name, g.Format, g.Language, sha[:16], g.Ghidra, len(units), g.Failed, tot,
			pyRound(100*float64(exact)/float64(tot)), pyRound(100*float64(near)/float64(tot))) + note,
		Levels: []Level{{"bin", "as shipped"}}, Units: units, Internal: names,
	}, nil
}

// preflight catches files that Ghidra would spend a minute on only to produce nothing useful.
func preflight(bin string) error {
	f, err := pe.Open(bin)
	if err != nil {
		return nil // not a Windows program: let Ghidra decide
	}
	defer f.Close()
	var clr uint32
	switch oh := f.OptionalHeader.(type) {
	case *pe.OptionalHeader64:
		if oh.NumberOfRvaAndSizes > 14 {
			clr = oh.DataDirectory[14].VirtualAddress
		}
	case *pe.OptionalHeader32:
		if oh.NumberOfRvaAndSizes > 14 {
			clr = oh.DataDirectory[14].VirtualAddress
		}
	}
	if clr != 0 {
		return fail(2, "%s is a .NET program.\n\nIts code is .NET bytecode, which Windows turns into machine instructions only when it runs, so there is no machine code in the file for codeviz to show. .NET programs are not supported yet. A .NET decompiler such as ILSpy will show its source.", filepath.Base(bin))
	}
	return nil
}
