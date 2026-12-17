package core

import (
	"encoding/json"
	"io/fs"
	"os"
	"path/filepath"
	"sync"
)

// Snippet uses CodeMirror snippet syntax: ${name} for fields, ${} for the final cursor.
type Snippet struct {
	Prefix      string `json:"prefix"`
	Description string `json:"description"`
	Body        string `json:"body"`
	// Lang limits it to languages: "java", or several as "javascript,typescript"
	// (ids: core.SnippetLangs); empty for every language
	Lang string `json:"lang,omitempty"`
	// Scope limits it to a place in the file: "file" (outside classes and
	// functions), "class" (among a class's members) or "block" (in a function);
	// empty for anywhere
	Scope string `json:"scope,omitempty"`
}

type Settings struct {
	Compiler     string    `json:"compiler"`
	Flags        string    `json:"flags"`
	DebugFlags   string    `json:"debugFlags"`
	GDB          string    `json:"gdb"`
	TimeLimitMs  int       `json:"timeLimitMs"`
	FontSize     int       `json:"fontSize"`
	TermFontSize int       `json:"termFontSize"` // the terminal's text; 0 = 13
	CodeFont     string    `json:"codeFont"`     // family name; empty = built-in default list
	UIFont       string    `json:"uiFont"`
	UsePCH       bool      `json:"usePCH"`
	Template     string    `json:"template"`
	Snippets     []Snippet `json:"snippets"`
	// AtCoderSession is the REVEL_SESSION cookie copied from a logged-in
	// browser; it lets running contests be fetched.
	AtCoderSession string `json:"atcoderSession,omitempty"`
	// UseClangd turns on clangd completion and live errors; Clangd is its
	// path ("" = find it).
	UseClangd bool   `json:"useClangd,omitempty"`
	Clangd    string `json:"clangd,omitempty"`
	// NoLiveCheck turns off the problems shown while typing (g++ -fsyntax-only
	// for C++; the installed checkers of lint.go and package sense for the
	// other languages).
	NoLiveCheck bool `json:"noLiveCheck,omitempty"`
	// Radgix turns on user extensions (package radgix) at the next start. Off:
	// none of it is started and the extensions folder is not touched.
	Radgix bool `json:"radgix,omitempty"`
	// Language is the language of the screen: a code of package i18n ("ja",
	// "en", or a file in the lang folder). Empty follows the system's.
	Language string `json:"language,omitempty"`
	// LintTools adds to the table of external checkers (lint.go); entries
	// for an extension replace the built-in ones.
	LintTools []LintTool `json:"lintTools,omitempty"`
	// LSPOn names the languages (LSPLangs) whose built-in language servers
	// may run; LSPServers adds servers or replaces them by extension
	// (lsp_servers.go). Off by default: a server is a big process.
	LSPOn      []string    `json:"lspOn,omitempty"`
	LSPServers []LSPServer `json:"lspServers,omitempty"`
	// DotnetConfig is the Configuration (Debug, Release ...) a C# project's
	// conditions are read under; "" = the one built last, else Debug.
	DotnetConfig string `json:"dotnetConfig,omitempty"`
	// NoDiscord turns off showing the open file in Discord (Rich Presence).
	NoDiscord bool `json:"noDiscord,omitempty"`
	// NoGPU hides the GPU (nvidia-smi) in the status bar.
	NoGPU bool `json:"noGPU,omitempty"`
	// NoNotify turns off the notification when a long command or cell ends.
	NoNotify bool `json:"noNotify,omitempty"`
	// ExpandACL puts the AtCoder Library headers into the code copied for
	// submission (for judges without the library).
	ExpandACL bool `json:"expandACL,omitempty"`
	// NoUpdateCheck: do not look for a new version at start (installed copies).
	NoUpdateCheck bool `json:"noUpdateCheck,omitempty"`
	// osu! mode (a hidden easter egg): unlocked from the command palette;
	// OsuSound is a WAV played on each key.
	OsuUnlocked bool   `json:"osuUnlocked,omitempty"`
	OsuMode     bool   `json:"osuMode,omitempty"`
	OsuSound    string `json:"osuSound,omitempty"`
	OsuSoundDel string `json:"osuSoundDel,omitempty"` // for Backspace / Delete; empty: OsuSound
	// NoMinimap hides the minimap at the editor's right.
	NoMinimap bool `json:"noMinimap,omitempty"`
	// NoAutoImport stops a confirmed completion from adding its import (#include, import, using, use ...).
	NoAutoImport bool `json:"noAutoImport,omitempty"`
	// WordWrap draws long lines on several rows, at the window's edge.
	WordWrap bool `json:"wordWrap,omitempty"`
	// NoLiveMarkdown shows Markdown as source on every line (off: the lines
	// without the caret are drawn formatted).
	NoLiveMarkdown bool `json:"noLiveMarkdown,omitempty"`
	// AutoSave writes a changed file that has a name 0.1 s after the last
	// change (VS Code's "afterDelay").
	AutoSave bool `json:"autoSave,omitempty"`
	// FormatOnSave formats a file with its language's formatter when it is saved
	// by hand (Ctrl+S); the auto save leaves the text alone.
	FormatOnSave bool `json:"formatOnSave,omitempty"`
	// NoSticky turns off the pinned block headers at the top of the editor.
	NoSticky bool `json:"noSticky,omitempty"`
	// NoBracketColors, NoIndentGuides and NoRefLens turn off the coloured
	// bracket pairs, the vertical indent lines and the reference counts
	// shown after definitions.
	NoBracketColors bool `json:"noBracketColors,omitempty"`
	NoIndentGuides  bool `json:"noIndentGuides,omitempty"`
	NoRefLens       bool `json:"noRefLens,omitempty"`
	// SmoothFrames draws as often as the display refreshes (off: at most 60
	// frames a second, which halves the GPU's work on a 120–144 Hz display).
	SmoothFrames bool `json:"smoothFrames,omitempty"`
}

