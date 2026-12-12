package sense

import (
	"fmt"
	"strings"
)

// HoverInfo is what the hover shows of a name defined in the file.
type HoverInfo struct {
	Kind  string // 変数, 関数, 引数 ...
	Title string // "x: list", "def f(a, b)"
	Lines []string
}

var kindNames = [...]string{
	KVar: "変数", KParam: "引数", KLoop: "ループ変数", KFunc: "関数", KClass: "クラス",
	KType: "型", KModule: "モジュール", KField: "フィールド", KMethod: "メソッド", KConst: "定数", KKeyword: "キーワード",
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
	s, e := pos, pos
	for s > 0 && isIdent(src[s-1]) {
		s--
	}
	for e < len(src) && isIdent(src[e]) {
		e++
	}
	if s == e || s > 0 && src[s-1] == '.' {
		return HoverInfo{}, false
	}
	y := r.lookup(string(src[s:e]), r.scopeAt(s))
	if y == nil || y.Kind == KKeyword {
		return HoverInfo{}, false
	}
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
			h.Title = y.Name + "（クラスのインスタンス）"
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
		h.Lines = append(h.Lines, fmt.Sprintf("宣言: %d 行目", l+1), "  "+line)
	}
	if y.uses > 0 {
		h.Lines = append(h.Lines, fmt.Sprintf("使用: %d か所", y.uses))
	}
	return h, true
}
