package sense

import (
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"
)

// ---------------------------------------------------------------- a project's references
//
// The DLLs a C# project uses are found in its .csproj:
//
//	<Reference Include="X"><HintPath>..\libs\X.dll</HintPath></Reference>
//	<Reference Include="$(GameDir)\BepInEx\interop\*.dll" />
//	<PackageReference Include="Newtonsoft.Json" Version="13.0.3" />
//
// with $(Name) properties of the project, of the Directory.Build.props above
// it and of what it imports, and of the environment. Conditions are not
// evaluated (every reference counts).

const maxRefs = 300

type projCache struct {
	at    time.Time
	proj  string
	mtime int64
	refs  []string
	key   string // refs joined (see SetRefs)
}

var (
	projMu    sync.Mutex
	projByDir = map[string]*projCache{}
)

// UseProject says that the C# analysis is now for the file at path: the DLLs
// of its project supply the types they declare. Called often; the project
// file is read again only when it changed.
func UseProject(path string) {
	if path == "" {
		SetRefs(nil)
		return
	}
	if IsStubPath(path) { // a type written out from the assemblies in use: they stay
		return
	}
	dir := filepath.Dir(path)
	curDir.Store(dir)
	projMu.Lock()
	c := projByDir[dir]
	if c != nil && time.Since(c.at) < 4*time.Second {
		refs, key := c.refs, c.key
		projMu.Unlock()
		refs, key = withScript(path, refs, key)
		setRefs(refs, key)
		return
	}
	projMu.Unlock()
	proj := findProject(dir)
	var mtime int64 // (a script with no project has its own #r DLLs, see withScript)
	if proj != "" {
		if st, err := os.Stat(proj); err == nil {
			mtime = st.ModTime().UnixNano()
		}
	}
	projMu.Lock()
	if c != nil && c.proj == proj && c.mtime == mtime && time.Since(c.at) < time.Minute {
		c.at = time.Now()
		refs, key := c.refs, c.key
		projMu.Unlock()
		refs, key = withScript(path, refs, key)
		setRefs(refs, key)
		return
	}
	projMu.Unlock()
	var refs []string
	if proj != "" {
		refs = projectRefs(proj)
	}
	projMu.Lock()
	if len(projByDir) > 64 {
		projByDir = map[string]*projCache{}
	}
	key := strings.Join(refs, "|")
	projByDir[dir] = &projCache{time.Now(), proj, mtime, refs, key}
	projMu.Unlock()
	refs, key = withScript(path, refs, key)
	setRefs(refs, key)
}

// findProject: the .csproj of the folder dir or of the nearest one above it.
func findProject(dir string) string {
	for i := 0; i < 8; i++ {
		if es, err := os.ReadDir(dir); err == nil {
			for _, e := range es {
				if !e.IsDir() && strings.HasSuffix(strings.ToLower(e.Name()), ".csproj") {
					return filepath.Join(dir, e.Name())
				}
			}
		}
		up := filepath.Dir(dir)
		if up == dir {
			break
		}
		dir = up
	}
	return ""
}

// projectRefs: the assemblies the project at proj refers to.
func projectRefs(proj string) []string {
	m := &msbuild{props: map[string]string{}, project: proj}
	// Directory.Build.props above the project is imported before it
	for d, i := filepath.Dir(proj), 0; i < 8; i++ {
		if p := filepath.Join(d, "Directory.Build.props"); fileExists(p) {
			m.parse(p, 1)
			break
		}
		up := filepath.Dir(d)
		if up == d {
			break
		}
		d = up
	}
	m.parse(proj, 0)
	seen := map[string]bool{}
	var out []string
	add := func(p string) {
		if len(out) < maxRefs && !seen[strings.ToLower(p)] && strings.HasSuffix(strings.ToLower(p), ".dll") && fileExists(p) {
			seen[strings.ToLower(p)] = true
			out = append(out, p)
		}
	}
	for _, r := range m.refs {
		if strings.ContainsAny(r, "*?") {
			hits, _ := filepath.Glob(r)
			sort.Strings(hits)
			for _, h := range hits {
				add(h)
			}
			continue
		}
		add(r)
	}
	for _, p := range m.pkgs {
		for _, dll := range packageDLLs(p[0], p[1], m.tfm) {
			add(dll)
		}
	}
	for _, nm := range m.names {
		for _, dll := range findAssembly(nm, filepath.Dir(proj), m.tfm) {
			add(dll)
		}
	}
	return out
}

func fileExists(p string) bool {
	st, err := os.Stat(p)
	return err == nil && !st.IsDir()
}

func dirExists(p string) bool {
	st, err := os.Stat(p)
	return err == nil && st.IsDir()
}

// ---------------------------------------------------------------- names for completion

// ---------------------------------------------------------------- a reference by name

// ---------------------------------------------------------------- #r in a script