const defaultTemplate = `#include <bits/stdc++.h>
using namespace std;
using ll = long long;

int main() {
    ios::sync_with_stdio(false);
    cin.tie(nullptr);
    $0
    return 0;
}
`

func defaultSettings() Settings {
	return Settings{
		Compiler:     "g++",
		Flags:        "-std=gnu++23 -O2 -Wall -Wextra -static -Wl,--stack,268435456",
		DebugFlags:   "-std=gnu++23 -g -O0 -Wall -static -Wl,--stack,268435456",
		GDB:          "gdb",
		TimeLimitMs:  2000,
		FontSize:     15,
		TermFontSize: 13,
		UsePCH:       true,
		Template:     defaultTemplate,
		Snippets: []Snippet{
			{"rep", "for i in [0, n)", "for (int ${i} = 0; ${i} < ${n}; ${i}++) {\n\t${}\n}", "cpp", ""},
			{"rrep", "for i in (n, 0]", "for (int ${i} = ${n} - 1; ${i} >= 0; ${i}--) {\n\t${}\n}", "cpp", ""},
			{"all", "v.begin(), v.end()", "${v}.begin(), ${v}.end()", "cpp", ""},
			{"vin", "read vector", "vector<${ll}> ${a}(${n});\nfor (auto &x : ${a}) cin >> x;\n${}", "cpp", ""},
			{"yn", "Yes / No", "cout << (${cond} ? \"Yes\" : \"No\") << '\\n';", "cpp", ""},
			{"chmin", "chmin/chmax", "template <class T> bool chmin(T &a, const T &b) { return b < a ? (a = b, true) : false; }\ntemplate <class T> bool chmax(T &a, const T &b) { return a < b ? (a = b, true) : false; }\n", "cpp", ""},
			{"dfs", "recursive lambda", "auto ${dfs} = [&](auto self, int v, int p) -> void {\n\tfor (int to : ${g}[v]) {\n\t\tif (to == p) continue;\n\t\tself(self, to, v);\n\t}\n\t${}\n};", "cpp", ""},
			{"uf", "Union-Find", "struct UnionFind {\n\tvector<int> p;\n\tUnionFind(int n) : p(n, -1) {}\n\tint find(int x) { return p[x] < 0 ? x : p[x] = find(p[x]); }\n\tbool unite(int a, int b) {\n\t\ta = find(a), b = find(b);\n\t\tif (a == b) return false;\n\t\tif (p[a] > p[b]) swap(a, b);\n\t\tp[a] += p[b], p[b] = a;\n\t\treturn true;\n\t}\n\tbool same(int a, int b) { return find(a) == find(b); }\n\tint size(int x) { return -p[find(x)]; }\n};\n", "cpp", ""},
			{"graph", "read undirected graph", "vector<vector<int>> ${g}(${n});\nfor (int i = 0; i < ${m}; i++) {\n\tint a, b;\n\tcin >> a >> b;\n\ta--, b--;\n\t${g}[a].push_back(b);\n\t${g}[b].push_back(a);\n}\n${}", "cpp", ""},
			{"modpow", "a^b mod m", "long long modpow(long long a, long long b, long long m) {\n\tlong long r = 1;\n\ta %= m;\n\twhile (b) {\n\t\tif (b & 1) r = r * a % m;\n\t\ta = a * a % m;\n\t\tb >>= 1;\n\t}\n\treturn r;\n}\n", "cpp", ""},
		},
	}
}

