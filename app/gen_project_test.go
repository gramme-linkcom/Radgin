package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func write(t *testing.T, path, text string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestFindProject(t *testing.T) {
	root := t.TempDir()
	write(t, filepath.Join(root, "app", "App.csproj"), "<Project/>")
	write(t, filepath.Join(root, "app", "src", "Main.cs"), "")
	write(t, filepath.Join(root, "mv", "pom.xml"), "<project/>")
	write(t, filepath.Join(root, "mv", "src", "main", "java", "A.java"), "")
	write(t, filepath.Join(root, "gr", "build.gradle.kts"), "")
	write(t, filepath.Join(root, "gr", "A.java"), "")
	write(t, filepath.Join(root, "none", "x.cs"), "")

	cases := []struct {
		file string
		kind projKind
		ok   bool
	}{
		{"app/src/Main.cs", projDotnet, true},
		{"mv/src/main/java/A.java", projMaven, true},
		{"gr/A.java", projGradle, true},
		{"none/x.cs", 0, false},
	}
	for _, c := range cases {
		p, ok := findProject(filepath.Join(root, filepath.FromSlash(c.file)))
		if ok != c.ok || p.kind != c.kind {
			t.Errorf("%s: kind %v ok %v, want %v %v", c.file, p.kind, ok, c.kind, c.ok)
		}
	}

	// the nearest one wins: a pom.xml inside a .NET folder is the Maven project's
	write(t, filepath.Join(root, "app", "sub", "pom.xml"), "<project/>")
	write(t, filepath.Join(root, "app", "sub", "B.java"), "")
	if p, _ := findProject(filepath.Join(root, "app", "sub", "B.java")); p.kind != projMaven {
		t.Errorf("nearest: %v", p.kind)
	}
}

func TestProjectTakesPart(t *testing.T) {
	dn := project{kind: projDotnet}
	mv := project{kind: projMaven}
	if !dn.takesPart("a/Program.cs") || dn.takesPart("a/App.java") || dn.takesPart("a/x.py") {
		t.Error("dotnet")
	}
	if !mv.takesPart("a/App.java") || !mv.takesPart("a/pom.xml") || mv.takesPart("a/Program.cs") || mv.takesPart("a/x.py") {
		t.Error("maven")
	}
}

func TestProjectCommands(t *testing.T) {
	root := t.TempDir()
	ps, cmd := shellFor(false), shellFor(true)

	dn := project{projDotnet, root, filepath.Join(root, "App.csproj")}
	c, err := dn.runCommand("", ps)
	if err != nil || c != "dotnet run --project '"+dn.file+"'" {
		t.Errorf("dotnet run: %q %v", c, err)
	}
	if got := dn.buildCommand(cmd); got != `dotnet build "`+dn.file+`"` {
		t.Errorf("dotnet build: %q", got)
	}

	// Maven starts the class of the active file when it has main
	write(t, filepath.Join(root, "pom.xml"), "<project/>")
	app := filepath.Join(root, "src", "main", "java", "com", "x", "App.java")
	write(t, app, "package com.x;\npublic class App { public static void main(String[] a) {} }\n")
	write(t, filepath.Join(root, "src", "main", "java", "com", "x", "Util.java"), "package com.x;\nclass Util {}\n")
	mv := project{projMaven, root, filepath.Join(root, "pom.xml")}
	c, err = mv.runCommand(filepath.Join(filepath.Dir(app), "Util.java"), ps) // no main there: found by scan
	if err != nil || !strings.Contains(c, "'-Dexec.mainClass=com.x.App'") || !strings.HasPrefix(c, "mvn -q -f ") {
		t.Errorf("maven run: %q %v", c, err)
	}
	if c, _ = mv.runCommand(app, cmd); !strings.Contains(c, `"-Dexec.mainClass=com.x.App"`) {
		t.Errorf("maven run (cmd): %q", c)
	}
	// the wrapper wins over the installed command
	write(t, filepath.Join(root, "mvnw.cmd"), "")
	if c, _ = mv.runCommand(app, ps); !strings.HasPrefix(c, "& '"+filepath.Join(root, "mvnw.cmd")+"' ") {
		t.Errorf("maven wrapper: %q", c)
	}
	if b := mv.buildCommand(ps); !strings.HasSuffix(b, " package") {
		t.Errorf("maven build: %q", b)
	}
	// a project with no class that has main says so
	os.Remove(app)
	write(t, app, "package com.x;\nclass App {}\n")
	if _, err = mv.runCommand(app, ps); err == nil {
		t.Error("maven without main: no error")
	}

	gr := project{projGradle, root, filepath.Join(root, "build.gradle")}
	if c, _ = gr.runCommand("", ps); c != "gradle -p '"+root+"' --console=plain -q run" {
		t.Errorf("gradle run: %q", c)
	}
	write(t, filepath.Join(root, "gradlew.bat"), "")
	if c, _ = gr.runCommand("", cmd); !strings.HasPrefix(c, `"`+filepath.Join(root, "gradlew.bat")+`" `) {
		t.Errorf("gradle wrapper: %q", c)
	}
}

func TestDotnetSDKMajor(t *testing.T) {
	root := t.TempDir()
	t.Setenv("PATH", "")
	t.Setenv("DOTNET_ROOT", root)
	t.Setenv("USERPROFILE", t.TempDir())
	t.Setenv("HOME", t.TempDir())
	if n := dotnetSDKMajor(); n != 0 {
		t.Errorf("no sdk folder: %d", n)
	}
	for _, v := range []string{"8.0.404", "10.0.203", "9.0.100"} {
		os.MkdirAll(filepath.Join(root, "sdk", v), 0o755)
	}
	os.MkdirAll(filepath.Join(root, "sdk", "NuGetFallbackFolder"), 0o755)
	if n := dotnetSDKMajor(); n != 10 {
		t.Errorf("newest sdk: %d", n)
	}

	// 10 runs the file itself; an older one gets a project in the temp folder
	sh := shellFor(false)
	file := filepath.Join(t.TempDir(), "Main.cs")
	if c, err := dotnetFileCommand(file, sh); err != nil || c != "dotnet run '"+file+"'" {
		t.Errorf("sdk 10: %q %v", c, err)
	}
	os.RemoveAll(filepath.Join(root, "sdk", "10.0.203"))
	c, err := dotnetFileCommand(file, sh)
	proj := filepath.Join(os.TempDir(), "radgin-run", "cs-Main", "run.csproj")
	if err != nil || c != "dotnet run --project '"+proj+"' -v q" {
		t.Fatalf("sdk 9: %q %v", c, err)
	}
	b, _ := os.ReadFile(proj)
	for _, want := range []string{"<TargetFramework>net9.0</TargetFramework>", `<Compile Include="` + file + `" />`, "<ImplicitUsings>enable"} {
		if !strings.Contains(string(b), want) {
			t.Errorf("scratch project lacks %q:\n%s", want, b)
		}
	}
	os.RemoveAll(filepath.Dir(proj))

	// the runtime alone cannot build
	os.RemoveAll(filepath.Join(root, "sdk"))
	if _, err := dotnetFileCommand(file, sh); err != errNoSDK {
		t.Errorf("no sdk: %v", err)
	}
}

func TestCreateProject(t *testing.T) {
	parent := t.TempDir()
	env := projEnv{dotnet: 9, jdk: 21}
	for _, tpl := range projTemplates {
		dir, open, err := createProject(tpl, parent, "Demo-"+tpl.id, env)
		if err != nil {
			t.Fatalf("%s: %v", tpl.id, err)
		}
		if _, err := os.Stat(open); err != nil {
			t.Errorf("%s: file to open is missing: %v", tpl.id, err)
		}
		// what was written is a project findProject and the run command can use
		p, ok := findProject(open)
		if !ok || p.dir != dir {
			t.Errorf("%s: findProject(%s) = %v %v", tpl.id, open, p, ok)
			continue
		}
		if _, err := p.runCommand(open, shellFor(false)); err != nil {
			t.Errorf("%s: run command: %v", tpl.id, err)
		}
		// a second one into the same folder is refused
		if _, _, err := createProject(tpl, parent, "Demo-"+tpl.id, env); err == nil {
			t.Errorf("%s: wrote over a project", tpl.id)
		}
	}

	read := func(rel string) string {
		b, _ := os.ReadFile(filepath.Join(parent, filepath.FromSlash(rel)))
		return string(b)
	}
	if s := read("Demo-dotnet/Demo-dotnet.csproj"); !strings.Contains(s, "net9.0") || !strings.Contains(s, "<OutputType>Exe") {
		t.Errorf("csproj:\n%s", s)
	}
	if s := read("Demo-maven/pom.xml"); !strings.Contains(s, "<maven.compiler.release>21<") || !strings.Contains(s, "<artifactId>Demo-maven<") {
		t.Errorf("pom:\n%s", s)
	}
	if s := read("Demo-gradle/build.gradle"); !strings.Contains(s, "options.release = 21") || !strings.Contains(s, "mainClass = 'com.example.App'") {
		t.Errorf("build.gradle:\n%s", s)
	}
	if s := read("Demo-gradle/settings.gradle"); s != "rootProject.name = 'Demo-gradle'\n" {
		t.Errorf("settings.gradle: %q", s)
	}

	// JDK 8 has no --release; no SDK found falls back to net8.0
	if _, _, err := createProject(projTemplates[1], parent, "Old", projEnv{jdk: 8}); err != nil {
		t.Fatal(err)
	}
	if s := read("Old/pom.xml"); strings.Contains(s, "release") || !strings.Contains(s, "<maven.compiler.source>1.8<") {
		t.Errorf("jdk 8 pom:\n%s", s)
	}
	if _, _, err := createProject(projTemplates[0], parent, "Plain", projEnv{}); err != nil {
		t.Fatal(err)
	}
	if s := read("Plain/Plain.csproj"); !strings.Contains(s, "net8.0") {
		t.Errorf("no sdk csproj:\n%s", s)
	}

	for _, bad := range []string{"", "1abc", "a b", "../x", "a/b", strings.Repeat("a", 65)} {
		if _, _, err := createProject(projTemplates[0], parent, bad, env); err == nil {
			t.Errorf("name %q accepted", bad)
		}
	}
}
