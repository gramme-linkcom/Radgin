package main

import (
	"bytes"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"radgin/dap"
	"sort"
	"strings"
)

// ---------------------------------------------------------------- projects
//
// A folder with a .csproj (dotnet), a pom.xml (Maven) or a build.gradle
// (Gradle) is a project: Ctrl+F5 and "プロジェクトをビルド" run the tool of
// the nearest one above the active file instead of compiling that file
// alone. Nothing here keeps state; the markers are looked for when a run is
// asked for.

type projKind int

const (
	projDotnet projKind = iota + 1
	projMaven
	projGradle
	projVcx // a Visual Studio C++ project (MSBuild)
)

type project struct {
	kind projKind
	dir  string // the folder with the build file
	file string // the build file: .csproj, pom.xml or build.gradle(.kts)
}

func (k projKind) String() string {
	switch k {
	case projDotnet:
		return ".NET"
	case projMaven:
		return "Maven"
	case projGradle:
		return "Gradle"
	case projVcx:
		return "MSBuild"
	}
	return ""
}

// findProject looks for the build file of the project that holds path: the
// nearest folder above it with one. The home folder and drive roots do not
// count, so a stray pom.xml there does not take over every file below.
func findProject(path string) (project, bool) {
	home, _ := os.UserHomeDir()
	dir := filepath.Dir(path)
	for i := 0; i < 16; i++ {
		if p, ok := projectIn(dir); ok {
			return p, true
		}
		up := filepath.Dir(dir)
		if up == dir || (home != "" && strings.EqualFold(up, home)) {
			break
		}
		dir = up
	}
	return project{}, false
}

// projectIn tells whether dir itself holds a build file.
func projectIn(dir string) (project, bool) {
	home, _ := os.UserHomeDir()
	if home != "" && strings.EqualFold(filepath.Clean(dir), filepath.Clean(home)) {
		return project{}, false
	}
	if dir == filepath.VolumeName(dir)+string(filepath.Separator) {
		return project{}, false
	}
	es, err := os.ReadDir(dir)
	if err != nil {
		return project{}, false
	}
	var csproj, vcx string
	has := map[string]bool{}
	for _, e := range es {
		if e.IsDir() {
			continue
		}
		n := e.Name()
		has[strings.ToLower(n)] = true
		if csproj == "" && strings.HasSuffix(strings.ToLower(n), ".csproj") {
			csproj = n
		}
		if vcx == "" && strings.HasSuffix(strings.ToLower(n), ".vcxproj") {
			vcx = n
		}
	}
	switch {
	case csproj != "":
		return project{projDotnet, dir, filepath.Join(dir, csproj)}, true
	case vcx != "":
		return project{projVcx, dir, filepath.Join(dir, vcx)}, true
	case has["pom.xml"]:
		return project{projMaven, dir, filepath.Join(dir, "pom.xml")}, true
	case has["build.gradle"]:
		return project{projGradle, dir, filepath.Join(dir, "build.gradle")}, true
	case has["build.gradle.kts"]:
		return project{projGradle, dir, filepath.Join(dir, "build.gradle.kts")}, true
	}
	return project{}, false
}

// takesPart tells whether the project of this kind is what a run of path
// should use: a .cs file runs with dotnet, a .java file with Maven or
// Gradle, and the build files themselves with their own tool. Anything else
// (a Python file in the same folder) is not the project's business.
func (p project) takesPart(path string) bool {
	base := strings.ToLower(filepath.Base(path))
	switch strings.ToLower(filepath.Ext(path)) {
	case ".cs", ".csproj", ".props", ".targets":
		return p.kind == projDotnet
	case ".java":
		return p.kind == projMaven || p.kind == projGradle
	case ".c", ".cpp", ".cc", ".cxx", ".h", ".hpp", ".hh", ".vcxproj":
		return p.kind == projVcx
	}
	switch base {
	case "pom.xml":
		return p.kind == projMaven
	case "build.gradle", "build.gradle.kts", "settings.gradle", "settings.gradle.kts":
		return p.kind == projGradle
	}
	return false
}

// shell is how a command line is written for the terminal in use.
type shell struct {
	q    func(string) string // quote one argument
	call string              // prefix that runs a program given by path
}

func shellFor(cmd bool) shell {
	if cmd {
		return shell{cmdQuote, ""}
	}
	return shell{psQuote, "& "}
}

// runCommand is the command line that builds and runs the project. file is
// the active file: Maven needs its class when it has the main method.
func (p project) runCommand(file string, sh shell) (string, error) {
	switch p.kind {
	case projDotnet:
		return "dotnet run --project " + sh.q(p.file), nil
	case projMaven:
		cls, err := javaMain(p.dir, file)
		if err != nil {
			return "", err
		}
		// -Dname.with.dots is split at the dot by PowerShell unless it is quoted
		return sh.tool(p.dir, "mvnw.cmd", "mvn") + " -q -f " + sh.q(p.file) + " compile exec:java " + sh.q("-Dexec.mainClass="+cls), nil
	case projGradle:
		return sh.tool(p.dir, "gradlew.bat", "gradle") + " -p " + sh.q(p.dir) + " --console=plain -q run", nil
	case projVcx:
		return vcxRunCommand(p.file, "x64", sh), nil
	}
	return "", errors.New(tr("プロジェクトの種類がわかりません"))
}

// buildCommand is the command line that builds the project without running it.
func (p project) buildCommand(sh shell) string {
	switch p.kind {
	case projDotnet:
		return "dotnet build " + sh.q(p.file)
	case projMaven:
		return sh.tool(p.dir, "mvnw.cmd", "mvn") + " -f " + sh.q(p.file) + " package"
	case projGradle:
		return sh.tool(p.dir, "gradlew.bat", "gradle") + " -p " + sh.q(p.dir) + " build"
	case projVcx:
		return sh.msbuild(p.file, "-v:m", "-p:Configuration=Debug", "-p:Platform=x64")
	}
	return ""
}

// tool is the program that runs Maven or Gradle: the wrapper in the project
// folder when it has one (it is what the project asks for), else the
// installed command.
func (sh shell) tool(dir, wrapper, name string) string {
	w := filepath.Join(dir, wrapper)
	if _, err := os.Stat(w); err == nil {
		return sh.call + sh.q(w)
	}
	return name
}

// javaMain is the class Maven should start: the active file's when it has
// a main method, else the first file under src/main/java that has one.
func javaMain(root, file string) (string, error) {
	if strings.EqualFold(filepath.Ext(file), ".java") && hasMain(file) {
		return dap.JavaClass(file), nil
	}
	var found []string
	filepath.WalkDir(filepath.Join(root, "src", "main", "java"), func(path string, d fs.DirEntry, err error) error {
		if err != nil || len(found) >= 8 {
			return fs.SkipAll
		}
		if !d.IsDir() && strings.EqualFold(filepath.Ext(path), ".java") && hasMain(path) {
			found = append(found, path)
		}
		return nil
	})
	if len(found) == 0 {
		return "", errors.New(tr("main メソッドのある Java ファイルが src/main/java に見つかりません"))
	}
	sort.Strings(found)
	return dap.JavaClass(found[0]), nil
}

var mainSig = []byte("static void main")

func hasMain(path string) bool {
	b, err := os.ReadFile(path)
	return err == nil && bytes.Contains(b, mainSig)
}
