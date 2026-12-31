package main

import (
	"reflect"
	"testing"
)

func TestStripC(t *testing.T) {
	src := []string{"int a; /* { */", `char *s = "}{"; // {`, "/* multi", "   line { */ int b;", "char c = '{';"}
	clean, only := stripC(src)
	for i := range src {
		if len([]rune(clean[i])) > len([]rune(src[i])) {
			t.Errorf("line %d grew: %q", i, clean[i])
		}
		for _, ch := range clean[i] {
			if ch == '{' || ch == '}' {
				t.Errorf("brace survived in %q", clean[i])
			}
		}
	}
	if len(clean[0]) != len(src[0]) {
		t.Errorf("columns moved: %q", clean[0])
	}
	if !reflect.DeepEqual(only, []bool{false, false, true, false, false}) {
		t.Errorf("comment-only flags: %v", only)
	}
}

func TestFindFunctions(t *testing.T) {
	code := []string{"static void later(int x);", "", "void", "first(int a)", "{", "  if (a) { a++; }", "}", "", "static void later(int x) {", "  x++;", "}"}
	clean, _ := stripC(code)
	kinds := make([]string, len(code))
	for i, c := range clean {
		kinds[i] = "code"
		if c == "" {
			kinds[i] = "blank"
		}
	}
	got := findFunctions([]hint{{"first", 6}, {"later", 10}}, clean, kinds)
	want := []Func{{"first", 3, 4, 7}, {"later", 9, 9, 11}}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got %+v want %+v", got, want)
	}
}

func TestClassify(t *testing.T) {
	for m, want := range map[string]string{"mov": "move", "lea": "move", "add": "alu", "cmp": "cmp", "je": "jcc", "jmp": "jmp",
		"call": "call", "ret": "ret", "push": "stack", "nop": "pad", "cmovbe": "cmp", "bl": "call", "rep": "move", "data16": "pad"} {
		if got := classify(m, ""); got != want {
			t.Errorf("classify(%q) = %q, want %q", m, got, want)
		}
	}
	if classify("jmp", "call") != "call" {
		t.Error("Ghidra's flow kind should win")
	}
}

