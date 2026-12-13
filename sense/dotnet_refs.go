package sense

import (
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
)

// ---------------------------------------------------------------- where a reference's DLL is
//
// A reference is a path (HintPath), a wildcard, a NuGet package in the user's
// package folder, a bare name found beside the project or in the .NET
// Framework's folders, or a "#r" line of a script.

var tfmOrder = []string{"net9.0", "net8.0", "net7.0", "net6.0", "net5.0", "netcoreapp3.1", "netstandard2.1", "netstandard2.0", "net48", "net472", "net471", "net47", "net462", "net461", "net46", "net45"}

// packageDLLs: the DLLs of a NuGet package in the user's package folder.
func packageDLLs(id, version, tfm string) []string {
	root := os.Getenv("NUGET_PACKAGES")
	if root == "" {
		h, err := os.UserHomeDir()
		if err != nil {
			return nil
		}
		root = filepath.Join(h, ".nuget", "packages")
	}
	pd := filepath.Join(root, strings.ToLower(id))
	vd := filepath.Join(pd, version)
	if version == "" || !dirExists(vd) || strings.ContainsAny(version, "[(,*") {
		es, err := os.ReadDir(pd)
		if err != nil {
			return nil
		}
		var vs []string
		for _, e := range es {
			if e.IsDir() {
				vs = append(vs, e.Name())
			}
		}
		if len(vs) == 0 {
			return nil
		}
		sort.Sort(sort.Reverse(sort.StringSlice(vs)))
		vd = filepath.Join(pd, vs[0])
	}
	lib := filepath.Join(vd, "lib")
	es, err := os.ReadDir(lib)
	if err != nil {
		return nil
	}
	have := map[string]bool{}
	for _, e := range es {
		if e.IsDir() {
			have[strings.ToLower(e.Name())] = true
		}
	}
	pick := ""
	if tfm != "" && have[strings.ToLower(tfm)] {
		pick = strings.ToLower(tfm)
	}
	for _, t := range tfmOrder {
		if pick == "" && have[t] {
			pick = t
		}
	}
	if pick == "" {
		for k := range have {
			if pick == "" || k < pick {
				pick = k
			}
		}
	}
	if pick == "" {
		return nil
	}
	hits, _ := filepath.Glob(filepath.Join(lib, pick, "*.dll"))
	sort.Strings(hits)
	return hits
}

// findAssembly looks for the assembly a <Reference Include="Name"> means,
// when the project says no path: next to the project (and in the folders
// people keep libraries in), in its build output, in the .NET Framework's
// reference assemblies and the GAC. "Name, Version=1.0.0.0" is just "Name".
func findAssembly(name, projDir, tfm string) []string {
	if i := strings.IndexByte(name, ','); i >= 0 {
		name = name[:i]
	}
	name = strings.TrimSpace(name)
	if name == "" || strings.ContainsAny(name, "\\/:*?\"<>|") {
		return nil
	}
	file := name
	if !strings.HasSuffix(strings.ToLower(file), ".dll") {
		file += ".dll"
	}
	var dirs []string
	up := filepath.Dir(projDir)
	for _, base := range []string{projDir, up} {
		for _, sub := range []string{"", "lib", "libs", "Lib", "Libs", "references", "Reference", "dll", "Dlls", "Plugins", "bin", "bin/Debug", "bin/Release"} {
			dirs = append(dirs, filepath.Join(base, filepath.FromSlash(sub)))
		}
	}
	for _, d := range dirs {
		if p := filepath.Join(d, file); fileExists(p) {
			return []string{p}
		}
	}
	// the build output: bin/<config>/<tfm>/
	if hit := walkFor(filepath.Join(projDir, "bin"), file, 3); hit != "" {
		return []string{hit}
	}
	win := os.Getenv("SystemRoot")
	if win == "" {
		win = `C:\Windows`
	}
	pf86 := os.Getenv("ProgramFiles(x86)")
	if pf86 == "" {
		pf86 = `C:\Program Files (x86)`
	}
	var cands []string
	if v := frameworkVersion(tfm); v != "" { // net48 -> v4.8
		cands = append(cands, filepath.Join(pf86, "Reference Assemblies", "Microsoft", "Framework", ".NETFramework", v, file))
	}
	for _, g := range []string{"GAC_MSIL", "GAC_64", "GAC_32"} {
		hits, _ := filepath.Glob(filepath.Join(win, "Microsoft.NET", "assembly", g, name, "*", file))
		sort.Strings(hits)
		if len(hits) > 0 {
			cands = append(cands, hits[len(hits)-1])
		}
	}
	cands = append(cands, filepath.Join(win, "Microsoft.NET", "Framework64", "v4.0.30319", file))
	for _, c := range cands {
		if fileExists(c) {
			return []string{c}
		}
	}
	return nil
}

