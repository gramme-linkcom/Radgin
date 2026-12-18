package main

import (
	"encoding/xml"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"radgin/core"
	"regexp"
	"strings"
	"sync"

	"gioui.org/layout"
)

// ---------------------------------------------------------------- Visual Studio solutions
//
// A .sln (or the newer .slnx) lists projects: C# (.csproj) and C++
// (.vcxproj) ones. Opening it opens its folder; "ソリューションをビルド"
// builds them all (dotnet, or MSBuild when there is a C++ project), and the
// startup project chosen for it is what Ctrl+F5 runs from any file of the
// solution, as in Visual Studio. A C++ project is built with the MSBuild of
// the Visual Studio vswhere finds.

type solution struct {
	path      string
	projects  []solProject
	platforms []string // "x64", "Any CPU" ... as the solution names them
}

type solProject struct {
	name string
	file string // absolute
}

var slnProjectLine = regexp.MustCompile(`(?m)^Project\("\{[^}]*\}"\)\s*=\s*"([^"]*)",\s*"([^"]*)"`)
var slnPlatformLine = regexp.MustCompile(`(?m)^\s*[^|=\r\n]+\|([^=\r\n]+?)\s*=`)

func isSolution(path string) bool {
	switch strings.ToLower(filepath.Ext(path)) {
	case ".sln", ".slnx":
		return true
	}
	return false
}

func isProjectFile(path string) bool {
	switch strings.ToLower(filepath.Ext(path)) {
	case ".csproj", ".vcxproj", ".fsproj", ".vbproj":
		return true
	}
	return false
}