func TestSpell(t *testing.T) {
	for in, want := range map[string]string{"jz": "je", "jnz": "jne", "jnbe": "ja", "jnb": "jae", "setnbe": "seta", "cmovz": "cmove", "jmp": "jmp", "jb": "jb", "mov": "mov"} {
		if got := spell(in); got != want {
			t.Errorf("spell(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestPaths(t *testing.T) {
	if toWSL(`D:\a\b.c`) != "/mnt/d/a/b.c" || toWSL("/x/y") != "/x/y" || toWin("/mnt/d/a/b.c") != `D:\a\b.c` {
		t.Error("path conversion")
	}
	if got := wslFlags([]string{`-ID:\inc`, `D:\x`, "-O2"}); !reflect.DeepEqual(got, []string{"-I/mnt/d/inc", "/mnt/d/x", "-O2"}) {
		t.Errorf("wslFlags: %v", got)
	}
}

func TestParseArgs(t *testing.T) {
	pos, opt, rest, err := parseArgs([]string{"a.c", "--levels", "O0,O3", "--inline", "--old-label=x y", "--", "-I", "inc"})
	if err != nil || !reflect.DeepEqual(pos, []string{"a.c"}) || opt["levels"] != "O0,O3" || opt["inline"] != "1" || opt["old_label"] != "x y" || !reflect.DeepEqual(rest, []string{"-I", "inc"}) {
		t.Errorf("parseArgs: %v %v %v %v", pos, opt, rest, err)
	}
	if _, _, _, err := parseArgs([]string{"--name"}); err == nil {
		t.Error("a flag with no value should be an error")
	}
}

func ins(c, m, o, s string) *Ins { return &Ins{C: c, M: m, O: o, S: s} }

func TestNormIns(t *testing.T) {
	if normIns(ins("call", "call", "0x00103650", "FUN_00103650"), 0x100000) != "call FUN_@" {
		t.Error("placeholder callee should be neutralised")
	}
	if normIns(ins("move", "lea", "rdi,[0x10e0a8]", ""), 0x100000) != "lea rdi,[@]" {
		t.Error("image addresses should be masked")
	}
	if normIns(ins("move", "mov", "eax,0x20", ""), 0x100000) != "mov eax,0x20" {
		t.Error("small constants must survive: a changed buffer size is exactly what a diff should show")
	}
	if normIns(ins("pad", "nop", "word ptr [rax+rax]", ""), 0) != "pad" {
		t.Error("padding should compare equal however it is spelt")
	}
}

func TestDiffInsAndTour(t *testing.T) {
	a := []*Ins{ins("move", "mov", "a", ""), ins("ret", "ret", "", "")}
	b := []*Ins{ins("cmp", "cmp", "n,0x10", ""), ins("jcc", "ja", "", ""), ins("move", "mov", "a", ""), ins("ret", "ret", "", "")}
	rem, add := diffIns(a, b, 0, 0)
	if len(rem) != 0 || len(add) != 2 || b[0].D != 1 || b[2].D != 0 {
		t.Errorf("diffIns: rem %d add %d", len(rem), len(add))
	}
	st := dstat(rem, add, 0, 1, map[string]bool{}, map[string]bool{})
	if st["check"] != 1 || st["uncheck"] != 0 {
		t.Errorf("an added cmp+branch should register as a gained check: %v", st)
	}
	stops := tourStops([]string{"", "+", "+", "", "-", "+"}, []string{"code", "code", "code", "code", "code", "code"})
	if !reflect.DeepEqual(stops, []any{[]any{2, "Added"}, []any{5, "Changed"}}) {
		t.Errorf("tourStops: %v", stops)
	}
}

func TestPairFunctions(t *testing.T) {
	sig := func(name string, seq ...string) fsig {
		k := ""
		for _, s := range seq {
			k += s + "\n"
		}
		return fsig{name: name, seq: seq, key: k, callees: map[string]bool{}}
	}
	A := []fsig{sig("FUN_1", "push", "mov a", "ret"), sig("FUN_2", "mov x", "add y", "sub z", "ret"), sig("FUN_3", "nop")}
	B := []fsig{sig("FUN_9", "mov x", "add y", "cmp q", "sub z", "ret"), sig("FUN_8", "push", "mov a", "ret"), sig("FUN_7", "call z", "call y", "call x", "call w")}
	pairs, onlyA, onlyB := pairFunctions(A, B)
	got := map[int]fpair{}
	for _, p := range pairs {
		got[p.a] = p
	}
	if got[0].b != 1 || got[0].how != "identical" || got[1].b != 0 || got[1].how != "similar" {
		t.Errorf("pairs: %+v", pairs)
	}
	if !reflect.DeepEqual(onlyA, []int{2}) || !reflect.DeepEqual(onlyB, []int{2}) {
		t.Errorf("unpaired: %v %v", onlyA, onlyB)
	}
}

func TestEntropy(t *testing.T) {
	if e := entropy(make([]byte, 4096)); e != 0 {
		t.Errorf("all zeros should have no entropy, got %v", e)
	}
	b := make([]byte, 65536)
	for i := range b {
		b[i] = byte(i*7 + i/256)
	}
	if e := entropy(b); e < 7.9 {
		t.Errorf("evenly spread bytes should be close to 8 bits, got %v", e)
	}
	if packerBySection["UPX0"] != "UPX" || packerBySection[".vmp0"] != "VMProtect" {
		t.Error("packer names")
	}
	if entropyNote(packInfo{entropy: 7.6}) == "" || entropyNote(packInfo{entropy: 6.1}) != "" {
		t.Error("only high entropy should be remarked on")
	}
}
