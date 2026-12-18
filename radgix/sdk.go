package radgix

import (
	"fmt"
	"sort"
	"strings"
)

// APIEntry describes one thing of the radgix.* API. API is the single list
// the type definitions (radgix.d.ts) and the documentation are made from; a
// test compares it with what a script really sees, so it cannot drift.
type APIEntry struct {
	Path string // "ui.status", "command", "api"
	Decl string // the TypeScript declaration after "function name" (or ": type" for a constant)
	Perm string // the permission it needs ("" = none)
	Doc  string
}

// API is the radgix.* API of APIVersion 2 (net, auth, secrets and kernel came with 2).
var API = []APIEntry{
	{"api", ": number", "", "この Radgin の API の版"},
	{"log", "(...args: any[]): void", "", "拡張機能のログに書く（console.log も同じ）"},
	{"after", "(ms: number, callback: () => void): void", "", "ms ミリ秒後に callback を 1 回呼ぶ（1 秒〜1 時間。待っているのは 20 個まで）"},
	{"command", "(id: string, title: string, run: () => void): void", "", "コマンドパレットに「拡張機能名: title」を出す"},
	{"on", `(event: "start" | "open" | "save", handler: (e: { path?: string }) => void): void`, "", "イベントを受け取る。start: 読み込み後、open: ファイルを開いたとき、save: 保存したとき"},
	{"ui.status", "(text: string, tooltip?: string): void", "ui", "ステータスバーに文字を出す（60 文字まで）"},
	{"ui.notify", "(text: string): void", "ui", "下の行にメッセージを出す"},
	{"ui.panel", "(options: PanelOptions): void", "ui", "サイドバーの「拡張機能」に、パネルを出す（tab: true なら、左端に専用のタブを持つ）"},
	{"ui.refresh", "(): void", "ui", "パネルの render を、もう一度呼ぶ"},
	{"editor.path", "(): string", "editor.read", "開いているファイルのパス（無題なら空）"},
	{"editor.getText", "(): string", "editor.read", "開いているファイルの内容"},
	{"editor.getSelection", "(): string", "editor.read", "選択している文字"},
	{"editor.replaceSelection", "(text: string): void", "editor.write", "選択範囲を置き換える（元に戻す操作 1 回分）"},
	{"editor.setText", "(text: string): void", "editor.write", "内容をまるごと置き換える（元に戻す操作 1 回分）"},
	{"fs.read", "(relativePath: string): string", "fs.read", "開いているフォルダーの中のファイルを文字列で読む（2 MB まで。外は読めない）"},
	{"net.fetch", "(options: FetchOptions, callback: (error: string | null, response: FetchResponse | null) => void): void", "net", "HTTP で送る（https で extension.json の hosts の相手だけ。http は 127.0.0.1 だけ）。応答は 4 MB まで、同時に 8 件まで"},
	{"auth.oauth", "(options: OAuthOptions, callback: (error: string | null, tokens: any) => void): void", "auth", "ブラウザーでサインインして（OAuth 2.0、PKCE、127.0.0.1 で受け取る）、tokenUrl でもらった鍵を返す。5 分で打ち切り"},
	{"secrets.get", "(key: string): string | null", "secrets", "保存した値（なければ null）。この Windows ユーザーだけが読める形（DPAPI）で保存してある"},
	{"secrets.set", "(key: string, value: string): void", "secrets", "値を暗号化して保存する（64 KB まで）"},
	{"secrets.delete", "(key: string): void", "secrets", "保存した値を消す"},
	{"kernel.provide", "(options: KernelOptions): void", "kernel", "ノートブックのカーネルの候補に足す。選ばれると connect が呼ばれ、Jupyter サーバーの URL と送るヘッダーを返す"},
}

// DTS makes radgix.d.ts: the types of the API for editors that understand
// TypeScript declarations (VS Code, Radgin's own checks of a .js file).
func DTS() string {
	var b strings.Builder
	b.WriteString("// Radgix API " + fmt.Sprint(APIVersion) + "（Radgin が作ったファイルです。書き換えても、更新で戻ります）\n\n")
	b.WriteString(dtsTypes)
	b.WriteString("\ndeclare namespace radgix {\n")
	groups := map[string][]APIEntry{}
	var order []string
	for _, e := range API {
		g := ""
		if i := strings.IndexByte(e.Path, '.'); i >= 0 {
			g = e.Path[:i]
		}
		if _, ok := groups[g]; !ok {
			order = append(order, g)
		}
		groups[g] = append(groups[g], e)
	}
	sort.SliceStable(order, func(i, j int) bool { return order[i] == "" && order[j] != "" })
	write := func(indent string, e APIEntry) {
		name := e.Path[strings.LastIndexByte(e.Path, '.')+1:]
		doc := e.Doc
		if e.Perm != "" {
			doc += "（権限: " + e.Perm + "）"
		}
		b.WriteString(indent + "/** " + doc + " */\n")
		if strings.HasPrefix(e.Decl, ":") {
			b.WriteString(indent + "const " + name + e.Decl + ";\n")
		} else {
			b.WriteString(indent + "function " + name + e.Decl + ";\n")
		}
	}
	for _, g := range order {
		if g == "" {
			for _, e := range groups[g] {
				write("  ", e)
			}
			continue
		}
		b.WriteString("  namespace " + g + " {\n")
		for _, e := range groups[g] {
			write("    ", e)
		}
		b.WriteString("  }\n")
	}
	b.WriteString("}\n")
	return b.String()
}

