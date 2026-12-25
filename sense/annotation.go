package sense

import "strings"

// the annotations of java.lang (seen without an import); Override first, as
// the one wanted nearly always
var javaAnnotations = []Item{
	{"Override", "java.lang", KType},
	{"Deprecated", "java.lang", KType},
	{"SuppressWarnings", "java.lang", KType},
	{"FunctionalInterface", "java.lang", KType},
	{"SafeVarargs", "java.lang", KType},
}

// Annotations lists what may follow a Java '@' (start is just behind it):
// the standard annotations, then the others this file uses or declares. ok
// is false when there is no annotation at start: another language, a
// comment (@param), a string.
func (r *Result) Annotations(src []rune, start int, prefix string) (items []Item, ok bool) {
	if r.sp.Name != "Java" || start <= 0 || start > len(src) || src[start-1] != '@' {
		return nil, false
	}
	before := strings.TrimSpace(lineBefore(src, start-1))
	if strings.HasPrefix(before, "*") || strings.Contains(before, "//") || strings.Count(before, `"`)%2 == 1 {
		return nil, false
	}
	head := string(src[:start])
	if strings.LastIndex(head, "/*") > strings.LastIndex(head, "*/") {
		return nil, false
	}
	c := newCollector(prefix)
	for _, it := range javaAnnotations {
		c.add(it)
	}
	c.add(Item{Label: "interface", Kind: KKeyword}) // @interface declares one
	t := lex(r.sp, src, false).toks
	for i := 0; i+1 < len(t); i++ {
		if !t[i].is("@") {
			continue
		}
		n := t[i+1]
		if n.is("interface") && i+2 < len(t) {
			n = t[i+2]
		}
		if n.k == tIdent && n.pos != start { // not the name being typed
			c.add(Item{Label: n.s, Kind: KType})
		}
	}
	return c.items(), true
}
