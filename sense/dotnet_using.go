package sense

import (
	"sort"
	"strings"
)

// ---------------------------------------------------------------- namespaces after "using"

// bclNamespaces: the namespaces of the .NET class library that a "using" line
// most often names (the project's own are added from its assemblies).
var bclNamespaces = []string{
	"System", "System.Buffers", "System.Collections", "System.Collections.Concurrent", "System.Collections.Generic",
	"System.Collections.Immutable", "System.Collections.ObjectModel", "System.ComponentModel", "System.Data",
	"System.Diagnostics", "System.Drawing", "System.Globalization", "System.IO", "System.IO.Compression",
	"System.IO.Pipes", "System.Linq", "System.Linq.Expressions", "System.Net", "System.Net.Http",
	"System.Net.Http.Json", "System.Net.Sockets", "System.Net.WebSockets", "System.Numerics", "System.Reflection",
	"System.Resources", "System.Runtime", "System.Runtime.CompilerServices", "System.Runtime.InteropServices",
	"System.Runtime.Serialization", "System.Security", "System.Security.Cryptography", "System.Text",
	"System.Text.Json", "System.Text.Json.Serialization", "System.Text.RegularExpressions", "System.Threading",
	"System.Threading.Channels", "System.Threading.Tasks", "System.Timers", "System.Xml", "System.Xml.Linq",
	"System.Xml.Serialization",
}

// usingName: when the text before the caret is the start of a using line
// ("using System.Col"), the namespace written so far ("System"; "" right after
// "using "); ok is false for any other line.
func usingName(before string) (name string, ok bool) {
	s := strings.TrimLeft(before, " \t")
	s = strings.TrimPrefix(s, "global ")
	if !strings.HasPrefix(s, "using ") {
		return "", false
	}
	s = strings.TrimLeft(s[6:], " \t")
	for _, c := range s {
		if !(c == '.' || c == '_' || c >= '0' && c <= '9' || c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c > 127) {
			return "", false // "static", "X = ...", a using statement
		}
	}
	if s == "static" {
		return "", false
	}
	return strings.TrimSuffix(s, "."), true
}

// nsChildren: the names that may follow prefix (a namespace, or "" for the
// first part) among the namespaces known.
func nsChildren(prefix string) []string {
	set := map[string]bool{}
	add := func(ns string) {
		if prefix != "" {
			if !strings.HasPrefix(ns, prefix+".") {
				return
			}
			ns = ns[len(prefix)+1:]
		}
		if i := strings.IndexByte(ns, '.'); i >= 0 {
			ns = ns[:i]
		}
		if ns != "" {
			set[ns] = true
		}
	}
	for _, ns := range bclNamespaces {
		add(ns)
	}
	if extActive() {
		for _, ns := range extNamespaces() {
			add(ns)
		}
	}
	out := make([]string, 0, len(set))
	for n := range set {
		out = append(out, n)
	}
	sort.Strings(out)
	return out
}

func nsItems(prefix string) []Item {
	var out []Item
	for _, n := range nsChildren(prefix) {
		out = append(out, Item{Label: n, Kind: KModule})
	}
	return out
}

// usingsOf: the namespaces the file brings in with "using X.Y;".
func usingsOf(src []rune) []string {
	n := min(len(src), 16<<10)
	var out []string
	for _, line := range strings.Split(string(src[:n]), "\n") {
		line = strings.TrimSpace(line)
		if strings.HasPrefix(line, "namespace ") { // names of the namespaces around the code are in reach too
			ns := strings.TrimSpace(strings.TrimRight(strings.TrimPrefix(line, "namespace "), "{; \t\r"))
			for ns != "" && !strings.ContainsAny(ns, " (") {
				out = append(out, ns)
				i := strings.LastIndexByte(ns, '.')
				if i < 0 {
					break
				}
				ns = ns[:i]
			}
			continue
		}
		if !strings.HasPrefix(line, "using ") && !strings.HasPrefix(line, "global using ") {
			continue
		}
		line = strings.TrimPrefix(strings.TrimPrefix(line, "global "), "using ")
		line = strings.TrimSuffix(strings.TrimSpace(line), ";")
		if line == "" || strings.ContainsAny(line, "=( ") {
			continue
		}
		out = append(out, strings.TrimSpace(line))
	}
	return out
}

// eachGlobalItem hands add the types the assemblies declare in the global namespace
// and in the namespaces the file uses, for completion.
func eachGlobalItem(usings []string, add func(Item)) {
	if !extActive() {
		return
	}
	seen := make(map[string]bool, len(usings)+1)
	for i := -1; i < len(usings); i++ {
		ns := ""
		if i >= 0 {
			ns = usings[i]
		}
		if seen[ns] {
			continue
		}
		seen[ns] = true
		for _, it := range extNamespaceItems(ns) {
			add(it)
		}
	}
}

func extNamespaceItems(ns string) (out []Item) {
	defer func() {
		if recover() != nil {
			out = nil
		}
	}()
	ext.mu.Lock()
	if it, ok := ext.items[ns]; ok {
		ext.mu.Unlock()
		return it
	}
	refs := ext.refs
	gen := ext.gen.Load()
	ext.mu.Unlock()
	names := map[string]bool{}
	for _, p := range refs {
		ix := indexOf(p)
		if ix == nil {
			continue
		}
		rows := ix.find(true, hash64(ns))
		if len(rows) == 0 {
			continue
		}
		n, err := openNet(p)
		if err != nil {
			continue
		}
		for _, r := range rows {
			d := n.typeDef(r)
			if d.ns != ns || names[d.name] || !okName(d.name) {
				continue
			}
			names[d.name] = true
			kind := KClass
			if d.flags&tfInterface != 0 {
				kind = KType
			} else if d.extends&3 == 1 {
				if ens, en := n.typeRefName(d.extends >> 2); ens == "System" && en == "Enum" {
					kind = KType
				}
			}
			out = append(out, Item{Label: d.name, Detail: ns, Kind: kind})
		}
		n.Close()
	}
	ext.mu.Lock()
	if ext.gen.Load() == gen && !ext.busyAny() {
		if ext.items == nil || len(ext.items) >= 80 {
			ext.items = map[string][]Item{}
		}
		ext.items[ns] = out
	}
	ext.mu.Unlock()
	return out
}
