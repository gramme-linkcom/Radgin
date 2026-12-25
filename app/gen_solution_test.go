package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func writeFiles(t *testing.T, root string, files map[string]string) {
	t.Helper()
	for rel, s := range files {
		p := filepath.Join(root, filepath.FromSlash(rel))
		os.MkdirAll(filepath.Dir(p), 0o755)
		if err := os.WriteFile(p, []byte(s), 0o644); err != nil {
			t.Fatal(err)
		}
	}
}

const testSln = "\r\nMicrosoft Visual Studio Solution File, Format Version 12.00\r\n" +
	"Project(\"{FAE04EC0-301F-11D3-BF4B-00C04F79EFBC}\") = \"Hello\", \"Hello\\Hello.csproj\", \"{11111111-1111-1111-1111-111111111111}\"\r\nEndProject\r\n" +
	"Project(\"{8BC9CEB8-8B4A-11D0-8D11-00A0C91BC942}\") = \"Calc\", \"Calc\\Calc.vcxproj\", \"{22222222-2222-2222-2222-222222222222}\"\r\nEndProject\r\n" +
	"Project(\"{2150E333-8FDC-42A3-9474-1A3956D46DE8}\") = \"Docs\", \"Docs\", \"{33333333-3333-3333-3333-333333333333}\"\r\nEndProject\r\n" +
	"Global\r\n\tGlobalSection(SolutionConfigurationPlatforms) = preSolution\r\n\t\tDebug|Any CPU = Debug|Any CPU\r\n\t\tDebug|x64 = Debug|x64\r\n\t\tRelease|x64 = Release|x64\r\n\tEndGlobalSection\r\nEndGlobal\r\n"

// A .sln and a .slnx are read: their projects (not the solution folders) and platforms.
func TestReadSolution(t *testing.T) {
	root := t.TempDir()
	writeFiles(t, root, map[string]string{
		"All.sln":  testSln,
		"New.slnx": "<Solution>\n  <Configurations>\n    <Platform Name=\"x64\" />\n  </Configurations>\n  <Folder Name=\"/src/\">\n    <Project Path=\"src/Lib/Lib.csproj\" />\n  </Folder>\n  <Project Path=\"App/App.csproj\" />\n</Solution>\n",
	})
	s, err := readSolution(filepath.Join(root, "All.sln"))
	if err != nil {
		t.Fatal(err)
	}
	if len(s.projects) != 2 || s.projects[0].name != "Hello" || s.projects[1].file != filepath.Join(root, "Calc", "Calc.vcxproj") {
		t.Fatalf("sln projects %+v", s.projects)
	}
	if !s.hasCxx() || s.platform() != "x64" || strings.Join(s.platforms, ",") != "Any CPU,x64" {
		t.Errorf("sln platforms %v (%s)", s.platforms, s.platform())
	}
	x, err := readSolution(filepath.Join(root, "New.slnx"))
	if err != nil {
		t.Fatal(err)
	}
	if len(x.projects) != 2 || x.projects[0].name != "App" && x.projects[1].name != "App" || x.hasCxx() || x.platform() != "x64" {
		t.Fatalf("slnx %+v", x)
	}
	if p, ok := findSolution(filepath.Join(root, "Calc", "main.cpp")); !ok || !strings.EqualFold(p, filepath.Join(root, "All.sln")) {
		t.Errorf("findSolution %q %v", p, ok)
	}
}