var migrateOnce sync.Once

// ConfigDir is %APPDATA%\radgin. The first call moves the folder of the
// app's old name (cpeditor) there, so settings and saved problems carry over.
func ConfigDir() string {
	base, err := os.UserConfigDir()
	if err != nil {
		base = os.TempDir()
	}
	d := filepath.Join(base, "radgin")
	migrateOnce.Do(func() {
		// earlier names of the app, newest data first
		for _, old := range []string{"cpeditor", "radgeine"} {
			if migrateDir(filepath.Join(base, old), d) {
				break
			}
		}
	})
	os.MkdirAll(d, 0o755)
	return d
}

// migrateDir moves old to dst when only old exists, copying if a rename fails
// (for example while the old app still has a file open). It reports whether
// dst now holds the old data or already existed.
func migrateDir(old, dst string) bool {
	if _, err := os.Stat(dst); err == nil {
		return true
	}
	if fi, err := os.Stat(old); err != nil || !fi.IsDir() {
		return false
	}
	if os.Rename(old, dst) == nil {
		return true
	}
	filepath.WalkDir(old, func(p string, e fs.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		rel, _ := filepath.Rel(old, p)
		to := filepath.Join(dst, rel)
		if e.IsDir() {
			return os.MkdirAll(to, 0o755)
		}
		if b, err := os.ReadFile(p); err == nil {
			os.WriteFile(to, b, 0o644)
		}
		return nil
	})
	return true
}

func loadSettings() Settings {
	s := defaultSettings()
	b, err := os.ReadFile(filepath.Join(ConfigDir(), "settings.json"))
	if err == nil {
		json.Unmarshal(b, &s)
	}
	tagOldSnippets(s.Snippets)
	if s.TimeLimitMs <= 0 {
		s.TimeLimitMs = 2000
	}
	if s.FontSize <= 0 {
		s.FontSize = 15
	}
	if s.TermFontSize <= 0 {
		s.TermFontSize = 13
	}
	return s
}

func (a *Engine) GetSettings() Settings { return a.cfg() }

func (a *Engine) DefaultSettings() Settings { return defaultSettings() }

func (a *Engine) SaveSettings(s Settings) error {
	a.mu.Lock()
	a.settings = s
	a.mu.Unlock()
	b, err := json.MarshalIndent(s, "", "  ")
	if err != nil {
		return err
	}
	if err := os.WriteFile(filepath.Join(ConfigDir(), "settings.json"), b, 0o644); err != nil {
		return err
	}
	resetLintTools() // look for the checkers again
	go a.WarmPCH()
	return nil
}

// UseSettings swaps the settings in memory only (nothing is saved).
func (a *Engine) UseSettings(s Settings) {
	a.mu.Lock()
	a.settings = s
	a.mu.Unlock()
}

// tagOldSnippets: settings saved before snippets had languages hold the
// default C++ snippets without one; give them back "cpp" so that "rep" or
// "all" are not offered in a Java or Python file. A snippet the user wrote
// or changed is left as it is.
func tagOldSnippets(ss []Snippet) {
	def := map[string]string{}
	for _, d := range defaultSettings().Snippets {
		def[d.Prefix+"\x00"+d.Body] = d.Lang
	}
	for i := range ss {
		if ss[i].Lang == "" {
			if l, ok := def[ss[i].Prefix+"\x00"+ss[i].Body]; ok {
				ss[i].Lang = l
			}
		}
	}
}
