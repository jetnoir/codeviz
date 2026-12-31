package main

// source mode: compile one C/C++ file with debug info at each level and tie every instruction to its line.

import (
	"bytes"
	"fmt"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
)

type SourceOpts struct {
	File, Cwd, CC, Levels, Name string
	Flags                       []string
}

// hostPath turns a path the compiler understands into one Windows can open.
func hostPath(p string) string {
	if strings.HasPrefix(p, "/mnt/") && len(p) > 6 && p[6] == '/' {
		return toWin(p)
	}
	if strings.HasPrefix(p, "/") {
		return `\\wsl.localhost\` + distro() + strings.ReplaceAll(p, "/", `\`)
	}
	return p
}

// wsl runs a program inside WSL without a shell, so arguments arrive exactly as given.
func wsl(cwd string, args ...string) (string, string, int, error) {
	d := distro()
	if d == "" {
		return "", "", -1, fail(1, "source mode needs a C compiler, and none was found. Install WSL with gcc (wsl --install, then: sudo apt install gcc), or set the distribution in Settings.")
	}
	a := []string{"-d", d}
	if cwd != "" {
		a = append(a, "--cd", cwd)
	}
	a = append(append(a, "--exec"), args...)
	cmd := exec.Command("wsl.exe", a...)
	hideWindow(cmd)
	var so, se bytes.Buffer
	cmd.Stdout, cmd.Stderr = &so, &se
	err := cmd.Run()
	code := 0
	if err != nil {
		code = -1
		if ee, ok := err.(*exec.ExitError); ok {
			code, err = ee.ExitCode(), nil
		}
	}
	return so.String(), se.String(), code, err
}

func tail(s string, n int) string {
	if len(s) > n {
		return s[len(s)-n:]
	}
	return s
}

var flagPath = regexp.MustCompile(`^(-I|-isystem|-include|-iquote)?([A-Za-z]:[\\/].*)$`)

func wslFlags(flags []string) []string {
	out := make([]string, len(flags))
	for i, f := range flags {
		if m := flagPath.FindStringSubmatch(f); m != nil {
			f = m[1] + toWSL(m[2])
		}
		out[i] = f
	}
	return out
}

var lineMarker = regexp.MustCompile(`^# (\d+) "([^"]+)"`)

func doSource(o SourceOpts) (*Dataset, error) {
	src := toWSL(o.File)
	if !strings.HasPrefix(src, "/") {
		if abs, err := filepath.Abs(o.File); err == nil {
			src = toWSL(abs)
		}
	}
	src = path.Clean(src)
	raw, err := os.ReadFile(hostPath(src))
	if err != nil {
		return nil, fail(2, "no such source file: %s", o.File)
	}
	cwd := path.Dir(src)
	if o.Cwd != "" {
		cwd = toWSL(o.Cwd)
	}
	cc := o.CC
	if cc == "" {
		cc = "gcc"
		for _, e := range []string{".cc", ".cpp", ".cxx", ".C"} {
			if strings.HasSuffix(src, e) {
				cc = "g++"
			}
		}
	}
	var levels []string
	lvs := o.Levels
	if lvs == "" {
		lvs = "O0,O2"
	}
	for _, l := range strings.Split(lvs, ",") {
		if l = strings.TrimLeft(strings.TrimSpace(l), "-"); l != "" {
			levels = append(levels, l)
		}
	}
	if len(levels) == 0 {
		return nil, fail(2, "no optimisation levels given")
	}
	flags := wslFlags(o.Flags)
	step := func(what string, args ...string) (string, error) {
		so, se, code, err := wsl(cwd, args...)
		if err != nil {
			return "", err
		}
		if code != 0 {
			return "", fail(1, "%s failed (exit %d)\n%s", what, code, tail(se+so, 3000))
		}
		return so, nil
	}

	text := strings.Split(strings.ReplaceAll(strings.ToValidUTF8(string(raw), "�"), "\r\n", "\n"), "\n")
	if len(text) > 0 && text[len(text)-1] == "" {
		text = text[:len(text)-1]
	}
	// which lines survive the preprocessor
	pre, err := step("preprocessing", append(append([]string{cc, "-E"}, flags...), src)...)
	if err != nil {
		return nil, err
	}
	active := map[int]bool{}
	cur, line := "", 0
	for _, l := range strings.Split(pre, "\n") {
		if m := lineMarker.FindStringSubmatch(l); m != nil {
			line, _ = strconv.Atoi(m[1])
			cur = m[2]
			continue
		}
		if cur != "" && strings.TrimSpace(l) != "" {
			c := cur
			if !path.IsAbs(c) {
				c = path.Join(cwd, c)
			}
			if path.Clean(c) == src {
				active[line] = true
			}
		}
		line++
	}
	clean, only := stripC(text)
	kinds := make([]string, len(text))
	for i, t := range text {
		s := strings.TrimSpace(clean[i])
		switch {
		case strings.TrimSpace(t) == "":
			kinds[i] = "blank"
		case only[i] || s == "":
			kinds[i] = "comment"
		case strings.HasPrefix(s, "#"):
			kinds[i] = "pp"
		case active[i+1]:
			kinds[i] = "code"
		default:
			kinds[i] = "dead"
		}
	}
	for i := 1; i < len(text); i++ { // continuation lines of a multi-line #define are preprocessor too
		if kinds[i-1] == "pp" && strings.HasSuffix(strings.TrimRight(text[i-1], " \t\r\n\v\f"), `\`) && (kinds[i] == "dead" || kinds[i] == "code") {
			kinds[i] = "pp"
		}
	}

	work, err := os.MkdirTemp("", "codeviz_src")
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(work)
	asm := map[string][]*Fn{}
	for _, lv := range levels {
		obj := filepath.Join(work, lv+".o")
		args := append([]string{cc, "-" + lv, "-g", "-c", src, "-o", toWSL(obj)}, flags...)
		if _, err := step("compiling at -"+lv, args...); err != nil {
			return nil, err
		}
		fns, err := loadObject(obj, src)
		if err != nil {
			return nil, fail(1, "reading the compiled object for -%s failed: %v", lv, err)
		}
		if len(fns) == 0 {
			return nil, fail(1, "no code was generated at -%s (is everything #if-ed out?)", lv)
		}
		asm[lv] = fns
	}
	ccver, _ := step("compiler version", cc, "--version")
	ccver, _, _ = strings.Cut(ccver, "\n")

	var hints []hint
	have := map[string]bool{}
	for _, lv := range levels {
		for _, f := range asm[lv] {
			if have[f.Name] {
				continue
			}
			for _, x := range f.Ins {
				if x.L > 0 && x.F == "" {
					hints = append(hints, hint{f.Name, x.L})
					have[f.Name] = true
					break
				}
			}
		}
	}
	funcs := findFunctions(hints, clean, kinds)
	if len(funcs) == 0 {
		return nil, fail(1, "compiled fine, but could not locate any function body in the source")
	}
	name := o.Name
	if name == "" {
		name = path.Base(src)
	}
	srcLines := make([]string, len(text))
	for i, t := range text {
		srcLines[i] = strings.ReplaceAll(t, "\t", "    ")
	}
	fl := strings.Join(flags, " ")
	if fl == "" {
		fl = "(none)"
	}
	ds := &Dataset{
		Format: 1, Kind: "source", Title: name + ", before and after the compiler",
		Lede: "The strip on the ground is the source: one bar per line, raised by how many machine instructions that line " +
			"became. The towers are the compiled functions, one block per instruction, entry point at the bottom. The thin " +
			"threads are the compiler's own debug line table: its record of which line each instruction came from.",
		Footer: fmt.Sprintf("Source: %s. Compiled with %s, flags: -g %s. Instructions and line mapping read from the object file's "+
			"own debug information. Call targets come from the relocation table.", name, ccver, fl),
		Units: []*Unit{{ID: name, Name: name, Src: srcLines, Kinds: kinds, Funcs: funcs, Asm: asm}},
	}
	for _, lv := range levels {
		ds.Levels = append(ds.Levels, Level{lv, cc + " -" + lv})
	}
	return ds, nil
}
