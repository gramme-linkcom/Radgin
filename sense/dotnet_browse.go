package sense

import "sort"

// ---------------------------------------------------------------- listing a project's DLLs
//
// The type browser (an object browser's list) shows the namespaces of the
// project's assemblies and the types in each. Nothing is kept for it: the
// lists come from the assemblies' indexes when asked for.

// ExtActive tells whether a C# project's assemblies are loaded.
func ExtActive() bool { return extActive() }

// ExtNamespaces lists the namespaces the assemblies declare; "" (the global
// namespace) comes first when some type lives there.
func ExtNamespaces() []string {
	nss := extNamespaces()
	if len(ExtTypes("")) > 0 {
		return append([]string{""}, nss...)
	}
	return nss
}

// ExtTypes lists the public types (not nested ones) of a namespace.
func ExtTypes(ns string) (out []string) {
	defer func() {
		if recover() != nil {
			out = nil
		}
	}()
	ext.mu.Lock()
	refs := ext.refs
	ext.mu.Unlock()
	seen := map[string]bool{}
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
			if d.ns == ns && d.flags&7 == 1 && !seen[d.name] {
				seen[d.name] = true
				out = append(out, d.name)
			}
		}
		n.Close()
	}
	sort.Strings(out)
	return out
}