// The real tools: dotnet builds the solution; MSBuild builds the C++
// project and runs what it made, from the command Ctrl+F5 uses.
func TestSolutionBuildAndRun(t *testing.T) {
	if testing.Short() {
		t.Skip("builds with dotnet and MSBuild")
	}
	if _, err := exec.LookPath("dotnet"); err != nil {
		t.Skip("no dotnet")
	}
	root := t.TempDir()
	writeFiles(t, root, map[string]string{
		"All.sln":            "\r\nMicrosoft Visual Studio Solution File, Format Version 12.00\r\nProject(\"{FAE04EC0-301F-11D3-BF4B-00C04F79EFBC}\") = \"Hello\", \"Hello\\Hello.csproj\", \"{11111111-1111-1111-1111-111111111111}\"\r\nEndProject\r\n",
		"Hello/Hello.csproj": "<Project Sdk=\"Microsoft.NET.Sdk\">\n  <PropertyGroup>\n    <OutputType>Exe</OutputType>\n    <TargetFramework>net" + dotnetMajor(t) + ".0</TargetFramework>\n  </PropertyGroup>\n</Project>\n",
		"Hello/Program.cs":   "System.Console.WriteLine(\"hello from sln\");\n",
	})
	out, err := exec.Command("dotnet", "build", filepath.Join(root, "All.sln")).CombinedOutput()
	if err != nil {
		t.Fatalf("dotnet build: %v\n%s", err, out)
	}
	u := &UI{S: &State{}}
	u.S.Startup = map[string]string{strings.ToLower(filepath.Join(root, "All.sln")): filepath.Join(root, "Hello", "Hello.csproj")}
	c, err := u.solutionRunCommand(filepath.Join(root, "Hello", "Program.cs"), shellFor(false))
	if err != nil || !strings.Contains(c, "dotnet run --project") || !strings.Contains(c, "Hello.csproj") {
		t.Fatalf("run command %q %v", c, err)
	}

	if msbuildPath() == "msbuild" {
		t.Skip("no Visual Studio MSBuild")
	}
	writeFiles(t, root, map[string]string{
		"Calc/Calc.vcxproj": vcxproj,
		"Calc/main.cpp":     "#include <cstdio>\nint main() { std::printf(\"calc %d\\n\", 6 * 7); }\n",
	})
	p, ok := findProject(filepath.Join(root, "Calc", "main.cpp"))
	if !ok || p.kind != projVcx || !p.takesPart(filepath.Join(root, "Calc", "main.cpp")) {
		t.Fatalf("findProject %+v %v", p, ok)
	}
	c, err = p.runCommand(filepath.Join(root, "Calc", "main.cpp"), shellFor(false))
	if err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command("powershell", "-NoProfile", "-NonInteractive", "-Command", c)
	out, err = cmd.CombinedOutput()
	if blockedRun(string(out), err) {
		t.Skipf("built Calc.exe, but Windows did not let it run (an antivirus?):\n%s", out)
	}
	if err != nil || !strings.Contains(string(out), "calc 42") {
		t.Fatalf("%s\n%v\n%s", c, err, out)
	}
	// and from cmd.exe
	c, _ = p.runCommand(filepath.Join(root, "Calc", "main.cpp"), shellFor(true))
	bat := filepath.Join(root, "run.cmd")
	os.WriteFile(bat, []byte("@echo off\r\n"+strings.ReplaceAll(c, "%i", "%%i")+"\r\n"), 0o644)
	out, err = exec.Command("cmd", "/c", bat).CombinedOutput()
	if blockedRun(string(out), err) {
		t.Skipf("Windows did not let Calc.exe run (an antivirus?):\n%s", out)
	}
	if err != nil || !strings.Contains(string(out), "calc 42") {
		t.Fatalf("cmd: %s\n%v\n%s", c, err, out)
	}
}

// blockedRun: the program was built (MSBuild printed where) but did not
// run: Windows refused it, or it printed nothing at all, as when an antivirus
// holds a fresh exe in a temp folder.
func blockedRun(out string, err error) bool {
	if !strings.Contains(out, "Calc.exe") || strings.Contains(out, "calc 42") {
		return false
	}
	for _, s := range []string{"アクセスが拒否", "\x83\x41\x83\x4e\x83\x5a\x83\x58\x82\xaa\x8b\x91\x94\xdb" /* the same in Shift_JIS */, "Access is denied", "access is denied"} {
		if strings.Contains(out, s) {
			return true
		}
	}
	return err == nil // started without an error, yet nothing came out
}

func dotnetMajor(t *testing.T) string {
	out, err := exec.Command("dotnet", "--version").Output()
	if err != nil {
		t.Skip("no dotnet")
	}
	v, _, _ := strings.Cut(strings.TrimSpace(string(out)), ".")
	return v
}

const vcxproj = `<?xml version="1.0" encoding="utf-8"?>
<Project DefaultTargets="Build" xmlns="http://schemas.microsoft.com/developer/msbuild/2003">
  <ItemGroup Label="ProjectConfigurations">
    <ProjectConfiguration Include="Debug|x64">
      <Configuration>Debug</Configuration>
      <Platform>x64</Platform>
    </ProjectConfiguration>
  </ItemGroup>
  <PropertyGroup Label="Globals">
    <ProjectGuid>{22222222-2222-2222-2222-222222222222}</ProjectGuid>
    <RootNamespace>Calc</RootNamespace>
  </PropertyGroup>
  <Import Project="$(VCTargetsPath)\Microsoft.Cpp.Default.props" />
  <PropertyGroup Condition="'$(Configuration)|$(Platform)'=='Debug|x64'" Label="Configuration">
    <ConfigurationType>Application</ConfigurationType>
    <UseDebugLibraries>true</UseDebugLibraries>
    <CharacterSet>Unicode</CharacterSet>
    <PlatformToolset>$(DefaultPlatformToolset)</PlatformToolset>
  </PropertyGroup>
  <Import Project="$(VCTargetsPath)\Microsoft.Cpp.props" />
  <ItemGroup>
    <ClCompile Include="main.cpp" />
  </ItemGroup>
  <Import Project="$(VCTargetsPath)\Microsoft.Cpp.targets" />
</Project>
`
