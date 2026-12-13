package main

import (
	"errors"
	"gioui.org/layout"
	"os"
	"os/exec"
	"path/filepath"
	"radgin/i18n"
	"regexp"
	"strconv"
)

// ---------------------------------------------------------------- new project
//
// "新規プロジェクト": the folder and the files of a small project, written
// directly (no "dotnet new" or Maven archetype: they need the tool, the
// network and seconds; the files are the same and ready at once).

type projTemplate struct {
	id, label, detail string
	main              string // the file to open afterwards, relative to the folder
	files             func(name string, env projEnv) map[string]string
}

// projEnv is what the files depend on in this PC's tools.
type projEnv struct {
	dotnet int // major version of the .NET SDK, 0 when unknown
	jdk    int // major version of the JDK, 0 when unknown
}

var projTemplates = []projTemplate{
	{"dotnet", i18n.N("C# コンソール アプリ (.NET)"), i18n.N(".csproj と Program.cs。Ctrl+F5 は dotnet run"), "Program.cs", dotnetFiles},
	{"maven", "Java (Maven)", i18n.N("pom.xml と src/main/java/com/example/App.java。Ctrl+F5 は mvn exec:java"), "src/main/java/com/example/App.java", mavenFiles},
	{"gradle", "Java (Gradle)", i18n.N("build.gradle と src/main/java/com/example/App.java。Ctrl+F5 は gradle run"), "src/main/java/com/example/App.java", gradleFiles},
}

var projNameRe = regexp.MustCompile(`^[A-Za-z][A-Za-z0-9_-]{0,63}$`)

// createProject writes the template under parent/name and gives the path
// of the file to open. It refuses a folder that already has something in it.
func createProject(t projTemplate, parent, name string, env projEnv) (dir, open string, err error) {
	if !projNameRe.MatchString(name) {
		return "", "", errors.New(tr("名前は英字で始め、英数字と _ - だけで 64 文字まで"))
	}
	dir = filepath.Join(parent, name)
	if es, e := os.ReadDir(dir); e == nil && len(es) > 0 {
		return "", "", errors.New(trf("%s はすでにあり、空ではありません", dir))
	}
	for rel, text := range t.files(name, env) {
		p := filepath.Join(dir, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			return "", "", err
		}
		if err := os.WriteFile(p, []byte(text), 0o644); err != nil {
			return "", "", err
		}
	}
	return dir, filepath.Join(dir, filepath.FromSlash(t.main)), nil
}

// ---------------------------------------------------------------- templates

func dotnetFiles(name string, env projEnv) map[string]string {
	major := env.dotnet
	if major < 6 {
		major = 8 // no SDK found: the commonest one
	}
	return map[string]string{
		name + ".csproj": `<Project Sdk="Microsoft.NET.Sdk">

  <PropertyGroup>
    <OutputType>Exe</OutputType>
    <TargetFramework>net` + strconv.Itoa(major) + `.0</TargetFramework>
    <ImplicitUsings>enable</ImplicitUsings>
    <Nullable>enable</Nullable>
  </PropertyGroup>

</Project>
`,
		"Program.cs": "Console.WriteLine(\"Hello, World!\");\n",
		".gitignore": "bin/\nobj/\n",
	}
}

// javaApp is the class of the Maven and Gradle templates.
const javaApp = `package com.example;

public class App {
    public static void main(String[] args) {
        System.out.println("Hello, World!");
    }
}
`

// mavenFiles and gradleFiles fix the Java version with --release, which
// needs a JDK 9 or later; a JDK 8 gets source/target.
func mavenFiles(name string, env projEnv) map[string]string {
	compiler := "    <maven.compiler.source>1.8</maven.compiler.source>\n    <maven.compiler.target>1.8</maven.compiler.target>\n"
	if env.jdk >= 9 {
		compiler = "    <maven.compiler.release>" + strconv.Itoa(env.jdk) + "</maven.compiler.release>\n"
	}
	return map[string]string{
		"pom.xml": `<?xml version="1.0" encoding="UTF-8"?>
<project xmlns="http://maven.apache.org/POM/4.0.0"
         xmlns:xsi="http://www.w3.org/2001/XMLSchema-instance"
         xsi:schemaLocation="http://maven.apache.org/POM/4.0.0 http://maven.apache.org/xsd/maven-4.0.0.xsd">
  <modelVersion>4.0.0</modelVersion>

  <groupId>com.example</groupId>
  <artifactId>` + name + `</artifactId>
  <version>1.0-SNAPSHOT</version>
  <packaging>jar</packaging>

  <properties>
` + compiler + `    <project.build.sourceEncoding>UTF-8</project.build.sourceEncoding>
    <exec.mainClass>com.example.App</exec.mainClass>
  </properties>
</project>
`,
		"src/main/java/com/example/App.java": javaApp,
		".gitignore":                         "target/\n",
	}
}

