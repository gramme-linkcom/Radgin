package sense

import (
	"radgin/i18n"
	"strings"
)

// HoverInfo is what the hover shows of a name defined in the file.
type HoverInfo struct {
	Kind  string // 変数, 関数, 引数 ...
	Title string // "x: list", "def f(a, b)"
	Lines []string
	Doc   string // prose (the summary of a DLL's documentation)
}

var kindNames = [...]string{
	KVar: i18n.N("変数"), KParam: i18n.N("引数"), KLoop: i18n.N("ループ変数"), KFunc: i18n.N("関数"), KClass: i18n.N("クラス"),
	KType: i18n.N("型"), KModule: i18n.N("モジュール"), KField: i18n.N("フィールド"), KMethod: i18n.N("メソッド"), KConst: i18n.N("定数"), KKeyword: i18n.N("キーワード"),
}

// typeName is a type string ("t:list", "k:deque", "r:int" ...) as people write it.
func typeName(typ string) string {
	typ = typeLabel(typ)
	i := strings.IndexByte(typ, ':')
	if i < 0 {
		return typ
	}
	switch typ[:i] {
	case "t", "s":
		return typ[i+1:]
	case "k":
		return "type[" + typ[i+1:] + "]"
	case "r":
		return "() -> " + typ[i+1:]
	case "mod":
		return "module " + typ[i+1:]
	}
	return ""
}

// Hover describes the name at pos: its kind, what it holds, and where and
// how it is declared.
func (r *Result) Hover(src []rune, pos int) (HoverInfo, bool) {
	r.useNow()
	s, e := pos, pos
	for s > 0 && isIdent(src[s-1]) {
		s--
	}
	for e < len(src) && isIdent(src[e]) {
		e++
	}
	if s == e {
		return HoverInfo{}, false
	}
	var y *Sym
	if s > 0 && src[s-1] == '.' { // a member of what is before the dot
		t, ok := r.target(src, pos)
		switch {
		case !ok:
			return HoverInfo{}, false
		case t.sym == nil:
			return libHover(t)
		}
		y = t.sym
	} else if y = r.lookup(string(src[s:e]), r.scopeAt(s)); y == nil || y.Kind == KKeyword {
		if t, ok := r.target(src, pos); ok && t.sym == nil { // a type of the project's DLLs
			return libHover(t)
		}
		return HoverInfo{}, false
	}
	return r.symInfo(src, y), true
}

// symInfo is the hover of a symbol of the file whose text is src.
func (r *Result) symInfo(src []rune, y *Sym) HoverInfo {
	h := HoverInfo{Kind: kindNames[y.Kind], Title: y.Name}
	switch {
	case y.Detail != "" && (y.Kind == KFunc || y.Kind == KMethod):
		h.Title = y.Name + y.Detail
	case y.Detail != "":
		h.Title = y.Name + ": " + y.Detail
	default:
		if t, cls := r.symType(y, 0); typeName(t) != "" {
			h.Title = y.Name + ": " + typeName(t)
		} else if cls != nil && y.Kind != KClass {
			h.Title = y.Name + i18n.T("（クラスのインスタンス）")
		}
	}
	if y.Pos >= 0 && y.Pos < len(src) {
		l, _ := r.lineCol(y.Pos)
		end := len(src)
		if l+1 < len(r.lines) {
			end = r.lines[l+1]
		}
		line := strings.TrimSpace(string(src[r.lines[l]:min(end, len(src))]))
		if len([]rune(line)) > 80 {
			line = string([]rune(line)[:80]) + "…"
		}
		h.Lines = append(h.Lines, i18n.Tf("宣言: %d 行目", l+1), "  "+line)
	}
	if y.uses > 0 {
		h.Lines = append(h.Lines, i18n.Tf("使用: %d か所", y.uses))
	}
	return h
}

// libHover is what the hover shows of a name that a DLL of the project declares.
func libHover(t target) (HoverInfo, bool) {
	li, ok := ExtInfo(t.typ, t.member)
	if !ok {
		return HoverInfo{}, false
	}
	h := HoverInfo{Kind: li.Kind, Title: strings.TrimPrefix(li.Decl, "public "), Doc: li.Doc}
	h.Lines = append(h.Lines, i18n.Tf("宣言: %s（%s）", li.Type, li.Asm))
	return h, true
}
