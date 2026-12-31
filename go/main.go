// codeviz - turn source code or a binary into an explorable 3D "source vs machine code" page.
//
// One program, three faces:
//
//	codeviz                      the desktop app
//	codeviz source|binary|diff   the command line (same options as before)
//	codeviz serve                the local HTTP API
package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

// version is set at build time (build.ps1).
var version = "dev"

const usage = `codeviz - source code or a binary, as a 3D page you can explore

  codeviz                                  open the desktop app
  codeviz open <page>                      open the app on a page you have already built
  codeviz source <file.c> [--levels O0,O2] [--cwd DIR] [--cc gcc] -- <compiler flags>
  codeviz binary <file>   [--max N] [--keep export.json] [--reuse export.json]
  codeviz diff source <old.c> <new.c> [--levels O0,O2] [--cwd DIR] -- <compiler flags>
  codeviz diff binary <old> <new> [--keep-old f --keep-new f | --reuse-old f --reuse-new f]
  codeviz serve [--port 8770]              the local HTTP API (see API.md)
  codeviz summary <page>                   print the short JSON summary of a page you have built
  codeviz doctor                           check the compiler, Ghidra and Java are found
  codeviz version

  every build command also takes: --name NAME --out DIR --extras notes.json --inline
  diff also takes: --old-label TEXT --new-label TEXT
`

var boolFlags = map[string]bool{"inline": true, "offline": true, "help": true, "app": true}

// parseArgs splits "--key value", "--key=value" and bare flags from positional arguments.
// Everything after a lone "--" is returned separately (compiler flags).
func parseArgs(args []string) (pos []string, opt map[string]string, rest []string, err error) {
	opt = map[string]string{}
	for i := 0; i < len(args); i++ {
		a := args[i]
		if a == "--" {
			rest = args[i+1:]
			break
		}
		if !strings.HasPrefix(a, "--") {
			pos = append(pos, a)
			continue
		}
		k, v, eq := strings.Cut(a[2:], "=")
		k = strings.ReplaceAll(k, "-", "_")
		switch {
		case eq:
			opt[k] = v
		case boolFlags[k]:
			opt[k] = "1"
		case i+1 < len(args):
			i++
			opt[k] = args[i]
		default:
			return nil, nil, nil, fail(2, "option --%s needs a value", strings.ReplaceAll(k, "_", "-"))
		}
	}
	return
}

func atoi(s string) int { n, _ := strconv.Atoi(s); return n }

func cli(args []string) error {
	cmd := args[0]
	pos, opt, rest, err := parseArgs(args[1:])
	if err != nil {
		return err
	}
	oo := OutOpts{Name: opt["name"], Out: opt["out"], Extras: opt["extras"], Inline: opt["inline"] != ""}
	say := func(s string) { fmt.Println("codeviz: " + s) }
	switch cmd {
	case "source":
		if len(pos) != 1 {
			return fail(2, "usage: codeviz source <file.c> [options] -- <compiler flags>")
		}
		ds, err := doSource(SourceOpts{File: pos[0], Cwd: opt["cwd"], CC: opt["cc"], Levels: opt["levels"], Name: opt["name"], Flags: rest})
		if err != nil {
			return err
		}
		r, err := finish(ds, oo, baseOf(pos[0]))
		if err != nil {
			return err
		}
		say(r.Note)
	case "binary":
		if len(pos) != 1 {
			return fail(2, "usage: codeviz binary <file> [options]")
		}
		ds, err := doBinary(BinaryOpts{File: pos[0], Name: opt["name"], Keep: opt["keep"], Reuse: opt["reuse"], Max: atoi(opt["max"])}, say)
		if err != nil {
			return err
		}
		r, err := finish(ds, oo, baseOf(pos[0]))
		if err != nil {
			return err
		}
		say(r.Note)
	case "diff":
		if len(pos) != 3 {
			return fail(2, "usage: codeviz diff source|binary <old> <new> [options]")
		}
		ds, def, err := doDiff(DiffOpts{Kind: pos[0], Old: pos[1], New: pos[2], OldLabel: opt["old_label"], NewLabel: opt["new_label"],
			Source: SourceOpts{Cwd: opt["cwd"], CC: opt["cc"], Levels: opt["levels"], Flags: rest}, Max: atoi(opt["max"]),
			KeepOld: opt["keep_old"], KeepNew: opt["keep_new"], ReuseOld: opt["reuse_old"], ReuseNew: opt["reuse_new"]}, say)
		if err != nil {
			return err
		}
		d := ds.Diff
		say(fmt.Sprintf("%d unchanged, %d changed, %d added, %d removed function(s)", d.Same, d.Changed, d.Added, d.Removed))
		r, err := finish(ds, oo, def)
		if err != nil {
			return err
		}
		say(r.Note)
	case "serve":
		port := 8770
		if opt["port"] != "" {
			port = atoi(opt["port"])
		}
		return serve(port, opt["app"] != "", nil) // --app also serves the desktop home screen (used for testing it in a browser)
	case "summary": // the short version of a page that has been built: for scripts and for models
		if len(pos) != 1 {
			return fail(2, "usage: codeviz summary <page>")
		}
		b, err := os.ReadFile(filepath.Join(cfg.OutDir, safeName(pos[0]), "data.json"))
		if err != nil {
			return fail(2, "there is no page called %s in %s", pos[0], cfg.OutDir)
		}
		var d map[string]any
		if err := json.Unmarshal(b, &d); err != nil {
			return fail(1, "that page's data is damaged: %v", err)
		}
		out, _ := json.MarshalIndent(summary(d), "", " ")
		fmt.Println(string(out))
	case "doctor":
		st := toolStatus()
		for _, k := range []string{"compiler", "ghidra", "java"} {
			mark := "missing"
			if st[k].(bool) {
				mark = "ok     "
			}
			fmt.Printf("  %s  %-9s %v\n", mark, k, st[k+"_detail"])
		}
		fmt.Printf("  pages go to: %v\n  settings:    %s\n", st["out_dir"], settingsPath())
	case "version", "--version":
		fmt.Println("codeviz " + version)
	case "help", "--help", "-h", "/?":
		fmt.Print(usage)
	default:
		return fail(2, "unknown command %q\n\n%s", cmd, usage)
	}
	return nil
}

func main() {
	loadSettings()
	if len(os.Args) < 2 || os.Args[1] == "open" {
		start := ""
		if len(os.Args) > 2 { // codeviz open <page>: straight to a page that has already been built
			start = "pages/" + safeName(os.Args[2]) + "/"
			if !exists(filepath.Join(cfg.OutDir, safeName(os.Args[2]), "index.html")) {
				fatalBox("There is no page called " + os.Args[2] + " in " + cfg.OutDir)
				os.Exit(2)
			}
		}
		if err := runApp(start); err != nil {
			fatalBox(err.Error())
			os.Exit(1)
		}
		return
	}
	attachConsole()
	if err := cli(os.Args[1:]); err != nil {
		fmt.Fprintln(os.Stderr, "codeviz: "+err.Error())
		var e *Error
		if errors.As(err, &e) {
			os.Exit(e.Code)
		}
		os.Exit(1)
	}
}
