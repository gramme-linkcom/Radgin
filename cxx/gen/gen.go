//go:build ignore

// gen builds cxx/stddb.json.gz, the standard-library symbol database the
// built-in completion uses. It asks clangd (only needed here, at build time)
// for the members of each container and for everything in namespace std,
// using the installed MinGW libstdc++ headers.
//
//	go run cxx/gen/gen.go [path to clangd]
package main

import (
	"bufio"
	"compress/gzip"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
)

// Placeholder element types: T, K, V show up in signatures as written.
var types = []struct{ name, decl string }{
	{"vector", "vector<T>"}, {"deque", "deque<T>"}, {"list", "list<T>"}, {"forward_list", "forward_list<T>"},
	{"set", "set<T>"}, {"multiset", "multiset<T>"}, {"unordered_set", "unordered_set<T>"}, {"unordered_multiset", "unordered_multiset<T>"},
	{"map", "map<K, V>"}, {"multimap", "multimap<K, V>"}, {"unordered_map", "unordered_map<K, V>"}, {"unordered_multimap", "unordered_multimap<K, V>"},
	{"priority_queue", "priority_queue<T>"}, {"queue", "queue<T>"}, {"stack", "stack<T>"},
	{"string", "string"}, {"string_view", "string_view"}, {"pair", "pair<T, V>"}, {"bitset", "bitset<64>"},
	{"array", "array<T, 4>"}, {"optional", "optional<T>"}, {"complex", "complex<double>"}, {"valarray", "valarray<T>"},
	{"stringstream", "stringstream"}, {"istringstream", "istringstream"}, {"ostringstream", "ostringstream"},
	{"mt19937", "mt19937"}, {"mt19937_64", "mt19937_64"}, {"random_device", "random_device"},
	{"uniform_int_distribution", "uniform_int_distribution<long long>"}, {"function", "function<T()>"},
}

type entry struct {
	N string `json:"n"`           // name
	P string `json:"p,omitempty"` // "(params) const"; empty for fields and types
	R string `json:"r,omitempty"` // return / field type
	K int    `json:"k"`           // LSP CompletionItemKind
}

type db struct {
	Types   map[string][]entry `json:"types"`
	Globals []entry            `json:"globals"`
}

const head = "#include <bits/stdc++.h>\nusing namespace std;\nstruct T {}; struct K {}; struct V {};\n" +
	"bool operator<(T, T); bool operator<(K, K); bool operator==(T, T); bool operator==(K, K);\n" +
	"template<> struct std::hash<T> { size_t operator()(T) const; }; template<> struct std::hash<K> { size_t operator()(K) const; }; void probe() {\n    "

func main() {
	clangd := `C:\Program Files\LLVM\bin\clangd.exe`
	if len(os.Args) > 1 {
		clangd = os.Args[1]
	}
	dir, _ := os.MkdirTemp("", "radgin-gen")
	defer os.RemoveAll(dir)
	os.WriteFile(filepath.Join(dir, "compile_flags.txt"), []byte("-xc++\n-std=gnu++23\n--target=x86_64-w64-mingw32\n"), 0o644)
	os.WriteFile(filepath.Join(dir, ".clangd"), []byte("Index:\n  StandardLibrary: No\n"), 0o644)
	c := start(clangd, dir)
	defer c.cmd.Process.Kill()

	out := db{Types: map[string][]entry{}}
	for _, t := range types {
		line := t.decl + " x; x."
		items := c.complete(head+line+"\n}\n", 5, len("    "+line))
		var es []entry
		for _, it := range items {
			if it.K != 2 && it.K != 5 { // methods and fields
				continue
			}
			if strings.HasPrefix(it.N, "_") || strings.HasPrefix(it.N, "operator") {
				continue
			}
			es = append(es, it)
		}
		es = cleanAll(es, t.name, t.decl)
		if len(es) == 0 {
			log.Printf("warning: no members for %s", t.decl)
		}
		out.Types[t.name] = es
		fmt.Fprintf(os.Stderr, "%-26s %3d members\n", t.name, len(es))
	}
	for _, it := range c.complete(head+"std::\n}\n", 5, len("    std::")) {
		switch it.K {
		case 3, 7, 22, 21, 6: // functions, classes, structs, constants, variables (cin, cout)
		default:
			continue
		}
		if strings.HasPrefix(it.N, "_") || strings.Contains(it.N, "__") {
			continue
		}
		out.Globals = append(out.Globals, it)
	}
	out.Globals = cleanAll(out.Globals, "", "")
	sort.SliceStable(out.Globals, func(i, j int) bool { return out.Globals[i].N < out.Globals[j].N })
	fmt.Fprintf(os.Stderr, "globals: %d\n", len(out.Globals))

	f, err := os.Create(filepath.Join("cxx", "stddb.json.gz"))
	if err != nil {
		log.Fatal(err)
	}
	zw, _ := gzip.NewWriterLevel(f, gzip.BestCompression)
	json.NewEncoder(zw).Encode(out)
	zw.Close()
	f.Close()
}

