package sense

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestDotnetProjectFile(t *testing.T) {
	dir := t.TempDir()
	dll, _ := filepath.Abs("testdata/Fixture.dll")
	libs := filepath.Join(dir, "libs")
	os.MkdirAll(libs, 0o755)
	data, _ := os.ReadFile(dll)
	os.WriteFile(filepath.Join(libs, "Fixture.dll"), data, 0o644)
	os.WriteFile(filepath.Join(libs, "Other.dll"), data, 0o644)
	os.WriteFile(filepath.Join(dir, "Directory.Build.props"), []byte(`<Project><PropertyGroup><GameDir>`+filepath.ToSlash(libs)+`</GameDir></PropertyGroup></Project>`), 0o644)
	proj := filepath.Join(dir, "src", "Mod.csproj")
	os.MkdirAll(filepath.Dir(proj), 0o755)
	os.WriteFile(proj, []byte(`<Project Sdk="Microsoft.NET.Sdk">
  <PropertyGroup><TargetFramework>net6.0</TargetFramework></PropertyGroup>
  <ItemGroup>
    <Reference Include="Fixture"><HintPath>..\libs\Fixture.dll</HintPath></Reference>
    <Reference Include="$(GameDir)/O*.dll" />
    <Reference Include="Missing"><HintPath>..\libs\Missing.dll</HintPath></Reference>
    <PackageReference Include="No.Such.Package" Version="1.0.0" />
  </ItemGroup>
</Project>`), 0o644)
	refs := projectRefs(proj)
	got := ""
	for _, r := range refs {
		got += filepath.Base(r) + " "
	}
	if got != "Fixture.dll Other.dll " {
		t.Errorf("refs = %q", got)
	}
	if p := findProject(filepath.Join(dir, "src", "deep")); p != "" && p != proj {
		t.Errorf("findProject = %q", p)
	}
	if p := findProject(filepath.Join(dir, "src")); p != proj {
		t.Errorf("findProject(src) = %q", p)
	}
}

// A Reference with no path is found by its name; a script's #r lines add DLLs.
func TestDotnetReferenceByNameAndScript(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("LocalAppData", dir)
	t.Cleanup(func() { SetRefs(nil); ReleaseRefs() })
	dll, _ := filepath.Abs("testdata/Fixture.dll")
	data, _ := os.ReadFile(dll)
	proj := filepath.Join(dir, "app", "App.csproj")
	os.MkdirAll(filepath.Join(dir, "app", "libs"), 0o755)
	os.MkdirAll(filepath.Join(dir, "app", "bin", "Debug", "net6.0"), 0o755)
	os.WriteFile(filepath.Join(dir, "app", "libs", "Fixture.dll"), data, 0o644)
	os.WriteFile(filepath.Join(dir, "app", "bin", "Debug", "net6.0", "Built.dll"), data, 0o644)
	os.WriteFile(proj, []byte(`<Project Sdk="Microsoft.NET.Sdk">
  <PropertyGroup><TargetFramework>net6.0</TargetFramework></PropertyGroup>
  <ItemGroup>
    <Reference Include="Fixture, Version=1.0.0.0, Culture=neutral, PublicKeyToken=null" />
    <Reference Include="Built"><Private>true</Private></Reference>
    <Reference Include="NoSuchAssembly" />
  </ItemGroup>
</Project>`), 0o644)
	got := ""
	for _, r := range projectRefs(proj) {
		got += filepath.Base(r) + " "
	}
	if got != "Fixture.dll Built.dll " {
		t.Errorf("by name: %q", got)
	}
	if v := frameworkVersion("net48"); v != "v4.8" {
		t.Errorf("net48 is %q", v)
	}
	if v := frameworkVersion("net472"); v != "v4.7.2" {
		t.Errorf("net472 is %q", v)
	}
	if v := frameworkVersion("net6.0"); v != "" {
		t.Errorf("net6.0 is %q", v)
	}
	// #r in a script that has no project
	sdir := filepath.Join(dir, "scripts")
	os.MkdirAll(filepath.Join(sdir, "lib"), 0o755)
	os.WriteFile(filepath.Join(sdir, "lib", "Fixture.dll"), data, 0o644)
	script := filepath.Join(sdir, "a.csx")
	src := "#r \"lib/Fixture.dll\"\n#r \"nuget: No.Such, 1.0\"\n#r \"missing.dll\"\nclass M { void F(PlayerControl p) {\n"
	NoteScript(script, []rune(src))
	refs, _ := withScript(script, nil, "")
	if len(refs) != 1 || filepath.Base(refs[0]) != "Fixture.dll" {
		t.Fatalf("#r refs: %v", refs)
	}
	UseProject(script)
	waitIndexed()
	full := []rune(src + "p.\n}}\n")
	r := Analyze(For("C#"), full)
	items, _ := r.Members(full, len([]rune(src))+1, "")
	if l := " " + labels(items); !strings.Contains(l, " role ") {
		t.Errorf("a #r DLL gives no members: %.100s", l)
	}
	// removing the line removes the DLL
	NoteScript(script, []rune("PlayerControl p;\n"))
	if refs, _ := withScript(script, nil, ""); len(refs) != 0 {
		t.Errorf("the #r line is gone: %v", refs)
	}
}

