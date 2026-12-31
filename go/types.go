package main

// The codeviz data format (format 1). The viewer draws exactly this.

import (
	"fmt"
	"regexp"
	"strings"
)

// Ins is one machine instruction.
type Ins struct {
	A uint64  `json:"a"`           // address
	M string  `json:"m"`           // mnemonic
	O string  `json:"o"`           // operands
	C string  `json:"c"`           // class: move alu cmp jcc jmp call ret stack pad other
	N int     `json:"n"`           // length in bytes
	L int     `json:"l,omitempty"` // source line (1-based)
	G int     `json:"g,omitempty"` // 1 = line is inferred from a neighbour ("nearby")
	T *uint64 `json:"t,omitempty"` // jump / call target address
	S string  `json:"s,omitempty"` // callee name
	X int     `json:"x,omitempty"` // 1 = callee is outside this file
	W int     `json:"w,omitempty"` // 1 = a call worth a second look
	F string  `json:"f,omitempty"` // inlined from this file
	R string  `json:"r,omitempty"` // data symbol referenced
	D int     `json:"d,omitempty"` // 1 = differs between the two versions (diff pages)
}

// Fn is one compiled function: a tower.
type Fn struct {
	Name string `json:"name"`
	Addr uint64 `json:"addr"`
	Ins  []*Ins `json:"ins"`
	Of   string `json:"of,omitempty"`  // diff pages: the source-level function this tower belongs to
	Ver  string `json:"ver,omitempty"` // diff pages: "old" or "new"
}

// Func is a function's extent in the source listing.
type Func struct {
	Name  string `json:"name"`
	Start int    `json:"start"`
	Def   int    `json:"def"`
	End   int    `json:"end"`
}

// Unit is one thing you can open: a source file, or one function of a binary.
type Unit struct {
	ID    string           `json:"id"`
	Name  string           `json:"name"`
	Src   []string         `json:"src"`
	Kinds []string         `json:"kinds"` // code comment pp dead blank
	Marks []string         `json:"marks,omitempty"`
	Funcs []Func           `json:"funcs"`
	Asm   map[string][]*Fn `json:"asm"`
	Stats map[string]any   `json:"stats,omitempty"`
	dstat map[string]any   // diff statistics, moved into Stats["d"] on output
}

type Level struct {
	ID    string `json:"id"`
	Label string `json:"label"`
}

type DiffInfo struct {
	Old     string `json:"old"`
	New     string `json:"new"`
	Same    int    `json:"same"`
	Changed int    `json:"changed"`
	Added   int    `json:"added"`
	Removed int    `json:"removed"`
}

type Dataset struct {
	Format   int              `json:"format"`
	Kind     string           `json:"kind"` // source | binary
	Title    string           `json:"title"`
	Lede     string           `json:"lede"`
	Footer   string           `json:"footer"`
	Levels   []Level          `json:"levels"`
	Units    []*Unit          `json:"units"`
	Internal []string         `json:"internal,omitempty"`
	Tour     map[string][]any `json:"tour,omitempty"`
	Diff     *DiffInfo        `json:"diff,omitempty"`
}

// Error is anything codeviz refuses or fails to do. Code 2 = bad input, 1 = a step failed.
type Error struct {
	Msg  string
	Code int
}

func (e *Error) Error() string { return e.Msg }

func fail(code int, format string, a ...any) error { return &Error{fmt.Sprintf(format, a...), code} }

var riskyStrong = map[string]bool{}

func init() {
	for _, s := range strings.Fields("strcpy strcat sprintf vsprintf gets scanf sscanf fscanf system popen alloca memcpy memmove strncpy strncat bcopy recv recvfrom recvmsg read") {
		riskyStrong[s] = true
	}
}

func isRisky(s string) bool {
	if s == "" {
		return false
	}
	return riskyStrong[s] || riskyStrong[strings.ReplaceAll(strings.ReplaceAll(s, "__", ""), "_chk", "")]
}

var x86ALU = map[string]bool{}
var armALU = map[string]bool{}
var moveExact = map[string]bool{}
var cmpExact = map[string]bool{}

func init() {
	for _, s := range strings.Fields("add sub inc dec neg imul mul div idiv and or xor not shl shr sar sal rol ror adc sbb bswap andn shlx shrx sarx pxor paddd psubd addsd subsd mulsd divsd addss subss mulss divss xorps xorpd andps andpd") {
		x86ALU[s] = true
	}
	for _, s := range strings.Fields("adds subs mul madd msub udiv sdiv lsl lsr asr orr eor bic mvn") {
		armALU[s] = true
	}
	for _, s := range strings.Fields("lea xchg ldr str ldrb strb ldrh strh adrp adr ldur stur cdqe cdq cqo cwde cbw cwd cltq stos lods movs") {
		moveExact[s] = true
	}
	for _, s := range strings.Fields("cmp test cmn tst ccmp comisd comiss ucomisd ucomiss") {
		cmpExact[s] = true
	}
}

func hasAnyPrefix(s string, ps ...string) bool {
	for _, p := range ps {
		if strings.HasPrefix(s, p) {
			return true
		}
	}
	return false
}

// classify puts an instruction in one of: move alu cmp jcc jmp call ret stack pad other.
// flow (from Ghidra) wins when given.
func classify(m, flow string) string {
	m = strings.ToLower(m)
	switch flow {
	case "call", "ret", "jcc", "jmp":
		return flow
	}
	switch m {
	case "call", "bl", "blr", "jal", "jalr":
		return "call"
	case "ret", "retq", "retn", "iret":
		return "ret"
	case "jmp", "b", "br", "j":
		return "jmp"
	}
	if (strings.HasPrefix(m, "j") && len(m) <= 5) || strings.HasPrefix(m, "b.") || m == "cbz" || m == "cbnz" || m == "tbz" || m == "tbnz" || m == "loop" {
		return "jcc"
	}
	if m == "push" || m == "pop" || m == "leave" || m == "enter" || m == "stp" || m == "ldp" || hasAnyPrefix(m, "push", "pop") {
		return "stack"
	}
	if cmpExact[m] || hasAnyPrefix(m, "set", "cmov", "csel", "cset", "pcmp") {
		return "cmp"
	}
	if strings.HasPrefix(m, "nop") || m == "endbr64" || m == "endbr32" || m == "int3" || m == "hlt" || m == "ud2" || strings.HasPrefix(m, "data16") || m == "cs" {
		return "pad"
	}
	if strings.HasPrefix(m, "mov") || moveExact[m] || hasAnyPrefix(m, "cvt", "rep", "unpck", "punpck") {
		return "move"
	}
	if x86ALU[m] || armALU[m] {
		return "alu"
	}
	return "other"
}

var winPath = regexp.MustCompile(`^([A-Za-z]):[\\/](.*)$`)

// toWSL turns D:\x\y into /mnt/d/x/y. Other paths are returned unchanged.
func toWSL(p string) string {
	if m := winPath.FindStringSubmatch(p); m != nil {
		return "/mnt/" + strings.ToLower(m[1]) + "/" + strings.ReplaceAll(m[2], `\`, "/")
	}
	return p
}

var mntPath = regexp.MustCompile(`^/mnt/([a-z])/(.*)$`)

// toWin turns /mnt/d/x/y into D:\x\y. Other paths are returned unchanged.
func toWin(p string) string {
	if m := mntPath.FindStringSubmatch(p); m != nil {
		return strings.ToUpper(m[1]) + `:\` + strings.ReplaceAll(m[2], "/", `\`)
	}
	return p
}
