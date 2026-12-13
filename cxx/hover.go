package cxx

import (
	"radgin/i18n"
	"strings"
)

// Hover describes the name under the mouse: what it is, its members or
// signatures, and a short note on how to use it.
type Hover struct {
	Kind  string   // 変数, 関数, 構造体, メンバ関数 ...
	Title string   // "vector<int> v", "struct Edge"
	Lines []string // members or overloads
	Doc   string
}

const maxHoverLines = 14

func isIdentRune(r rune) bool {
	return r == '_' || r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9'
}

// HoverAt explains the identifier containing src[pos].
func HoverAt(src []rune, pos int) (Hover, bool) {
	if pos < 0 || pos >= len(src) || !isIdentRune(src[pos]) {
		return Hover{}, false
	}
	start := pos
	for start > 0 && isIdentRune(src[start-1]) {
		start--
	}
	ts := lex(src, -1)
	idx := -1
	for i, t := range ts {
		if t.pos == start {
			idx = i
			break
		}
		if t.pos > start {
			break
		}
	}
	if idx < 0 || ts[idx].kind != 'i' {
		return Hover{}, false // a number, or inside a comment or string
	}
	name := ts[idx].s
	if notType[name] || qualifiers[name] || builtinWords[name] {
		return Hover{}, false
	}
	u := analyze(src, -1)

	// x.name / x->name
	if idx > 0 && (ts[idx-1].s == "." || ts[idx-1].s == "->") {
		t := u.norm(u.receiver(ts[:idx-1], ts[idx-1].s == "->", ts[idx-1].pos))
		if t == nil {
			return Hover{}, false
		}
		for _, m := range u.members(t, 0) {
			if m.name != name {
				continue
			}
			h := Hover{Kind: i18n.N("メンバ変数"), Title: typeStr(m.ret) + " " + t.String() + "::" + name}
			if m.method {
				h.Kind, h.Title = i18n.N("メンバ関数"), t.String()+"::"+name
				h.Lines = signatures(name, m)
			}
			h.Doc = memberDoc(t.Name, name)
			return h, true
		}
		return Hover{}, false
	}

	// names declared in this file
	if d := u.lookup(name, start); d != nil && !(idx > 0 && ts[idx-1].s == "::") {
		if d.fn {
			h := Hover{Kind: i18n.N("関数"), Title: name}
			for i := range u.decls {
				dc := &u.decls[i]
				if dc.name == name && dc.fn && len(h.Lines) < maxHoverLines {
					h.Lines = append(h.Lines, fnLine(name, dc.params, typeStr(dc.typ)))
				}
			}
			return h, true
		}
		t := u.typeOf(d, 0)
		h := Hover{Kind: i18n.N("変数"), Title: typeStr(d.typ) + " " + name}
		if d.typ == nil || d.typ.Name == "auto" || len(d.init) > 0 && d.typ.Name == "auto" {
			h.Title = "auto " + name
		}
		if t != nil {
			if s := t.String(); !strings.HasPrefix(h.Title, s+" ") {
				h.Title += "  : " + s
			}
			h.Lines = u.memberLines(t)
			h.Doc = typeDoc(t.Name)
		}
		if mem := u.memoryNote(d); mem != "" {
			h.Doc = strings.TrimSpace(mem + "\n" + h.Doc)
		}
		return h, true
	}
	if sd := u.structs[name]; sd != nil {
		h := Hover{Kind: i18n.N("構造体"), Title: "struct " + name}
		if len(sd.bases) > 0 {
			h.Title += " : " + strings.Join(sd.bases, ", ")
		}
		h.Lines = u.memberLines(&Type{Name: name})
		return h, true
	}
	if a := u.aliases[name]; a != nil {
		h := Hover{Kind: i18n.N("型の別名"), Title: "using " + name + " = " + a.String()}
		h.Lines = u.memberLines(a)
		h.Doc = typeDoc(u.norm(a).Name)
		return h, true
	}

	// the standard library
	loadStd()
	if es := stdFuncs[name]; len(es) > 0 {
		switch es[0].K {
		case 7, 22:
			h := Hover{Kind: i18n.N("std クラス"), Title: "std::" + name, Doc: typeDoc(name)}
			if ms := stdMembers(name); ms != nil {
				var names []string
				seen := map[string]bool{}
				for _, m := range ms {
					if !seen[m.name] {
						seen[m.name] = true
						names = append(names, m.name)
					}
				}
				h.Lines = wrapNames(names, 70)
			}
			return h, true
		case 6, 21:
			return Hover{Kind: i18n.N("std オブジェクト"), Title: es[0].R + " std::" + name, Doc: globalDoc(name)}, true
		}
		h := Hover{Kind: i18n.N("std 関数"), Title: "std::" + name, Doc: globalDoc(name)}
		for _, e := range es {
			if len(h.Lines) == maxHoverLines {
				h.Lines = append(h.Lines, i18n.Tf("…ほか %d 個", len(es)-maxHoverLines))
				break
			}
			h.Lines = append(h.Lines, fnLine(name, e.P, e.R))
		}
		return h, true
	}
	if doc := globalDoc(name); doc != "" { // macros and builtins: INT_MAX, __builtin_popcount ...
		return Hover{Kind: i18n.N("組み込み"), Title: name, Doc: doc}, true
	}
	return Hover{}, false
}

func typeStr(t *Type) string {
	if t == nil {
		return "?"
	}
	return t.String()
}

func fnLine(name, params, ret string) string {
	s := name + strings.TrimSuffix(params, " const")
	if ret != "" {
		s += " → " + ret
	}
	return s
}

func signatures(name string, m member) []string {
	if len(m.overloads) == 0 {
		return []string{fnLine(name, m.params, typeStr(m.ret))}
	}
	var out []string
	for _, o := range m.overloads {
		if len(out) == maxHoverLines {
			out = append(out, i18n.Tf("…ほか %d 個", len(m.overloads)-maxHoverLines))
			break
		}
		out = append(out, fnLine(name, o.params, o.ret))
	}
	return out
}

// memberLines lists a user struct's members ("int to", "unite(int a, int b) → bool").
// Standard types get their member names instead (they have dozens).
func (u *unit) memberLines(t *Type) []string {
	t = u.norm(t)
	if t == nil || t.Ptr > 0 {
		return nil
	}
	ms := u.members(t, 0)
	if len(ms) == 0 {
		return nil
	}
	if stdMembers(t.Name) != nil {
		var names []string
		seen := map[string]bool{}
		for _, m := range ms {
			if !seen[m.name] {
				seen[m.name] = true
				names = append(names, m.name)
			}
		}
		return wrapNames(names, 70)
	}
	var out []string
	for _, m := range ms {
		if len(out) == maxHoverLines {
			out = append(out, i18n.Tf("…ほか %d 個", len(ms)-maxHoverLines))
			break
		}
		if m.method {
			out = append(out, fnLine(m.name, m.params, typeStr(m.ret)))
		} else {
			out = append(out, typeStr(m.ret)+" "+m.name)
		}
	}
	return out
}

// wrapNames joins names into lines of at most width characters.
func wrapNames(names []string, width int) []string {
	var out []string
	cur := ""
	for _, n := range names {
		if cur != "" && len(cur)+2+len(n) > width {
			out = append(out, cur)
			cur = ""
			if len(out) == 4 {
				out = append(out, "…")
				return out
			}
		}
		if cur != "" {
			cur += ", "
		}
		cur += n
	}
	if cur != "" {
		out = append(out, cur)
	}
	return out
}