// ---------------------------------------------------------------- minimal LSP client

type client struct {
	cmd *exec.Cmd
	in  io.Writer
	r   *bufio.Reader
	id  int
	ver int
	uri string
}

func start(bin, dir string) *client {
	cmd := exec.Command(bin, "--background-index=false", "--header-insertion=never", "--limit-results=0",
		"--completion-style=detailed", "--completion-parse=always", "--log=error")
	cmd.Dir = dir
	in, _ := cmd.StdinPipe()
	outp, _ := cmd.StdoutPipe()
	cmd.Stderr = io.Discard
	if err := cmd.Start(); err != nil {
		log.Fatal(err)
	}
	c := &client{cmd: cmd, in: in, r: bufio.NewReaderSize(outp, 1<<20),
		uri: "file:///" + filepath.ToSlash(filepath.Join(dir, "main.cpp"))}
	c.call("initialize", map[string]any{"processId": os.Getpid(), "rootUri": nil, "capabilities": map[string]any{}})
	c.send("initialized", map[string]any{}, false)
	return c
}

func (c *client) send(method string, params any, withID bool) int {
	m := map[string]any{"jsonrpc": "2.0", "method": method, "params": params}
	if withID {
		c.id++
		m["id"] = c.id
	}
	b, _ := json.Marshal(m)
	fmt.Fprintf(c.in, "Content-Length: %d\r\n\r\n%s", len(b), b)
	return c.id
}

func (c *client) call(method string, params any) json.RawMessage {
	id := c.send(method, params, true)
	for {
		n := 0
		for {
			l, err := c.r.ReadString('\n')
			if err != nil {
				log.Fatal("clangd exited")
			}
			l = strings.TrimSpace(l)
			if l == "" {
				break
			}
			if v, ok := strings.CutPrefix(l, "Content-Length:"); ok {
				n, _ = strconv.Atoi(strings.TrimSpace(v))
			}
		}
		b := make([]byte, n)
		io.ReadFull(c.r, b)
		var m struct {
			ID     *int            `json:"id"`
			Method string          `json:"method"`
			Result json.RawMessage `json:"result"`
		}
		json.Unmarshal(b, &m)
		if m.ID != nil && *m.ID == id && m.Method == "" {
			return m.Result
		}
	}
}

func (c *client) complete(text string, line, col int) []entry {
	c.ver++
	if c.ver == 1 {
		c.send("textDocument/didOpen", map[string]any{"textDocument": map[string]any{"uri": c.uri, "languageId": "cpp", "version": 1, "text": text}}, false)
	} else {
		c.send("textDocument/didChange", map[string]any{"textDocument": map[string]any{"uri": c.uri, "version": c.ver},
			"contentChanges": []any{map[string]any{"text": text}}}, false)
	}
	raw := c.call("textDocument/completion", map[string]any{"textDocument": map[string]any{"uri": c.uri},
		"position": map[string]any{"line": line, "character": col}})
	var res struct {
		Items []struct {
			Label      string `json:"label"`
			Detail     string `json:"detail"`
			InsertText string `json:"insertText"`
			Kind       int    `json:"kind"`
		} `json:"items"`
	}
	json.Unmarshal(raw, &res)
	var out []entry
	seen := map[string]bool{}
	for _, it := range res.Items {
		label := strings.TrimLeft(it.Label, " •")
		name := it.InsertText
		if name == "" {
			name = label
		}
		params := strings.TrimPrefix(label, name)
		if i := strings.IndexByte(params, '('); i > 0 { // template args before the parens: name<T>(...)
			params = params[i:]
		}
		e := entry{N: name, P: params, R: it.Detail, K: it.Kind}
		key := e.N + e.P
		if seen[key] {
			continue
		}
		seen[key] = true
		out = append(out, e)
	}
	return out
}

// ---------------------------------------------------------------- cleaning
//
// clangd shows libstdc++'s internals as written: allocator arguments,
// SFINAE return types, execution-policy overloads. Those are dropped and
// the member typedefs are rewritten to the placeholders the completion
// engine substitutes (E element, K key, V mapped, iter, self).

