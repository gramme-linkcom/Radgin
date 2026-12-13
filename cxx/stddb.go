package cxx

import (
	"bytes"
	"compress/gzip"
	_ "embed"
	"encoding/json"
	"radgin/i18n"
	"sort"
	"strings"
	"sync"
)

// stddb.json.gz is the standard library as clangd sees it with the MinGW
// libstdc++ headers, cleaned up by gen/gen.go: every member of the common
// containers and every function, class and object in namespace std. It is
// about 20 KB in the exe and is read on the first completion.
//
//go:embed stddb.json.gz
var stdDBGz []byte

type dbEntry struct {
	N string `json:"n"`
	P string `json:"p"`
	R string `json:"r"`
	K int    `json:"k"`
}

var (
	stdOnce    sync.Once
	stdTypes   map[string][]member
	stdFuncs   map[string][]dbEntry // free functions and objects, overloads in order
	stdGlobals []Item               // one per name, sorted
)

func loadStd() {
	stdOnce.Do(func() {
		stdTypes = map[string][]member{}
		stdFuncs = map[string][]dbEntry{}
		var db struct {
			Types   map[string][]dbEntry `json:"types"`
			Globals []dbEntry            `json:"globals"`
		}
		zr, err := gzip.NewReader(bytes.NewReader(stdDBGz))
		if err == nil {
			err = json.NewDecoder(zr).Decode(&db)
		}
		if err != nil {
			return
		}
		for name, es := range db.Types {
			stdTypes[name] = groupMembers(es)
		}
		for _, e := range db.Globals {
			stdFuncs[e.N] = append(stdFuncs[e.N], e)
		}
		for name, es := range stdFuncs {
			stdGlobals = append(stdGlobals, globalItem(name, es))
		}
		sort.Slice(stdGlobals, func(i, j int) bool { return stdGlobals[i].Label < stdGlobals[j].Label })
	})
}

// stdMembers lists the members of a standard type, or nil.
func stdMembers(name string) []member {
	loadStd()
	return stdTypes[name]
}

// isStdType reports whether name is a standard class we know members of.
func isStdType(name string) bool {
	loadStd()
	return stdTypes[name] != nil
}

// groupMembers makes one member per name; its params are those of the
// overload a call most likely means, the others kept for signature help.
func groupMembers(es []dbEntry) []member {
	var out []member
	at := map[string]int{}
	for _, e := range es {
		i, ok := at[e.N]
		if !ok {
			i = len(out)
			at[e.N] = i
			out = append(out, member{name: e.N, method: e.K != 5})
		}
		m := &out[i]
		if m.method {
			m.overloads = append(m.overloads, overload{params: e.P, ret: e.R})
		} else {
			m.ret = parseTypeString(e.R)
		}
	}
	for i := range out {
		m := &out[i]
		if !m.method {
			continue
		}
		p := primary(m.overloads)
		m.params, m.ret = m.overloads[p].params, retType(m.overloads[p].ret)
	}
	return out
}

type overload struct{ params, ret string }

func retType(s string) *Type {
	if s == "" {
		return nil
	}
	return parseTypeString(s)
}

// primary picks the overload a completed call is written for: the fewest
// required arguments but at least one when some overload takes any,
// preferring ones that do not start with an iterator (m.erase(key) over
// m.erase(it)).
func primary(os []overload) int {
	best, bestScore := 0, 1<<30
	for i, o := range os {
		n := requiredParams(o.params)
		score := n * 4
		if n == 0 && hasParams(o.params) {
			score = 2 // only defaulted parameters: s.substr(pos, n)
		} else if n == 0 {
			score = 100
		}
		if strings.HasPrefix(o.params, "(iter") || strings.HasPrefix(o.params, "(It ") {
			score++
		}
		if score < bestScore {
			best, bestScore = i, score
		}
	}
	return best
}

func paramList(params string) []string {
	p := strings.TrimSpace(params)
	if i := strings.LastIndexByte(p, ')'); i >= 0 {
		p = p[:i]
	}
	p = strings.TrimSpace(strings.TrimPrefix(p, "("))
	if p == "" || p == "void" {
		return nil
	}
	ps := splitTop(p)
	for i := range ps {
		ps[i] = strings.TrimSpace(ps[i])
	}
	return ps
}

func hasParams(params string) bool { return len(paramList(params)) > 0 }

func requiredParams(params string) int {
	n := 0
	for _, p := range paramList(params) {
		if strings.Contains(p, "=") {
			break
		}
		n++
	}
	return n
}

func globalItem(name string, es []dbEntry) Item {
	e := es[0]
	switch e.K {
	case 7, 22:
		return Item{Label: name, Detail: i18n.T("std クラス"), Insert: name, Kind: KType}
	case 6, 21:
		return Item{Label: name, Detail: e.R, Insert: name, Kind: KVar}
	}
	os := make([]overload, len(es))
	for i, e := range es {
		os[i] = overload{e.P, e.R}
	}
	p := os[primary(os)]
	return Item{Label: name, Detail: fnDetail(p.params, p.ret, len(os)), Insert: CallSnippet(name, p.params), Kind: KFunc}
}

// fnDetail is "(const T &a, const T &b) → T  +2".
func fnDetail(params, ret string, n int) string {
	d := strings.TrimSuffix(params, " const")
	if ret != "" {
		d += " → " + ret
	}
	if n > 1 {
		d += "  +" + itoa(n-1)
	}
	return d
}

func itoa(n int) string {
	if n < 10 {
		return string(rune('0' + n))
	}
	return itoa(n/10) + string(rune('0'+n%10))
}

// Globals lists everything in namespace std (functions, classes, cin and
// cout ...), one item per name, sorted by name.
func Globals() []Item {
	loadStd()
	return stdGlobals
}
