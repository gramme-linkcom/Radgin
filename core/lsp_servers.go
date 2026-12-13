package core

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"os"
	"path/filepath"
	"radgin/i18n"
	"slices"
	"strings"
)

// ---------------------------------------------------------------- language servers: which to run
//
// None runs unless turned on: the settings name the languages (LSPOn) whose
// built-in servers may run — the first installed one of each — and user
// entries (LSPServers) add servers, or replace the built-in ones, by
// extension. A server runs in the file's project folder: the nearest one
// above it with a marker file such as go.mod, else the file's own folder.

// LSPServer is a language server: the files it serves and how to run it.
type LSPServer struct {
	Name     string          `json:"name,omitempty"`
	Ext      []string        `json:"ext"`
	Cmd      string          `json:"cmd"` // "" in a user entry: no server for these files
	Args     []string        `json:"args,omitempty"`
	Lang     string          `json:"languageId,omitempty"`
	Root     []string        `json:"root,omitempty"` // marker files of a project folder
	Options  json.RawMessage `json:"initializationOptions,omitempty"`
	Settings json.RawMessage `json:"settings,omitempty"` // answers workspace/configuration

	group string                 // built-in: its language (LSPLangs)
	find  func(a *Engine) string // built-in: where the program is
	clang bool                   // clangd: loose files get the compile flags from the settings
	data  bool                   // jdtls: -data <a workspace folder per project>
	exe   string                 // the program found
}

// LSPLang is a language whose built-in servers can be turned on.
type LSPLang struct{ ID, Name string }

var LSPLangs = []LSPLang{
	{"python", "Python"},
	{"go", "Go"},
	{"rust", "Rust"},
	{"js", "JavaScript / TypeScript"},
	{"cpp", "C / C++"},
	{"java", "Java"},
}

// pyExt and jsExt are lint.go's
var pyRoot = []string{"pyproject.toml", "setup.py", "setup.cfg", "pyrightconfig.json"}

// builtinLSPServers: within a language the first installed one runs.
var builtinLSPServers = []*LSPServer{
	{group: "python", Name: "pyright", Cmd: "pyright-langserver", Args: []string{"--stdio"}, Ext: pyExt, Root: pyRoot},
	{group: "python", Name: "basedpyright", Cmd: "basedpyright-langserver", Args: []string{"--stdio"}, Ext: pyExt, Root: pyRoot},
	{group: "python", Name: "pylsp", Cmd: "pylsp", Ext: pyExt, Root: pyRoot,
		// pycodestyle's style warnings would bury the real ones in contest code
		Settings: json.RawMessage(`{"pylsp":{"plugins":{"pycodestyle":{"enabled":false},"mccabe":{"enabled":false}}}}`)},
	{group: "python", Name: "jedi-language-server", Cmd: "jedi-language-server", Ext: pyExt, Root: pyRoot},
	{group: "go", Name: "gopls", Cmd: "gopls", Ext: []string{"go"}, Root: []string{"go.work", "go.mod"}},
	{group: "rust", Name: "rust-analyzer", Cmd: "rust-analyzer", Ext: []string{"rs"}, Root: []string{"Cargo.toml"}},
	{group: "js", Name: "typescript-language-server", Cmd: "typescript-language-server", Args: []string{"--stdio"},
		Ext: jsExt, Root: []string{"tsconfig.json", "jsconfig.json", "package.json"}},
	{group: "js", Name: "deno lsp", Cmd: "deno", Args: []string{"lsp"}, Ext: jsExt, Root: []string{"deno.json", "deno.jsonc", "package.json"},
		Options:  json.RawMessage(`{"enable":true,"lint":true}`),
		Settings: json.RawMessage(`{"deno":{"enable":true,"lint":true}}`)},
	{group: "cpp", Name: "clangd", Cmd: "clangd", Ext: []string{"c", "h", "cc", "cpp", "cxx", "hh", "hpp", "hxx"},
		Root: []string{"compile_commands.json", "compile_flags.txt", ".clangd"},
		// no background index: it is what makes clangd big
		Args:  []string{"--background-index=false", "--header-insertion=never", "--pch-storage=disk", "-j=1", "--limit-results=80", "--log=error"},
		find:  func(a *Engine) string { return FindClangd(a.cfg().Clangd) },
		clang: true},
	// jdtls needs Java 21 or newer to run
	{group: "java", Name: "jdtls", Cmd: "jdtls", Ext: []string{"java"},
		Root: []string{"pom.xml", "build.gradle", "build.gradle.kts", "settings.gradle", ".project", ".classpath"},
		data: true},
}

func (s *LSPServer) program(a *Engine) string {
	if s.find != nil {
		return s.find(a)
	}
	return lookTool(s.Cmd)
}

// Key tells servers apart: the same key, the same server.
func (s *LSPServer) Key() string {
	b, _ := json.Marshal(s)
	return s.exe + "\x00" + string(b)
}

