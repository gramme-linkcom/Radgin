package cxx

import "strings"

// Sig is the parameter hint shown while typing a call's arguments.
type Sig struct {
	Name   string
	Params []string // of the overload shown
	Ret    string
	Active int // the argument the caret is in
	Index  int // which overload, of Count
	Count  int
}

var notCallee = setOf("if for while switch return sizeof alignof decltype catch static_assert alignas")

// SignatureAt finds the call whose parentheses enclose pos and describes
// the function being called.
func SignatureAt(src []rune, pos int) (Sig, bool) {
	ts := lex(src, pos)
	d, commas, k := 0, 0, len(ts)-1
	for steps := 0; k >= 0; k, steps = k-1, steps+1 {
		if steps > 600 {
			return Sig{}, false
		}
		switch ts[k].s {
		case ")", "]", "}":
			d++
		case "[", "{":
			if d == 0 {
				return Sig{}, false
			}
			d--
		case "(":
			if d > 0 {
				d--
				continue
			}
		case ";":
			return Sig{}, false
		case ",":
			if d == 0 {
				commas++
			}
		}
		if ts[k].s == "(" && d == 0 {
			break
		}
	}
	if k < 1 || ts[k-1].kind != 'i' || notCallee[ts[k-1].s] {
		return Sig{}, false
	}
	name := ts[k-1].s
	var os []overload
	u := analyze(src, -1)
	if k >= 2 && (ts[k-2].s == "." || ts[k-2].s == "->") {
		t := u.receiver(ts[:k-2], ts[k-2].s == "->", ts[k-2].pos)
		for _, m := range u.members(t, 0) {
			if m.name != name || !m.method {
				continue
			}
			if len(m.overloads) > 0 {
				os = m.overloads
			} else {
				ret := ""
				if m.ret != nil {
					ret = m.ret.String()
				}
				os = []overload{{m.params, ret}}
			}
			break
		}
	} else {
		for i := range u.decls {
			dc := &u.decls[i]
			if dc.name == name && dc.fn {
				ret := ""
				if dc.typ != nil {
					ret = dc.typ.String()
				}
				os = append(os, overload{dc.params, ret})
			}
		}
		if len(os) == 0 {
			loadStd()
			for _, e := range stdFuncs[name] {
				if e.K == 3 || e.K == 2 {
					os = append(os, overload{e.P, e.R})
				}
			}
		}
	}
	if len(os) == 0 {
		return Sig{}, false
	}
	pick := pickOverload(os, commas)
	o := os[pick]
	return Sig{Name: name, Params: paramList(o.params), Ret: o.ret, Active: commas, Index: pick, Count: len(os)}, true
}

// pickOverload prefers the overload a call is most likely written for
// that still has room for argument n.
func pickOverload(os []overload, n int) int {
	fits := func(o overload) bool {
		ps := paramList(o.params)
		return len(ps) > n || len(ps) > 0 && strings.Contains(ps[len(ps)-1], "...")
	}
	if p := primary(os); fits(os[p]) {
		return p
	}
	best, bestLen := -1, 1<<30
	for i, o := range os {
		if l := len(paramList(o.params)); fits(o) && l < bestLen {
			best, bestLen = i, l
		}
	}
	if best >= 0 {
		return best
	}
	longest := 0
	for i, o := range os {
		if len(paramList(o.params)) > len(paramList(os[longest].params)) {
			longest = i
		}
	}
	return longest
}

// receiver works out the type of the expression ending just before a "."
// or "->" (head is the tokens before that operator).
func (u *unit) receiver(head []tok, arrow bool, pos int) *Type {
	// walk back over the receiver: idents, ::, ., ->, [..], (..)
	s := len(head)
	for s > 0 {
		t := head[s-1]
		if t.s == "]" || t.s == ")" {
			d := 0
			k := s - 1
			for ; k >= 0; k-- {
				switch head[k].s {
				case "]", ")":
					d++
				case "[", "(":
					d--
				}
				if d == 0 {
					break
				}
			}
			if k < 0 {
				return nil
			}
			s = k
			if s == 0 || head[s-1].kind != 'i' && head[s-1].s != "]" && head[s-1].s != ")" {
				break // a parenthesised start like (*it)
			}
			continue
		}
		if t.kind != 'i' {
			break
		}
		s--
		if s > 0 && (head[s-1].s == "." || head[s-1].s == "->" || head[s-1].s == "::") {
			s--
			continue
		}
		break
	}
	recv := head[s:]
	if len(recv) == 0 {
		return nil
	}
	t := u.exprType(recv, pos, 0)
	if arrow {
		t = u.deref(t)
	}
	return t
}
