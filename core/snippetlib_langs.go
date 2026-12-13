package core

import (
	"radgin/i18n"
	"strings"
)

// ---------------------------------------------------------------- snippets for each language
//
// A snippet with Lang is offered only in files of those languages; the ids
// are the editor's (editor.LangDef.ID): cpp, c, java, python, go, rust,
// javascript, typescript, csharp ...

// SnippetLangs are the language ids a snippet's Lang may name.
var SnippetLangs = []string{"cpp", "c", "java", "python", "go", "rust", "javascript", "typescript",
	"csharp", "html", "css", "shell", "powershell", "sql", "markdown"}

// ForLang reports whether s is offered in a file of language id.
func (s Snippet) ForLang(id string) bool {
	if strings.TrimSpace(s.Lang) == "" {
		return true
	}
	for _, l := range strings.Split(s.Lang, ",") {
		if strings.EqualFold(strings.TrimSpace(l), id) {
			return true
		}
	}
	return false
}

func init() { library = append(library, langLibrary...) }

var langLibrary = []Snippet{
	// ---- C++
	{"main", i18n.N("main 関数（bits/stdc++）"), "#include <bits/stdc++.h>\nusing namespace std;\n\nint main() {\n\t${}\n}\n", "cpp", ""},
	{"fori", "for (i = 0; i < n; i++)", "for (int ${i} = 0; ${i} < ${n}; ${i}++) {\n\t${}\n}", "cpp,c", ""},

	// ---- C
	{"main", i18n.N("main 関数"), "#include <stdio.h>\n\nint main(void) {\n\t${}\n\treturn 0;\n}\n", "c", ""},

	// ---- Java
	{"main", i18n.N("Main クラスと main メソッド"), "public class Main {\n\tpublic static void main(String[] args) {\n\t\t${}\n\t}\n}\n", "java", "file"},
	{"psvm", i18n.N("main メソッド"), "public static void main(String[] args) {\n\t${}\n}", "java", "class"},
	{"main", i18n.N("main メソッド（クラスの中）"), "public static void main(String[] args) {\n\t${}\n}", "java", "class"},
	{"cpmain", i18n.N("競プロ用のひな形（速い入出力）"), "import java.io.*;\nimport java.util.*;\n\npublic class Main {\n\tpublic static void main(String[] args) throws IOException {\n\t\tFastReader in = new FastReader(System.in);\n\t\tPrintWriter out = new PrintWriter(new BufferedWriter(new OutputStreamWriter(System.out)));\n\t\t${}\n\t\tout.flush();\n\t}\n\n\tstatic class FastReader {\n\t\tprivate final BufferedReader br;\n\t\tprivate StringTokenizer st;\n\n\t\tFastReader(InputStream is) {\n\t\t\tbr = new BufferedReader(new InputStreamReader(is), 1 << 16);\n\t\t}\n\n\t\tString next() throws IOException {\n\t\t\twhile (st == null || !st.hasMoreTokens()) st = new StringTokenizer(br.readLine());\n\t\t\treturn st.nextToken();\n\t\t}\n\n\t\tint nextInt() throws IOException { return Integer.parseInt(next()); }\n\n\t\tlong nextLong() throws IOException { return Long.parseLong(next()); }\n\n\t\tdouble nextDouble() throws IOException { return Double.parseDouble(next()); }\n\t}\n}\n", "java", "file"},
	{"sout", "System.out.println", "System.out.println(${});", "java", "block"},
	{"souf", "System.out.printf", "System.out.printf(\"${%d}%n\", ${x});", "java", "block"},
	{"serr", i18n.N("System.err.println（デバッグ出力）"), "System.err.println(${});", "java", "block"},
	{"fori", "for (i = 0; i < n; i++)", "for (int ${i} = 0; ${i} < ${n}; ${i}++) {\n\t${}\n}", "java", "block"},
	{"fore", i18n.N("拡張 for 文"), "for (${int} ${x} : ${a}) {\n\t${}\n}", "java", "block"},
	{"scanner", i18n.N("Scanner で標準入力"), "Scanner sc = new Scanner(System.in);\n", "java", ""},
	{"list", "ArrayList", "List<${Integer}> ${list} = new ArrayList<>();", "java", ""},
	{"map", "HashMap", "Map<${String}, ${Integer}> ${map} = new HashMap<>();", "java", ""},
	{"arr", i18n.N("int 配列"), "int[] ${a} = new int[${n}];", "java", ""},

	// ---- Python
	{"main", i18n.N("main 関数"), "def main():\n\t${}\n\n\nif __name__ == \"__main__\":\n\tmain()\n", "python", ""},
	{"cpmain", i18n.N("競プロ用のひな形（速い入力）"), "import sys\n\ninput = sys.stdin.readline\n\n\ndef main():\n\t${}\n\n\nif __name__ == \"__main__\":\n\tmain()\n", "python", ""},
	{"ints", i18n.N("1 行の整数をまとめて読む"), "${a} = list(map(int, input().split()))", "python", ""},
	{"fori", "for i in range(n)", "for ${i} in range(${n}):\n\t${}", "python", ""},
	{"dd", "defaultdict", "from collections import defaultdict\n\n${d} = defaultdict(${int})\n", "python", ""},
	{"recur", i18n.N("再帰の深さの上限を上げる"), "import sys\n\nsys.setrecursionlimit(${10**7})\n", "python", ""},

	// ---- Go
	{"main", i18n.N("package main と main 関数"), "package main\n\nimport \"fmt\"\n\nfunc main() {\n\t${}\n\tfmt.Println()\n}\n", "go", ""},
	{"cpmain", i18n.N("競プロ用のひな形（bufio で速い入出力）"), "package main\n\nimport (\n\t\"bufio\"\n\t\"fmt\"\n\t\"os\"\n)\n\nvar in = bufio.NewReader(os.Stdin)\nvar out = bufio.NewWriter(os.Stdout)\n\nfunc main() {\n\tdefer out.Flush()\n\tvar n int\n\tfmt.Fscan(in, &n)\n\t${}\n\tfmt.Fprintln(out, n)\n}\n", "go", ""},
	{"fori", "for i := 0; i < n; i++", "for ${i} := 0; ${i} < ${n}; ${i}++ {\n\t${}\n}", "go", ""},
	{"iferr", "if err != nil", "if err != nil {\n\treturn ${err}\n}", "go", ""},

	// ---- Rust
	{"main", i18n.N("main 関数"), "fn main() {\n\t${}\n}\n", "rust", ""},
	{"cpmain", i18n.N("競プロ用のひな形（標準入力をまとめて読む）"), "use std::io::{self, Read, Write};\n\nfn main() {\n\tlet mut s = String::new();\n\tio::stdin().read_to_string(&mut s).unwrap();\n\tlet mut it = s.split_ascii_whitespace();\n\tlet mut next = || it.next().unwrap();\n\tlet out = io::stdout();\n\tlet mut out = io::BufWriter::new(out.lock());\n\tlet n: usize = next().parse().unwrap();\n\t${}\n\twriteln!(out, \"{}\", n).unwrap();\n}\n", "rust", ""},
	{"fori", "for i in 0..n", "for ${i} in 0..${n} {\n\t${}\n}", "rust", ""},

	// ---- JavaScript / TypeScript
	{"log", "console.log", "console.log(${});", "javascript,typescript", ""},
	{"fn", i18n.N("関数"), "function ${name}(${}) {\n\t\n}", "javascript,typescript", ""},
	{"afn", i18n.N("アロー関数"), "const ${name} = (${}) => {\n\t\n};", "javascript,typescript", ""},
	{"fori", "for (let i = 0; i < n; i++)", "for (let ${i} = 0; ${i} < ${n}; ${i}++) {\n\t${}\n}", "javascript,typescript", ""},
	{"cpmain", i18n.N("競プロ用のひな形（標準入力をまとめて読む）"), "const input = require(\"fs\").readFileSync(0, \"utf8\").split(/\\s+/);\nlet p = 0;\nconst next = () => input[p++];\n\nconst n = Number(next());\n${}\nconsole.log(n);\n", "javascript,typescript", ""},

	// ---- C#
	{"main", i18n.N("Main メソッド"), "using System;\n\nclass Program {\n\tstatic void Main(string[] args) {\n\t\t${}\n\t}\n}\n", "csharp", "file"},
	{"main", i18n.N("Main メソッド（クラスの中）"), "static void Main(string[] args) {\n\t${}\n}", "csharp", "class"},
	{"cw", "Console.WriteLine", "Console.WriteLine(${});", "csharp", "block"},
}

// ForScope reports whether s is offered at a place of the given kind
// (sense.Result.ScopeKind: "file", "class", "block"; "" when it is not
// known, which counts as "file").
func (s Snippet) ForScope(kind string) bool {
	if s.Scope == "" {
		return true
	}
	if kind == "" {
		kind = "file"
	}
	return strings.EqualFold(strings.TrimSpace(s.Scope), kind)
}