// frameworkVersion: "net48" is the folder v4.8 of the .NET Framework's reference assemblies.
func frameworkVersion(tfm string) string {
	tfm = strings.ToLower(tfm)
	if !strings.HasPrefix(tfm, "net4") || strings.Contains(tfm, ".") {
		return ""
	}
	d := strings.TrimPrefix(tfm, "net")
	if len(d) < 2 || len(d) > 3 {
		return ""
	}
	v := "v" + string(d[0])
	for _, c := range d[1:] {
		v += "." + string(c)
	}
	return v
}

// walkFor finds a file by name in dir, at most depth folders down.
func walkFor(dir, file string, depth int) string {
	es, err := os.ReadDir(dir)
	if err != nil {
		return ""
	}
	for _, e := range es {
		if !e.IsDir() && strings.EqualFold(e.Name(), file) {
			return filepath.Join(dir, e.Name())
		}
	}
	if depth <= 0 {
		return ""
	}
	for _, e := range es {
		if e.IsDir() {
			if p := walkFor(filepath.Join(dir, e.Name()), file, depth-1); p != "" {
				return p
			}
		}
	}
	return ""
}

var (
	scriptMu   sync.Mutex
	scriptRefs = map[string][]string{} // file -> the DLLs its #r lines name
)

// NoteScript reads the "#r" lines of a C# file (a .csx script, or a file that
// has them): #r "libs/Foo.dll" and #r "nuget: Pkg, 1.2.3". The DLLs they name
// join the project's for this file (UseProject adds them).
func NoteScript(path string, src []rune) {
	if path == "" {
		return
	}
	var found []string
	if len(src) > 0 && bytesHas(src, "#r") {
		dir := filepath.Dir(path)
		n := min(len(src), 16<<10)
		for _, line := range strings.Split(string(src[:n]), "\n") {
			line = strings.TrimSpace(line)
			if !strings.HasPrefix(line, "#r ") && !strings.HasPrefix(line, "#r\t") {
				continue
			}
			arg := strings.TrimSpace(line[2:])
			if i := strings.Index(arg, "//"); i > 0 && strings.Count(arg[:i], "\"")%2 == 0 {
				arg = strings.TrimSpace(arg[:i])
			}
			arg = strings.Trim(arg, "\"")
			switch {
			case arg == "":
			case strings.HasPrefix(strings.ToLower(arg), "nuget:"):
				id, ver, _ := strings.Cut(strings.TrimSpace(arg[len("nuget:"):]), ",")
				found = append(found, packageDLLs(strings.TrimSpace(id), strings.TrimSpace(ver), "")...)
			case strings.ContainsAny(arg, "\\/") || strings.HasSuffix(strings.ToLower(arg), ".dll"):
				for _, p := range []string{resolvePath(arg, dir)} {
					if fileExists(p) {
						found = append(found, p)
					}
				}
			default: // #r "System.Xml": an assembly by its name
				found = append(found, findAssembly(arg, dir, "")...)
			}
			if len(found) >= maxRefs {
				break
			}
		}
	}
	scriptMu.Lock()
	defer scriptMu.Unlock()
	if len(found) == 0 {
		delete(scriptRefs, path)
		return
	}
	if len(scriptRefs) > 32 {
		scriptRefs = map[string][]string{}
	}
	scriptRefs[path] = found
}

func bytesHas(src []rune, s string) bool {
	n := min(len(src), 16<<10)
	for i := 0; i+len(s) <= n; i++ {
		if src[i] == rune(s[0]) && src[i+1] == rune(s[1]) && (i == 0 || src[i-1] == '\n') {
			return true
		}
	}
	return false
}

// withScript adds the DLLs of the file's #r lines to the project's.
func withScript(path string, refs []string, key string) ([]string, string) {
	scriptMu.Lock()
	extra := scriptRefs[path]
	scriptMu.Unlock()
	if len(extra) == 0 {
		return refs, key
	}
	out := append([]string(nil), refs...)
	seen := map[string]bool{}
	for _, r := range refs {
		seen[strings.ToLower(r)] = true
	}
	for _, r := range extra {
		if !seen[strings.ToLower(r)] && len(out) < maxRefs {
			seen[strings.ToLower(r)] = true
			out = append(out, r)
		}
	}
	return out, strings.Join(out, "|")
}
