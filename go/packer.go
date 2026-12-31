package main

// Packed programs. A packer stores the real code compressed or encrypted and only unpacks it in memory when
// the program runs, so a decompiler looking at the file finds almost nothing. We recognise the common packers
// before spending a minute in Ghidra, say which one it is, and unpack UPX (the common, harmless one) ourselves
// when the UPX tool is available. Unpacking never runs the program.

import (
	"bytes"
	"debug/elf"
	"debug/pe"
	"fmt"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

type packInfo struct {
	name    string  // "" = no known packer recognised
	upx     bool    // UPX: can be unpacked without running it
	entropy float64 // bits per byte of the executable part (8 = pure noise; ordinary code is about 6)
}

// packerBySection maps the section names packers leave behind to the packer's name.
var packerBySection = map[string]string{
	"UPX0": "UPX", "UPX1": "UPX", "UPX2": "UPX", "UPX!": "UPX",
	".aspack": "ASPack", ".adata": "ASPack",
	".themida": "Themida", ".winlice": "WinLicense",
	".vmp0": "VMProtect", ".vmp1": "VMProtect", ".vmp2": "VMProtect",
	".enigma1": "Enigma Protector", ".enigma2": "Enigma Protector",
	".petite": "Petite", ".MPRESS1": "MPRESS", ".MPRESS2": "MPRESS",
	".nsp0": "NsPack", ".nsp1": "NsPack", ".nsp2": "NsPack",
	"pec1": "PECompact", "pec2": "PECompact", "PEC2": "PECompact", "PECompact2": "PECompact",
	".RLPack": "RLPack", ".packed": "RLPack", ".perplex": "Perplex", ".svkp": "SVKP", ".yP": "Y0da Protector",
}

// entropy is the Shannon entropy of b in bits per byte.
func entropy(b []byte) float64 {
	if len(b) == 0 {
		return 0
	}
	var n [256]int
	for _, c := range b {
		n[c]++
	}
	e := 0.0
	for _, c := range n {
		if c > 0 {
			p := float64(c) / float64(len(b))
			e -= p * math.Log2(p)
		}
	}
	return e
}

func detectPacker(bin string) packInfo {
	var info packInfo
	var code []byte
	if f, err := pe.Open(bin); err == nil {
		defer f.Close()
		for _, s := range f.Sections {
			if n, ok := packerBySection[s.Name]; ok && info.name == "" {
				info.name = n
			}
			if s.Characteristics&0x20000000 != 0 && len(code) < 32<<20 { // executable
				if d, err := s.Data(); err == nil {
					code = append(code, d...)
				}
			}
		}
	} else if f, err := elf.Open(bin); err == nil {
		defer f.Close()
		for _, p := range f.Progs {
			if p.Type == elf.PT_LOAD && p.Flags&elf.PF_X != 0 && len(code) < 32<<20 {
				d := make([]byte, p.Filesz)
				if n, _ := p.ReadAt(d, 0); n > 0 {
					code = append(code, d[:n]...)
				}
			}
		}
		// UPX strips the section table and leaves its "UPX!" marker just after the program headers
		if len(f.Sections) == 0 {
			if head, err := readHead(bin, 4096); err == nil && bytes.Contains(head, []byte("UPX!")) {
				info.name = "UPX"
			}
		}
	}
	info.upx = info.name == "UPX"
	if len(code) >= 2048 {
		info.entropy = entropy(code)
	}
	return info
}

func readHead(p string, n int) ([]byte, error) {
	f, err := os.Open(p)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	b := make([]byte, n)
	k, _ := f.Read(b)
	return b[:k], nil
}

// findUPX returns how to run UPX: a Windows program path, or "wsl" if only WSL has it. "" = not available.
func findUPX() string {
	if os.Getenv("CODEVIZ_UPX") == "none" { // lets tests behave as if UPX were not installed
		return ""
	}
	for _, c := range []string{os.Getenv("CODEVIZ_UPX"), cfg.UPXPath, filepath.Join(exeDir(), "upx.exe")} {
		if c != "" && exists(c) {
			return c
		}
	}
	if p, err := exec.LookPath("upx.exe"); err == nil {
		return p
	}
	if !wslUPXChecked { // starting WSL takes seconds: ask once
		wslUPXChecked = true
		if d := distro(); d != "" {
			cmd := exec.Command("wsl.exe", "-d", d, "--exec", "upx", "--version")
			hideWindow(cmd)
			wslUPX = cmd.Run() == nil
		}
	}
	if wslUPX {
		return "wsl"
	}
	return ""
}

var wslUPXChecked, wslUPX bool

// unpackUPX writes an unpacked copy of bin to out. The original is not touched and nothing is executed.
func unpackUPX(tool, bin, out string) error {
	var cmd *exec.Cmd
	if tool == "wsl" {
		cmd = exec.Command("wsl.exe", "-d", distro(), "--exec", "upx", "-d", "-q", "-o", toWSL(out), toWSL(bin))
	} else if strings.HasSuffix(strings.ToLower(tool), ".cmd") || strings.HasSuffix(strings.ToLower(tool), ".bat") {
		cmd = exec.Command("cmd.exe", "/c", tool, "-d", "-q", "-o", out, bin)
	} else {
		cmd = exec.Command(tool, "-d", "-q", "-o", out, bin)
	}
	hideWindow(cmd)
	log, err := cmd.CombinedOutput()
	if st, serr := os.Stat(out); err != nil || serr != nil || st.Size() == 0 {
		return fail(1, "%s is marked as packed with UPX, but UPX could not unpack it.\n\nThat usually means the UPX header was deliberately altered to block unpacking, which is common in malware. It would have to be unpacked by hand.\n\n%s",
			filepath.Base(bin), tail(strings.TrimSpace(string(log)), 600))
	}
	return nil
}

// packedError explains a packed program codeviz cannot open.
func packedError(bin string, pk packInfo) error {
	name := filepath.Base(bin)
	if pk.upx {
		return fail(2, "%s is packed with UPX.\n\nIts real code is stored compressed and only unpacked when it runs, so there is nothing to take apart yet. codeviz can unpack a copy for you (without running it), but it needs the UPX tool and could not find it.\n\n"+
			"Get UPX from https://upx.github.io and either put upx.exe beside codeviz.exe, or set its location under Settings. Or unpack it yourself:  upx -d -o unpacked.exe %s", name, name)
	}
	return fail(2, "%s is protected with %s.\n\nIts real code is stored encrypted and only appears in memory while the program runs, so there is nothing in the file to take apart. Unlike UPX, %s cannot simply be reversed: "+
		"the program has to be run and its memory dumped, which should only be done inside an isolated virtual machine. codeviz does not do that. If you have an unpacked or dumped copy, open that instead.", name, pk.name, pk.name)
}

func entropyNote(pk packInfo) string {
	if pk.entropy >= 7.2 {
		return fmt.Sprintf("\n\nIts executable part measures %.1f bits of randomness per byte (8 is pure noise; ordinary code is about 6). That points strongly to packing or encryption.", pk.entropy)
	}
	return ""
}
