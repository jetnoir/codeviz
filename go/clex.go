package main

// Just enough C lexing: blank out comments and strings, and find where function bodies start and end.

import (
	"regexp"
	"sort"
	"strings"
	"unicode"
)

// stripC blanks comments, strings and chars, keeping line and column structure.
// Returns the cleaned lines and, per line, whether it held only a comment.
func stripC(lines []string) (clean []string, only []bool) {
	var st rune // 0, 'c' (block comment), '"' or '\''
	for _, line := range lines {
		t := []rune(line)
		var res []rune
		hadCode, hadComment := false, st == 'c'
		n := len(t)
		for i := 0; i < n; {
			c := t[i]
			two := ""
			if i+1 < n {
				two = string(t[i : i+2])
			}
			switch {
			case st == 'c':
				hadComment = true
				if two == "*/" {
					st = 0
					i += 2
					res = append(res, ' ', ' ')
				} else {
					i++
					res = append(res, ' ')
				}
			case st == '"' || st == '\'':
				if c == '\\' {
					res = append(res, ' ', ' ')
					i += 2
					continue
				}
				if c == st {
					st = 0
				}
				res = append(res, ' ')
				i++
			case two == "/*":
				st = 'c'
				hadComment = true
				res = append(res, ' ', ' ')
				i += 2
			case two == "//":
				hadComment = true
				i = n
			case c == '"' || c == '\'':
				st = c
				hadCode = true
				res = append(res, ' ')
				i++
			default:
				if !unicode.IsSpace(c) {
					hadCode = true
				}
				res = append(res, c)
				i++
			}
		}
		if st == '"' || st == '\'' {
			st = 0 // unterminated on this line: don't poison the rest
		}
		clean = append(clean, string(res))
		only = append(only, hadComment && !hadCode)
	}
	return
}

var bareType = regexp.MustCompile(`^[A-Za-z_][\w\s\*]*$`)

type hint struct {
	name string
	line int
}

// findFunctions locates each function's extent by brace matching. hints give, per function,
// a line known to be inside (or at the start of) its definition.
func findFunctions(hints []hint, clean []string, kinds []string) []Func {
	n := len(clean)
	live := make([]string, n)
	for i := range clean {
		if kinds[i] == "code" {
			live[i] = clean[i]
		}
	}
	var out []Func
	for _, h := range hints {
		pat := regexp.MustCompile(`\b` + regexp.QuoteMeta(h.name) + `\s*\(`)
		d := -1
		hi := h.line
		if hi > n {
			hi = n
		}
		lo := h.line - 60
		if lo < -1 {
			lo = -1
		}
		for i := hi - 1; i > lo; i-- { // walk back from the hint to the header
			if pat.MatchString(live[i]) {
				d = i
				break
			}
		}
		if d < 0 {
			continue
		}
		depth, end := 0, -1
		seen, proto := false, false
	scan:
		for i := d; i < n; i++ {
			for _, ch := range live[i] {
				switch {
				case ch == '{':
					depth++
					seen = true
					proto = false
				case ch == '}':
					depth--
				case ch == ';' && !seen && depth == 0:
					proto = true // a prototype, not a definition
				}
			}
			if proto {
				break scan
			}
			if seen && depth <= 0 {
				end = i
				break
			}
		}
		if proto || end < 0 {
			continue
		}
		start := d
		if d > 0 && kinds[d-1] == "code" {
			prev := strings.TrimSpace(live[d-1])
			if prev == "" {
				prev = "!"
			}
			r := strings.TrimRightFunc(live[d-1], unicode.IsSpace)
			if bareType.MatchString(prev) && !strings.HasSuffix(r, ";") && !strings.HasSuffix(r, "}") && !strings.HasSuffix(r, "{") {
				start = d - 1
			}
		}
		out = append(out, Func{Name: h.name, Start: start + 1, Def: d + 1, End: end + 1})
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].Start < out[j].Start })
	return out
}