var dropIf = []string{"__", "_M_", "decltype(", "_If_sv", "ExecutionPolicy", "node_type", "Kt ", "Kt &", "Pair &&",
	"Rg &&", "allocator", "initializer_list", "_Expr", "insert_return_type", "Cmp2", "_Require", "enable_if",
	"variant<", "Elements...", "Tp1, Tp2", "Int,", "svt", "istreambuf_iterator", "CharT", "_Bit_", "Vp z"}

var dropNames = map[string]bool{"get_allocator": true, "extract": true, "resize_and_overwrite": true, "max_size": true,
	"append_range": true, "assign_range": true, "insert_range": true, "prepend_range": true, "replace_with_range": true,
	"push_range": true}

type rule struct{ from, to string }

func cleanAll(es []entry, typ, decl string) []entry {
	setLike := strings.Contains(typ, "set")
	var rules []rule
	if strings.Contains(decl, "<") {
		// "array<T, 4>", "bitset<64ULL>", "map<K, V>" mean the container itself
		rules = append(rules, rule{decl, "self"}, rule{strings.Replace(decl, "<64>", "<64ULL>", 1), "self"})
	}
	rules = append(rules,
		rule{"basic_string<char, std::char_traits<char>, std::allocator<char>>", "string"},
		rule{"basic_string<char>", "string"},
		rule{"basic_string_view<char, std::char_traits<char>>", "string_view"},
		rule{"std::", ""})
	words := map[string]string{
		"value_type": "E", "reference": "E", "const_reference": "E", "pointer": "E*", "const_pointer": "E*",
		"size_type": "size_t", "difference_type": "ptrdiff_t", "key_type": "K", "mapped_type": "V",
		"iterator": "iter", "const_iterator": "iter", "reverse_iterator": "iter", "const_reverse_iterator": "iter",
		"local_iterator": "iter", "const_local_iterator": "iter",
		"Tp": "T", "RAIter": "It", "FIter": "It", "BIter": "It", "IIter": "It", "OIter": "It",
		"ForwardIterator": "It", "InputIterator": "It", "OutputIterator": "Out", "RandomAccessIterator": "It",
		"BidirectionalIterator": "It", "ForwardIterator1": "It1", "ForwardIterator2": "It2", "InputIterator1": "It1",
		"InputIterator2": "It2", "II": "It", "OI": "Out", "Compare": "Cmp",
	}
	if setLike {
		words["key_type"] = "E"
	}
	fix := func(s string) string {
		s = strings.ReplaceAll(s, "__const_iterator", "iter")
		for _, r := range rules {
			s = strings.ReplaceAll(s, r.from, r.to)
		}
		return replaceWords(s, words)
	}
	type key struct{ n, p string }
	var out []entry
	at := map[key]int{}
	for _, e := range es {
		if dropNames[e.N] {
			continue
		}
		e.P = strings.ReplaceAll(e.P, "__const_iterator", "iter")
		bad := false
		for _, d := range dropIf {
			if strings.Contains(e.P, d) {
				bad = true
			}
		}
		if bad {
			continue
		}
		e.P, e.R = fix(e.P), fix(e.R)
		for _, d := range dropIf {
			if strings.Contains(e.R, d) {
				e.R = ""
			}
		}
		if strings.Contains(e.R, "typename") || strings.Contains(e.R, "common_type") || strings.Contains(e.R, "::") {
			e.R = ""
		}
		e.R = strings.TrimSuffix(strings.TrimSuffix(strings.TrimPrefix(e.R, "const "), " &&"), " &")
		if e.K == 7 || e.K == 22 { // class templates: "<typename Tp, typename Alloc>"
			e.P, e.R = "", ""
		}
		// overloads that differ only in const / && collapse into one
		norm := strings.NewReplacer("const ", "", "&&", "&", " const", "").Replace(e.P)
		k := key{e.N, norm}
		if i, ok := at[k]; ok {
			if strings.Contains(out[i].P, "&&") && !strings.Contains(e.P, "&&") {
				out[i] = e
			}
			continue
		}
		at[k] = len(out)
		out = append(out, e)
	}
	return out
}

func replaceWords(s string, words map[string]string) string {
	var b strings.Builder
	isWord := func(c byte) bool {
		return c == '_' || c >= '0' && c <= '9' || c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z'
	}
	for i := 0; i < len(s); {
		if !isWord(s[i]) {
			b.WriteByte(s[i])
			i++
			continue
		}
		j := i
		for j < len(s) && isWord(s[j]) {
			j++
		}
		w := s[i:j]
		if r, ok := words[w]; ok {
			w = r
		}
		b.WriteString(w)
		i = j
	}
	return b.String()
}
