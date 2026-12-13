package sense

import (
	"encoding/xml"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"time"
)

// ---------------------------------------------------------------- a project file as MSBuild reads it
//
// The part of MSBuild a .csproj needs here: properties ($(Name)), imports,
// Condition="...", <Choose>, and the <Reference> / <PackageReference> items.
// (The conditions themselves are in dotnet_cond.go.)

type msbuild struct {
	props   map[string]string
	refs    []string // paths, or patterns with '*'
	pkgs    [][2]string
	names   []string // <Reference Include="Name"> with no path: found by name
	tfm     string
	project string
}

func (m *msbuild) expand(s, thisDir string) string {
	for i := 0; i < 6 && strings.Contains(s, "$("); i++ {
		var b strings.Builder
		for {
			k := strings.Index(s, "$(")
			if k < 0 {
				break
			}
			e := strings.IndexByte(s[k:], ')')
			if e < 0 {
				break
			}
			name := s[k+2 : k+e]
			b.WriteString(s[:k])
			b.WriteString(m.lookup(name, thisDir))
			s = s[k+e+1:]
		}
		b.WriteString(s)
		s = b.String()
	}
	return s
}

func (m *msbuild) lookup(name, thisDir string) string {
	pd := filepath.Dir(m.project)
	sep := string(filepath.Separator)
	switch strings.ToLower(name) {
	case "msbuildthisfiledirectory":
		return thisDir + sep
	case "msbuildprojectdirectory":
		return pd
	case "projectdir":
		return pd + sep
	case "msbuildprojectname":
		return strings.TrimSuffix(filepath.Base(m.project), filepath.Ext(m.project))
	case "home", "userprofile":
		h, _ := os.UserHomeDir()
		return h
	}
	if v, ok := m.props[name]; ok {
		return v
	}
	if v := os.Getenv(name); v != "" {
		return v
	}
	switch strings.ToLower(name) {
	case "configuration":
		return m.defaultConfig()
	case "platform":
		return "AnyCPU"
	}
	return ""
}

var buildConfig atomic.Value // string: the Configuration the user chose ("" = decide)

// SetConfiguration makes the project's conditions be read as if built in this
// configuration (Debug, Release ...). "" picks the one built last, or Debug.
func SetConfiguration(c string) {
	c = strings.TrimSpace(c)
	if prev, _ := buildConfig.Load().(string); prev == c {
		return
	}
	buildConfig.Store(c)
	projMu.Lock()
	projByDir = map[string]*projCache{}
	projMu.Unlock()
}

// defaultConfig: what $(Configuration) is when the project and the
// environment do not say: the setting, else the newer of bin/Debug and
// bin/Release, else Debug.
func (m *msbuild) defaultConfig() string {
	if c, _ := buildConfig.Load().(string); c != "" {
		return c
	}
	pd := filepath.Dir(m.project)
	best, bt := "Debug", time.Time{}
	for _, c := range []string{"Debug", "Release"} {
		if st, err := os.Stat(filepath.Join(pd, "bin", c)); err == nil && st.IsDir() && st.ModTime().After(bt) {
			best, bt = c, st.ModTime()
		}
	}
	return best
}

func (m *msbuild) parse(path string, depth int) {
	f, err := os.Open(path)
	if err != nil {
		return
	}
	defer f.Close()
	thisDir := filepath.Dir(path)
	dec := xml.NewDecoder(f)
	dec.Strict = false
	var stack []string
	var include, hint, version string
	var chosen []bool // per <Choose>: a <When> was taken
	for {
		tok, err := dec.Token()
		if err != nil {
			return
		}
		switch t := tok.(type) {
		case xml.StartElement:
			name := t.Name.Local
			parent := ""
			if len(stack) > 0 {
				parent = stack[len(stack)-1]
			}
			stack = append(stack, name)
			attr := func(k string) string {
				for _, a := range t.Attr {
					if strings.EqualFold(a.Name.Local, k) {
						return a.Value
					}
				}
				return ""
			}
			skip := false // the element is left out: its Condition is false
			switch name {
			case "Choose":
				chosen = append(chosen, false)
			case "When":
				skip = len(chosen) == 0 || chosen[len(chosen)-1] || !m.cond(attr("Condition"), thisDir)
				if !skip && len(chosen) > 0 {
					chosen[len(chosen)-1] = true
				}
			case "Otherwise":
				skip = len(chosen) > 0 && chosen[len(chosen)-1]
				if !skip && len(chosen) > 0 {
					chosen[len(chosen)-1] = true
				}
			default:
				skip = !m.cond(attr("Condition"), thisDir)
			}
			if skip {
				dec.Skip()
				stack = stack[:len(stack)-1]
				continue
			}
			switch {
			case parent == "PropertyGroup":
				var txt strings.Builder
				for {
					nt, err := dec.Token()
					if err != nil {
						return
					}
					if cd, ok := nt.(xml.CharData); ok {
						txt.Write(cd)
						continue
					}
					if _, ok := nt.(xml.StartElement); ok {
						dec.Skip()
						continue
					}
					break
				}
				stack = stack[:len(stack)-1]
				v := m.expand(strings.TrimSpace(txt.String()), thisDir)
				m.props[name] = v
				if name == "TargetFramework" || name == "TargetFrameworks" && m.tfm == "" {
					m.tfm = strings.SplitN(v, ";", 2)[0]
				}
			case name == "Import":
				if p := m.expand(attr("Project"), thisDir); p != "" && depth < 4 {
					m.parse(resolvePath(p, thisDir), depth+1)
				}
			case name == "Reference":
				include, hint = m.expand(attr("Include"), thisDir), ""
			case name == "PackageReference":
				include, version = m.expand(attr("Include"), thisDir), m.expand(attr("Version"), thisDir)
			case name == "HintPath" && parent == "Reference", name == "Version" && parent == "PackageReference":
				var txt strings.Builder
				for {
					nt, err := dec.Token()
					if err != nil {
						return
					}
					if cd, ok := nt.(xml.CharData); ok {
						txt.Write(cd)
						continue
					}
					break
				}
				stack = stack[:len(stack)-1]
				v := m.expand(strings.TrimSpace(txt.String()), thisDir)
				if name == "HintPath" {
					hint = v
				} else {
					version = v
				}
			}
		case xml.EndElement:
			if len(stack) > 0 {
				stack = stack[:len(stack)-1]
			}
			switch t.Name.Local {
			case "Choose":
				if len(chosen) > 0 {
					chosen = chosen[:len(chosen)-1]
				}
			case "Reference":
				switch {
				case hint != "":
					m.refs = append(m.refs, resolvePath(hint, thisDir))
				case strings.ContainsAny(include, "\\/*") || strings.HasSuffix(strings.ToLower(include), ".dll"):
					m.refs = append(m.refs, resolvePath(include, thisDir))
				case include != "":
					m.names = append(m.names, include)
				}
				include, hint = "", ""
			case "PackageReference":
				if include != "" {
					m.pkgs = append(m.pkgs, [2]string{include, version})
				}
				include, version = "", ""
			}
		}
	}
}

func resolvePath(p, dir string) string {
	p = filepath.FromSlash(strings.ReplaceAll(p, "\\", "/"))
	if !filepath.IsAbs(p) {
		p = filepath.Join(dir, p)
	}
	return filepath.Clean(p)
}
