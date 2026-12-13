package core

import (
	"strconv"
	"strings"
)

// ---------------------------------------------------------------- breakpoint conditions
//
// A breakpoint can carry a condition ("i == 100"), a hit count ("5": from the
// 5th time on) or a log message ("x = {x}": print instead of stopping). gdb
// does the first two itself; a log message is done by the debugger front end:
// when gdb stops there it prints the message and goes on without anyone
// noticing. The competitive mode's gdb engine and the general mode's gdb
// adapter share this file.

// BPSpec is what a breakpoint can carry besides its place.
type BPSpec struct {
	Cond string // a C/C++ expression: stop only when it is true
	Log  string // a message with {expr} holes: print it and go on
	Hit  string // "N", "==N", ">=N" or ">N": stop only from that hit on
}

// Plain reports whether the breakpoint is an ordinary one.
func (b BPSpec) Plain() bool {
	return strings.TrimSpace(b.Cond) == "" && strings.TrimSpace(b.Log) == "" && strings.TrimSpace(b.Hit) == ""
}

// MIInsert is the command that sets a breakpoint at place (file:line or a
// function name), with the condition if there is one.
func (b BPSpec) MIInsert(place string) string {
	cmd := "-break-insert -f"
	if c := strings.TrimSpace(b.Cond); c != "" {
		cmd += " -c " + miQuote(c)
	}
	return cmd + " " + place
}

// MIAfter is the command that makes breakpoint num skip the hits before the
// hit count, or "" when there is no (usable) hit count.
func (b BPSpec) MIAfter(num string) string {
	n, ok := b.HitSkip()
	if !ok || n == 0 {
		return ""
	}
	return "-break-after " + num + " " + strconv.Itoa(n)
}

// HitSkip is how many hits gdb has to ignore: "5" and ">=5" stop from the 5th
// hit on (skip 4), ">5" from the 6th (skip 5). ok is false for no hit count or
// one that gdb cannot do.
func (b BPSpec) HitSkip() (int, bool) {
	h := strings.TrimSpace(b.Hit)
	if h == "" {
		return 0, false
	}
	plus := 0
	for _, p := range []string{">=", "==", ">", "="} {
		if strings.HasPrefix(h, p) {
			if p == ">" {
				plus = 1
			}
			h = strings.TrimSpace(h[len(p):])
			break
		}
	}
	n, err := strconv.Atoi(h)
	if err != nil || n < 1 {
		return 0, false
	}
	return n - 1 + plus, true
}

// RenderLog fills the {expr} holes of a log message; eval gives each value.
// "{{" and "}}" are the braces themselves.
func RenderLog(msg string, eval func(expr string) string) string {
	var out strings.Builder
	r := []rune(msg)
	for i := 0; i < len(r); i++ {
		switch {
		case r[i] == '{' && i+1 < len(r) && r[i+1] == '{':
			out.WriteByte('{')
			i++
		case r[i] == '}' && i+1 < len(r) && r[i+1] == '}':
			out.WriteByte('}')
			i++
		case r[i] == '{':
			j := i + 1
			for j < len(r) && r[j] != '}' {
				j++
			}
			if j >= len(r) { // no closing brace: keep the rest as it is
				out.WriteString(string(r[i:]))
				return out.String()
			}
			expr := strings.TrimSpace(string(r[i+1 : j]))
			if expr != "" {
				out.WriteString(eval(expr))
			}
			i = j
		default:
			out.WriteRune(r[i])
		}
	}
	return out.String()
}