func gradleFiles(name string, env projEnv) map[string]string {
	release := ""
	if env.jdk >= 9 {
		release = "    options.release = " + strconv.Itoa(env.jdk) + "\n"
	}
	return map[string]string{
		"build.gradle": `plugins {
    id 'application'
}

repositories {
    mavenCentral()
}

tasks.withType(JavaCompile).configureEach {
    options.encoding = 'UTF-8'
` + release + `}

application {
    mainClass = 'com.example.App'
}

// "gradle run" does not pass the keyboard to the program unless told to
run {
    standardInput = System.in
}
`,
		"settings.gradle":                    "rootProject.name = '" + name + "'\n",
		"src/main/java/com/example/App.java": javaApp,
		".gitignore":                         ".gradle/\nbuild/\n",
	}
}

// jdkMajor is the major version of the JDK on the PATH, 0 when unknown. It
// reads the "release" file of the JDK folder; no process is started.
func jdkMajor() int {
	exe, err := exec.LookPath("javac")
	if err != nil {
		return 0
	}
	if real, err := filepath.EvalSymlinks(exe); err == nil {
		exe = real
	}
	b, err := os.ReadFile(filepath.Join(filepath.Dir(filepath.Dir(exe)), "release"))
	if err != nil {
		return 0
	}
	m := regexp.MustCompile(`JAVA_VERSION="(\d+)(?:\.(\d+))?`).FindSubmatch(b)
	if m == nil {
		return 0
	}
	n, _ := strconv.Atoi(string(m[1]))
	if n == 1 && len(m[2]) > 0 { // "1.8.0_271" is Java 8
		n, _ = strconv.Atoi(string(m[2]))
	}
	return n
}

// ---------------------------------------------------------------- the dialog

// newProject asks for the kind and the name of a project, then makes it in
// the folder that is open (the folder is asked for when none is).
func (u *UI) newProject() {
	items := make([]palItem, 0, len(projTemplates))
	for _, t := range projTemplates {
		t := t
		items = append(items, palItem{label: tr(t.label), detail: tr(t.detail), run: func(layout.Context) {
			u.askText(trf("%s の名前", tr(t.label)), "MyApp", func(name string) { u.makeProject(t, name) })
		}})
	}
	u.pickFrom(tr("新規プロジェクトの種類"), items)
}

func (u *UI) makeProject(t projTemplate, name string) {
	g := &u.gen
	if g.root == "" {
		hwnd := u.hwnd
		go func() {
			dir, err := pickFolder(hwnd, tr("プロジェクトを作るフォルダ"))
			u.post(func() {
				if err != nil {
					if err != errCancelled {
						u.status(err.Error(), msgBad)
					}
					return
				}
				u.setRootOnly(dir)
				u.makeProject(t, name)
			})
		}()
		return
	}
	dir, open, err := createProject(t, g.root, name, projEnv{dotnet: dotnetSDKMajor(), jdk: jdkMajor()})
	if err != nil {
		u.status(err.Error(), msgBad)
		return
	}
	// the folder list is read again, with the new folder open
	delete(g.children, g.root)
	g.expanded[dir] = true
	u.openPath(open)
	u.status(tr("プロジェクトを作りました: ")+dir, msgNormal)
}

// ---------------------------------------------------------------- build

// buildProject builds the project that holds the active file, or says that
// there is none.
func (u *UI) buildProject() {
	t := u.curTab()
	if t == nil || t.path == "" {
		u.status(tr("プロジェクトのファイルを開いてください"), msgBad)
		return
	}
	u.genSave(false)
	if t.dirty() {
		return
	}
	p, ok := findProject(t.path)
	if !ok {
		u.status(tr("プロジェクト（.csproj・pom.xml・build.gradle）が見つかりません"), msgBad)
		return
	}
	u.runInTerminal(p.buildCommand(shellFor(u.termIsCmd())))
}