const dtsTypes = `/** パネルの部品。render が返すのは、この形のデータだけです。 */
interface PanelNode {
  type: "heading" | "text" | "button" | "input" | "list" | "table" | "row" | "column" | "separator";
  text?: string;          // heading, text, button
  dim?: boolean;          // text: 薄い色
  id?: string;            // button, input, list（イベントの名前。必須）
  value?: string;         // input の初めの文字
  placeholder?: string;   // input
  items?: string[];       // list
  header?: string[];      // table
  rows?: (string | number | boolean)[][]; // table
  children?: PanelNode[]; // row, column
}

interface FetchOptions {
  url: string;
  method?: string;                  // 既定は GET
  headers?: Record<string, string>;
  body?: string;
  timeoutMs?: number;               // 既定 30 秒（1〜120 秒）
}

interface FetchResponse {
  status: number;
  headers: Record<string, string>;  // 名前は小文字
  body: string;
}

interface OAuthOptions {
  authUrl: string;                  // 例: https://accounts.google.com/o/oauth2/v2/auth
  tokenUrl: string;                 // 例: https://oauth2.googleapis.com/token（hosts に入れる）
  clientId: string;
  clientSecret?: string;
  scopes: string[];
  params?: Record<string, string>;  // 例: { access_type: "offline", prompt: "consent" }
}

interface KernelOptions {
  id: string;
  label: string;                    // カーネルの一覧に出る名前
  detail?: string;
  /** サーバーを用意して done(null, {url, headers}) を呼ぶ（失敗なら done("理由")）。待たせてよい */
  connect: (done: (error: string | null, server?: { url: string; headers?: Record<string, string> }) => void) => void;
}

interface PanelOptions {
  title?: string;
  /** true: 左端のアクティビティバーに、この拡張機能専用のタブを出す（パネルはそこに出る） */
  tab?: boolean;
  /** タブのアイコン: "cloud" | "play" | "bug" | "search" | "files" | "git" | "outline" | "gear" | "terminal"。ないときは title の最初の 1 文字 */
  icon?: string;
  /** 見た目を返す。変化があったとき（イベントのあと、ui.refresh()）だけ呼ばれる */
  render: () => PanelNode;
  /** button を押した: (id, "")、list の行を選んだ: (id, "行の番号")、input で Enter: (id, 入力した文字) */
  onEvent?: (id: string, value: string) => void;
}
`

// Template files for "a new extension".
const (
	templateMain = `// %s — Radgix の拡張機能
// API の一覧: radgix.d.ts（VS Code などで、補完と型の確認ができます）

radgix.command("hello", "あいさつ", function () {
  radgix.ui.notify("こんにちは！");
});

let saves = 0;
radgix.on("save", function (e) {
  saves++;
  radgix.ui.status("保存 " + saves + " 回");
});

radgix.ui.panel({
  title: "%s",
  render: function () {
    return {
      type: "column",
      children: [
        { type: "text", text: "保存した回数: " + saves },
        { type: "button", id: "hello", text: "あいさつ" },
      ],
    };
  },
  onEvent: function (id) {
    if (id === "hello") radgix.ui.notify("こんにちは！");
  },
});
`
	templateJSConfig = `{
  "compilerOptions": { "checkJs": true, "target": "ES2020", "noEmit": true },
  "include": ["*.js", "radgix.d.ts"]
}
`
)

// ScaffoldFiles returns the files of a new extension (name -> content).
func ScaffoldFiles(id, name string) map[string]string {
	m := Manifest{ID: id, Name: name, Version: "0.1.0", API: APIVersion, Main: "main.js",
		Description: "新しい拡張機能", Permissions: []string{"ui"}}
	return map[string]string{
		"extension.json": mustJSON(m),
		"main.js":        fmt.Sprintf(templateMain, name, name),
		"radgix.d.ts":    DTS(),
		"jsconfig.json":  templateJSConfig,
	}
}