// readSolution reads the projects of a .sln or .slnx.
func readSolution(path string) (solution, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return solution{}, err
	}
	s := solution{path: path}
	dir := filepath.Dir(path)
	add := func(name, rel string) {
		rel = filepath.FromSlash(strings.ReplaceAll(rel, `\`, "/"))
		if !isProjectFile(rel) {
			return // a solution folder
		}
		f := rel
		if !filepath.IsAbs(f) {
			f = filepath.Join(dir, rel)
		}
		if name == "" {
			name = strings.TrimSuffix(filepath.Base(f), filepath.Ext(f))
		}
		s.projects = append(s.projects, solProject{name, filepath.Clean(f)})
	}
	if strings.EqualFold(filepath.Ext(path), ".slnx") {
		var x struct {
			Projects []struct {
				Path string `xml:"Path,attr"`
			} `xml:"Project"`
			Folders []struct {
				Projects []struct {
					Path string `xml:"Path,attr"`
				} `xml:"Project"`
			} `xml:"Folder"`
			Configs struct {
				Platforms []struct {
					Name string `xml:"Name,attr"`
				} `xml:"Platform"`
			} `xml:"Configurations"`
		}
		if err := xml.Unmarshal(b, &x); err != nil {
			return solution{}, errors.New(trf("%s を読めませんでした: %v", filepath.Base(path), err))
		}
		for _, p := range x.Projects {
			add("", p.Path)
		}
		for _, f := range x.Folders {
			for _, p := range f.Projects {
				add("", p.Path)
			}
		}
		for _, p := range x.Configs.Platforms {
			s.platforms = append(s.platforms, p.Name)
		}
		return s, nil
	}
	text := string(b)
	for _, m := range slnProjectLine.FindAllStringSubmatch(text, -1) {
		add(m[1], m[2])
	}
	if i := strings.Index(text, "SolutionConfigurationPlatforms"); i >= 0 {
		sec := text[i:]
		if j := strings.Index(sec, "EndGlobalSection"); j >= 0 {
			sec = sec[:j]
		}
		seen := map[string]bool{}
		for _, m := range slnPlatformLine.FindAllStringSubmatch(sec, -1) {
			if p := strings.TrimSpace(m[1]); !seen[p] && !strings.Contains(p, "GlobalSection") {
				seen[p] = true
				s.platforms = append(s.platforms, p)
			}
		}
	}
	return s, nil
}

// hasCxx tells whether the solution has a C++ project (MSBuild builds it).
func (s solution) hasCxx() bool {
	for _, p := range s.projects {
		if strings.EqualFold(filepath.Ext(p.file), ".vcxproj") {
			return true
		}
	}
	return false
}

// platform is the one to build: x64 when the solution has it, else the
// first it names.
func (s solution) platform() string {
	for _, p := range s.platforms {
		if strings.EqualFold(p, "x64") {
			return p
		}
	}
	if len(s.platforms) > 0 {
		return s.platforms[0]
	}
	if s.hasCxx() {
		return "x64"
	}
	return "Any CPU"
}

// findSolution: the nearest .sln/.slnx in the folders above path (the home
// folder and drive roots do not count, as for projects).
func findSolution(path string) (string, bool) {
	home, _ := os.UserHomeDir()
	dir := filepath.Dir(path)
	for i := 0; i < 16; i++ {
		if home != "" && strings.EqualFold(filepath.Clean(dir), filepath.Clean(home)) {
			break
		}
		if dir == filepath.VolumeName(dir)+string(filepath.Separator) {
			break
		}
		if es, err := os.ReadDir(dir); err == nil {
			var slnx string
			for _, e := range es {
				if e.IsDir() {
					continue
				}
				switch strings.ToLower(filepath.Ext(e.Name())) {
				case ".sln":
					return filepath.Join(dir, e.Name()), true
				case ".slnx":
					if slnx == "" {
						slnx = filepath.Join(dir, e.Name())
					}
				}
			}
			if slnx != "" {
				return slnx, true
			}
		}
		up := filepath.Dir(dir)
		if up == dir {
			break
		}
		dir = up
	}
	return "", false
}

// projectOf is the project a project file is.
func projectOf(file string) (project, bool) {
	switch strings.ToLower(filepath.Ext(file)) {
	case ".csproj", ".fsproj", ".vbproj":
		return project{projDotnet, filepath.Dir(file), file}, true
	case ".vcxproj":
		return project{projVcx, filepath.Dir(file), file}, true
	}
	return project{}, false
}

// ---- MSBuild

var (
	msbuildOnce sync.Once
	msbuildExe  string
)

// msbuildPath is the MSBuild of the newest Visual Studio (vswhere), else
// "msbuild" on the PATH.
func msbuildPath() string {
	msbuildOnce.Do(func() {
		msbuildExe = "msbuild"
		vw := filepath.Join(os.Getenv("ProgramFiles(x86)"), "Microsoft Visual Studio", "Installer", "vswhere.exe")
		if _, err := os.Stat(vw); err != nil {
			return
		}
		cmd := exec.Command(vw, "-latest", "-products", "*", "-requires", "Microsoft.Component.MSBuild", "-find", `MSBuild\**\Bin\MSBuild.exe`)
		core.HideWindow(cmd)
		out, err := cmd.Output()
		if err != nil {
			return
		}
		for _, l := range strings.Split(string(out), "\n") {
			if l = strings.TrimSpace(l); l != "" && !strings.Contains(strings.ToLower(l), `\arm64\`) && !strings.Contains(strings.ToLower(l), `\amd64\`) {
				msbuildExe = l
				return
			}
		}
	})
	return msbuildExe
}

// msbuild is the command line that runs MSBuild on file with args.
func (sh shell) msbuild(file string, args ...string) string {
	exe := msbuildPath()
	c := sh.q(file) + " -nologo"
	for _, a := range args {
		c += " " + sh.q(a)
	}
	if exe == "msbuild" {
		return "msbuild " + c
	}
	return sh.call + sh.q(exe) + " " + c
}

// vcxRunCommand builds a C++ project and runs what it made (MSBuild tells
// where: -getProperty:TargetPath).
func vcxRunCommand(file, platform string, sh shell) string {
	cfg := []string{"-p:Configuration=Debug", "-p:Platform=" + platform}
	build := sh.msbuild(file, append([]string{"-v:m"}, cfg...)...)
	where := sh.msbuild(file, append(cfg, "-getProperty:TargetPath")...)
	if sh.call == "" { // cmd: "call" keeps for /f from eating the quotes
		return build + ` && for /f "usebackq delims=" %i in (` + "`call " + where + "`" + `) do "%i"`
	}
	return build + "; if ($?) { & (" + where + ") }"
}

// ---- the solution in use

// solutionFor is the solution of the active file (or the one opened last).
func (u *UI) solutionFor(path string) (solution, error) {
	sp := ""
	if path != "" {
		if isSolution(path) {
			sp = path
		} else if p, ok := findSolution(path); ok {
			sp = p
		}
	}
	if sp == "" {
		sp = u.S.Solution
	}
	if sp == "" {
		return solution{}, errors.New(tr("ソリューション（.sln・.slnx）が見つかりません"))
	}
	return readSolution(sp)
}

// startupOf is the startup project chosen for the solution ("" for none).
func (u *UI) startupOf(sln string) string {
	f := u.S.Startup[strings.ToLower(filepath.Clean(sln))]
	if f == "" {
		return ""
	}
	if _, err := os.Stat(f); err != nil {
		return ""
	}
	return f
}

// openSolution: the solution's folder becomes the tree's (when it is not
// inside it already) and its projects are reported.
func (u *UI) openSolution(path string) {
	s, err := readSolution(path)
	if err != nil {
		u.status(err.Error(), msgBad)
		return
	}
	dir := filepath.Dir(path)
	if r := u.gen.root; r == "" || !pathUnder(dir, r) {
		u.setRoot(dir)
	}
	u.S.Solution = path
	u.persist()
	names := make([]string, 0, len(s.projects))
	for _, p := range s.projects {
		names = append(names, p.name)
	}
	msg := trf("ソリューション %s: %d 個のプロジェクト", filepath.Base(path), len(s.projects))
	if len(names) > 0 {
		msg += "（" + strings.Join(names, "、") + "）"
	}
	if st := u.startupOf(path); st != "" {
		msg += " " + trf("スタートアップ: %s", strings.TrimSuffix(filepath.Base(st), filepath.Ext(st)))
	}
	u.status(msg, msgNormal)
}

func pathUnder(p, root string) bool {
	rel, err := filepath.Rel(root, p)
	return err == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator))
}

// buildSolution builds every project of the solution of the active file.
func (u *UI) buildSolution() {
	path := ""
	if t := u.curTab(); t != nil {
		path = t.path
		if t.path != "" {
			u.genSave(false)
		}
	}
	s, err := u.solutionFor(path)
	if err != nil {
		u.status(err.Error(), msgBad)
		return
	}
	sh := shellFor(u.termIsCmd())
	if s.hasCxx() {
		u.runInTerminal(sh.msbuild(s.path, "-v:m", "-m", "-p:Configuration=Debug", "-p:Platform="+s.platform()))
		return
	}
	u.runInTerminal("dotnet build " + sh.q(s.path))
}

// pickStartup chooses the project Ctrl+F5 runs in the solution.
func (u *UI) pickStartup() {
	path := ""
	if t := u.curTab(); t != nil {
		path = t.path
	}
	s, err := u.solutionFor(path)
	if err != nil {
		u.status(err.Error(), msgBad)
		return
	}
	if len(s.projects) == 0 {
		u.status(trf("%s にプロジェクトがありません", filepath.Base(s.path)), msgBad)
		return
	}
	cur := u.startupOf(s.path)
	var items []palItem
	for _, p := range s.projects {
		p := p
		detail := filepath.Base(p.file)
		if strings.EqualFold(p.file, cur) {
			detail = "✓ " + detail
		}
		items = append(items, palItem{label: p.name, detail: detail, run: func(layout.Context) {
			if u.S.Startup == nil {
				u.S.Startup = map[string]string{}
			}
			u.S.Startup[strings.ToLower(filepath.Clean(s.path))] = p.file
			u.S.Solution = s.path
			u.persist()
			u.status(trf("スタートアップ プロジェクト: %s", p.name), msgGood)
		}})
	}
	u.pickFrom(tr("Ctrl+F5 で実行するプロジェクトを選んでください"), items)
}

// solutionRunCommand runs the startup project of the solution path belongs
// to; "" when there is none chosen.
func (u *UI) solutionRunCommand(path string, sh shell) (string, error) {
	sp, ok := findSolution(path)
	if !ok {
		return "", nil
	}
	st := u.startupOf(sp)
	if st == "" {
		return "", nil
	}
	p, ok := projectOf(st)
	if !ok {
		return "", nil
	}
	if p.kind == projVcx {
		s, err := readSolution(sp)
		if err != nil {
			return "", err
		}
		return vcxRunCommand(p.file, s.platform(), sh), nil
	}
	return p.runCommand(path, sh)
}
