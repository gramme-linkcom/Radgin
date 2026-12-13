package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"radgin/i18n"
	"strconv"
	"strings"
)

// ---------------------------------------------------------------- C# without a project
//
// A .cs file that is in no project runs on its own. With the .NET 10 SDK
// "dotnet run File.cs" does that; older SDKs need a project, so one is
// written to the temp folder that compiles just this file (the file stays
// where it is).

// dotnetSDKMajor is the newest .NET SDK installed (10 for 10.0.203), 0 when
// there is none: the runtime alone cannot build. It reads the folder list
// next to dotnet.exe; no process is started.
func dotnetSDKMajor() int {
	var roots []string
	if exe, err := exec.LookPath("dotnet"); err == nil {
		roots = append(roots, filepath.Dir(exe))
	}
	if r := os.Getenv("DOTNET_ROOT"); r != "" {
		roots = append(roots, r)
	}
	if home, err := os.UserHomeDir(); err == nil {
		roots = append(roots, filepath.Join(home, ".dotnet"))
	}
	best := 0
	for _, r := range roots {
		es, _ := os.ReadDir(filepath.Join(r, "sdk"))
		for _, e := range es {
			major, _, _ := strings.Cut(e.Name(), ".")
			if n, err := strconv.Atoi(major); err == nil && e.IsDir() && n > best {
				best = n
			}
		}
	}
	return best
}

var errNoSDK = i18n.Err(i18n.N(".NET SDK が見つかりません（ランタイムだけでは C# をビルドできません）。https://dotnet.microsoft.com/download から SDK を入れてください"))

// dotnetFileCommand is the command line that runs one .cs file.
func dotnetFileCommand(path string, sh shell) (string, error) {
	major := dotnetSDKMajor()
	if major == 0 {
		return "", errNoSDK
	}
	if major >= 10 {
		return "dotnet run " + sh.q(path), nil
	}
	proj, err := writeScratchProject(path, major)
	if err != nil {
		return "", err
	}
	return "dotnet run --project " + sh.q(proj) + " -v q", nil
}

// writeScratchProject makes the project in the temp folder that builds just
// file for the SDK of this major version, and gives the path of its .csproj.
func writeScratchProject(file string, major int) (string, error) {
	base := strings.TrimSuffix(filepath.Base(file), filepath.Ext(file))
	dir := filepath.Join(os.TempDir(), "radgin-run", "cs-"+base)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", err
	}
	proj := filepath.Join(dir, "run.csproj")
	text := scratchProject(file, major)
	// the same text is not written again: that would make every run rebuild
	if old, err := os.ReadFile(proj); err != nil || string(old) != text {
		if err := os.WriteFile(proj, []byte(text), 0o644); err != nil {
			return "", err
		}
	}
	return proj, nil
}

func scratchProject(file string, major int) string {
	if major < 6 {
		major = 6
	}
	return `<Project Sdk="Microsoft.NET.Sdk">
  <PropertyGroup>
    <OutputType>Exe</OutputType>
    <TargetFramework>net` + strconv.Itoa(major) + `.0</TargetFramework>
    <ImplicitUsings>enable</ImplicitUsings>
    <Nullable>disable</Nullable>
    <LangVersion>latest</LangVersion>
    <EnableDefaultCompileItems>false</EnableDefaultCompileItems>
    <GenerateAssemblyInfo>false</GenerateAssemblyInfo>
  </PropertyGroup>
  <ItemGroup>
    <Compile Include="` + xmlAttr(file) + `" />
  </ItemGroup>
</Project>
`
}

func xmlAttr(s string) string {
	return strings.NewReplacer("&", "&amp;", "<", "&lt;", ">", "&gt;", `"`, "&quot;").Replace(s)
}