// LSPFor returns the language server for path (nil when none is turned on
// or installed) and the folder to run it in.
func (a *Engine) LSPFor(path string) (*LSPServer, string) {
	cfg := a.cfg()
	ext := strings.ToLower(strings.TrimPrefix(filepath.Ext(path), "."))
	if ext == "" {
		return nil, ""
	}
	for _, s := range cfg.LSPServers {
		if !slices.ContainsFunc(s.Ext, func(e string) bool { return strings.ToLower(strings.TrimPrefix(e, ".")) == ext }) {
			continue
		}
		if s.Cmd == "" {
			return nil, "" // the built-in one is turned off
		}
		if s.Name == "" {
			s.Name = strings.TrimSuffix(filepath.Base(s.Cmd), filepath.Ext(s.Cmd))
		}
		s.exe = lookTool(s.Cmd) // "" is reported when it starts
		return &s, lspRoot(path, s.Root)
	}
	for _, s := range builtinLSPServers {
		if !slices.Contains(cfg.LSPOn, s.group) || !slices.Contains(s.Ext, ext) {
			continue
		}
		if exe := s.program(a); exe != "" {
			c := *s
			c.exe = exe
			root := lspRoot(path, s.Root)
			if s.data {
				c.Args = append(slices.Clone(s.Args), "-data", jdtlsData(root))
			}
			return &c, root
		}
	}
	return nil, ""
}

// lspRoot is the project folder of path: the nearest folder above it with
// one of the markers, else its own folder. The home folder and drive roots
// do not count, or a server would read everything below them.
func lspRoot(path string, markers []string) string {
	dir := filepath.Dir(path)
	home, _ := os.UserHomeDir()
	for d := dir; ; {
		up := filepath.Dir(d)
		if up == d || home != "" && pathKey(d) == pathKey(home) {
			break
		}
		for _, m := range markers {
			if _, err := os.Stat(filepath.Join(d, m)); err == nil {
				return d
			}
		}
		d = up
	}
	return dir
}

// StartLSP runs s in the folder root; onDiag gets the errors and warnings of
// the open files (from a background goroutine).
func (a *Engine) StartLSP(s *LSPServer, root string, onDiag func(path string, ds []Diagnostic)) (*LSPClient, error) {
	exe := s.exe
	if exe == "" {
		exe = lookTool(s.Cmd)
	}
	if exe == "" {
		return nil, i18n.Errorf("%s が見つかりません（%s）", s.Name, s.Cmd)
	}
	st := lspStart{name: s.Name, exe: exe, args: s.Args, dir: root, root: root, srv: s, onDiag: onDiag}
	if len(s.Options) > 0 {
		st.options = s.Options
	}
	if s.clang {
		st.options = map[string]any{"fallbackFlags": clangdTarget()}
		st.beforeOpen = func(c *LSPClient, path string) {
			if cmd := a.looseClangCmd(path); cmd != nil {
				c.notify("workspace/didChangeConfiguration", map[string]any{"settings": map[string]any{
					"compilationDatabaseChanges": map[string]any{
						path: map[string]any{"workingDirectory": filepath.Dir(path), "compilationCommand": cmd},
					},
				}})
			}
		}
	}
	return startLSP(st)
}

// looseClangCmd is the compile command for a C or C++ file outside any
// project (nil when it has one): C++ gets the -std, -D and -I of the g++
// flags in the settings, as in the contest editor; C is left to its default.
func (a *Engine) looseClangCmd(path string) []string {
	for d := filepath.Dir(path); ; {
		for _, m := range []string{"compile_commands.json", "compile_flags.txt", filepath.Join("build", "compile_commands.json")} {
			if _, err := os.Stat(filepath.Join(d, m)); err == nil {
				return nil
			}
		}
		up := filepath.Dir(d)
		if up == d {
			break
		}
		d = up
	}
	if strings.EqualFold(filepath.Ext(path), ".c") {
		return append(append([]string{"clang"}, clangdTarget()...), path)
	}
	return append(append([]string{"clang++"}, clangdFlags(a.cfg().Flags)...), path)
}

// LSPFound returns, for each built-in language, its first installed server
// ("" when none).
func (a *Engine) LSPFound() map[string]string {
	out := map[string]string{}
	for _, s := range builtinLSPServers {
		if out[s.group] == "" && s.program(a) != "" {
			out[s.group] = s.Name
		} else if _, ok := out[s.group]; !ok {
			out[s.group] = ""
		}
	}
	return out
}

// LSPCandidates names the built-in servers of a language.
func LSPCandidates(group string) []string {
	var out []string
	for _, s := range builtinLSPServers {
		if s.group == group {
			out = append(out, s.Name)
		}
	}
	return out
}

// CheckLSPServers finds mistakes in the user's server entries.
func CheckLSPServers(ss []LSPServer) error {
	for i, s := range ss {
		if len(s.Ext) == 0 {
			return i18n.Errorf("%d 番目に ext（拡張子）がありません", i+1)
		}
	}
	return nil
}

// jdtlsData is jdtls's workspace folder for the project root: one per
// project, in the user's cache folder.
func jdtlsData(root string) string {
	base, err := os.UserCacheDir()
	if err != nil {
		base = os.TempDir()
	}
	h := sha256.Sum256([]byte(pathKey(root)))
	return filepath.Join(base, "radgin", "jdtls", hex.EncodeToString(h[:8]))
}