// Condition="..." on the parts of a project.
func TestDotnetConditions(t *testing.T) {
	dir := t.TempDir()
	data, _ := os.ReadFile("testdata/Fixture.dll")
	libs := filepath.Join(dir, "libs")
	os.MkdirAll(libs, 0o755)
	for _, n := range []string{"Dbg.dll", "Rel.dll", "Both.dll", "NoCfg.dll", "Win.dll", "Choose1.dll", "Choose2.dll", "Exists.dll", "NotExists.dll", "Num.dll"} {
		os.WriteFile(filepath.Join(libs, n), data, 0o644)
	}
	proj := filepath.Join(dir, "App.csproj")
	os.WriteFile(proj, []byte(`<Project Sdk="Microsoft.NET.Sdk">
  <PropertyGroup><TargetFramework>net6.0</TargetFramework><Lib>libs</Lib></PropertyGroup>
  <PropertyGroup Condition="'$(Configuration)' == 'Release'"><Lib>nowhere</Lib></PropertyGroup>
  <ItemGroup Condition="'$(Configuration)' == 'Debug'"><Reference Include="Dbg"><HintPath>$(Lib)/Dbg.dll</HintPath></Reference></ItemGroup>
  <ItemGroup Condition="'$(Configuration)' == 'Release'"><Reference Include="Rel"><HintPath>$(Lib)/Rel.dll</HintPath></Reference></ItemGroup>
  <ItemGroup>
    <Reference Include="Both"><HintPath>libs/Both.dll</HintPath></Reference>
    <Reference Include="NoCfg" Condition="'$(NoSuchProperty)' != ''"><HintPath>libs/NoCfg.dll</HintPath></Reference>
    <Reference Include="Win" Condition="'$(Platform)' == 'AnyCPU' And !Exists('libs/missing') "><HintPath>libs/Win.dll</HintPath></Reference>
    <Reference Include="Exists" Condition="Exists('libs/Exists.dll')"><HintPath>libs/Exists.dll</HintPath></Reference>
    <Reference Include="NotExists" Condition="Exists('libs/Nope.dll') or '$(Configuration)' == 'Release'"><HintPath>libs/NotExists.dll</HintPath></Reference>
    <Reference Include="Num" Condition="$(Configuration) != 'Foo' and (1 &lt; 2)"><HintPath>libs/Num.dll</HintPath></Reference>
  </ItemGroup>
  <Choose>
    <When Condition="'$(Configuration)' == 'Release'"><ItemGroup><Reference Include="Choose2"><HintPath>libs/Choose2.dll</HintPath></Reference></ItemGroup></When>
    <When Condition="'$(Configuration)' == 'Debug'"><ItemGroup><Reference Include="Choose1"><HintPath>libs/Choose1.dll</HintPath></Reference></ItemGroup></When>
    <Otherwise><ItemGroup><Reference Include="Other"><HintPath>libs/Other.dll</HintPath></Reference></ItemGroup></Otherwise>
  </Choose>
</Project>`), 0o644)
	got := ""
	for _, r := range projectRefs(proj) {
		got += strings.TrimSuffix(filepath.Base(r), ".dll") + " "
	}
	if got != "Both Dbg Win Exists Num Choose1 " && got != "Dbg Both Win Exists Num Choose1 " {
		t.Errorf("refs = %q", got)
	}
	for _, c := range []struct {
		expr string
		want bool
	}{
		{"'a' == 'A'", true}, {"'a' != 'b'", true}, {"'1.0' == '1'", true}, {"2 > 10", false},
		{"true", true}, {"false", false}, {"!false", true}, {"'x' == 'x' and 'y' == 'z'", false},
		{"'x' == 'y' or ('a' == 'a')", true}, {"HasTrailingSlash('a/')", true}, {"HasTrailingSlash('a')", false},
		{"this is not a condition", true}, // unreadable: counts as true
		{"'unterminated == ", true},
		{"", true},
	} {
		m := &msbuild{props: map[string]string{}, project: proj}
		if got := m.cond(c.expr, dir); got != c.want {
			t.Errorf("%q = %v, want %v", c.expr, got, c.want)
		}
	}
}

// The Configuration a project's conditions are read under.
func TestDotnetConfiguration(t *testing.T) {
	dir := t.TempDir()
	t.Cleanup(func() { SetConfiguration("") })
	data, _ := os.ReadFile("testdata/Fixture.dll")
	os.MkdirAll(filepath.Join(dir, "libs"), 0o755)
	for _, n := range []string{"D.dll", "R.dll"} {
		os.WriteFile(filepath.Join(dir, "libs", n), data, 0o644)
	}
	proj := filepath.Join(dir, "A.csproj")
	os.WriteFile(proj, []byte(`<Project><ItemGroup>
<Reference Include="D" Condition="'$(Configuration)' == 'Debug'"><HintPath>libs/D.dll</HintPath></Reference>
<Reference Include="R" Condition="'$(Configuration)' == 'Release'"><HintPath>libs/R.dll</HintPath></Reference>
</ItemGroup></Project>`), 0o644)
	names := func() string {
		s := ""
		for _, r := range projectRefs(proj) {
			s += filepath.Base(r) + " "
		}
		return s
	}
	if got := names(); got != "D.dll " { // nothing built: Debug
		t.Errorf("default: %q", got)
	}
	os.MkdirAll(filepath.Join(dir, "bin", "Debug"), 0o755)
	old := time.Now().Add(-time.Hour)
	os.Chtimes(filepath.Join(dir, "bin", "Debug"), old, old)
	os.MkdirAll(filepath.Join(dir, "bin", "Release"), 0o755) // built later
	if got := names(); got != "R.dll " {
		t.Errorf("the newer build: %q", got)
	}
	SetConfiguration("Debug")
	if got := names(); got != "D.dll " {
		t.Errorf("chosen: %q", got)
	}
	SetConfiguration("")
	SetConfiguration("Release")
	if got := names(); got != "R.dll " {
		t.Errorf("chosen Release: %q", got)
	}
}
