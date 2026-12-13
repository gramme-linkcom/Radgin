package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"runtime"
	"strings"
	"testing"
)

const tasksJSON = `{
  // a comment, and a comma at the end
  "version": "2.0.0",
  "tasks": [
    { "label": "build", "type": "shell", "command": "g++", "args": ["-O2", "-o", "${fileDirname}/${fileBasenameNoExtension}.exe", "${file}"],
      "group": { "kind": "build", "isDefault": true }, },
    { "label": "run", "type": "shell", "command": "echo", "args": [{"value": "two words", "quoting": "strong"}],
      "dependsOn": ["build"], "options": { "cwd": "${workspaceFolder}/out", "env": { "A": "1" } } },
    { "label": "win", "type": "process", "command": "x", "windows": { "command": "y.exe" } },
    { "type": "npm", "script": "test", "group": "test" },
    { "label": "all", "dependsOn": ["build", "run"] },
    { "command": "no label" }
  ]
}`

func TestParseTasks(t *testing.T) {
	ts, err := parseTasks([]byte(tasksJSON))
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, x := range ts {
		names = append(names, x.Label)
	}
	if !reflect.DeepEqual(names, []string{"build", "run", "win", "npm: test", "all"}) {
		t.Fatalf("labels %v", names)
	}
	if !ts[0].Default || ts[0].Group != "build" {
		t.Errorf("group %+v", ts[0])
	}
	if ts[1].Args[0] != "two words" || !reflect.DeepEqual(ts[1].DependsOn, []string{"build"}) || ts[1].Env["A"] != "1" {
		t.Errorf("run %+v", ts[1])
	}
	if runtime.GOOS == "windows" && ts[2].Command != "y.exe" {
		t.Errorf("windows override: %q", ts[2].Command)
	}
	if ts[3].Command != "npm" || !reflect.DeepEqual(ts[3].Args, []string{"run", "test"}) || ts[3].Group != "test" {
		t.Errorf("npm %+v", ts[3])
	}
	if _, err := parseTasks([]byte("{ nope")); err == nil {
		t.Error("broken json accepted")
	}
}

func TestTaskLine(t *testing.T) {
	ts, _ := parseTasks([]byte(tasksJSON))
	v := cfgVars{root: `C:\p`, file: `C:\p\src\a.cpp`}
	got := ts[0].line(v, shellFor(false), false)
	if got != `g++ -O2 -o C:\p\src/a.exe C:\p\src\a.cpp` && got != `g++ -O2 -o C:\p\src\a.exe C:\p\src\a.cpp` {
		t.Errorf("build: %q", got)
	}
	ps := ts[1].line(v, shellFor(false), false)
	if !strings.Contains(ps, `'two words'`) || !strings.HasPrefix(ps, "$env:A = '1'; Push-Location -LiteralPath 'C:\\p/out'") && !strings.HasPrefix(ps, `$env:A = '1'; Push-Location -LiteralPath 'C:\p\out'`) || !strings.HasSuffix(ps, "Pop-Location") {
		t.Errorf("powershell: %q", ps)
	}
	cmd := ts[1].line(v, shellFor(true), true)
	if !strings.HasPrefix(cmd, `pushd "`) || !strings.Contains(cmd, `set "A=1" && echo "two words"`) || !strings.HasSuffix(cmd, " & popd") {
		t.Errorf("cmd: %q", cmd)
	}
}

func TestTaskOrder(t *testing.T) {
	ts, _ := parseTasks([]byte(tasksJSON))
	var all taskDef
	for _, x := range ts {
		if x.Label == "all" {
			all = x
		}
	}
	list, err := order(ts, all)
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, x := range list {
		names = append(names, x.Label)
	}
	if !reflect.DeepEqual(names, []string{"build", "run", "all"}) { // build once, though two tasks need it
		t.Errorf("order %v", names)
	}
	loop := []taskDef{{Label: "a", Command: "x", DependsOn: []string{"b"}}, {Label: "b", Command: "x", DependsOn: []string{"a"}}}
	if _, err := order(loop, loop[0]); err == nil {
		t.Error("a loop was not noticed")
	}
	if _, err := order(loop, taskDef{Label: "c", DependsOn: []string{"zz"}}); err == nil {
		t.Error("a missing dependency was not noticed")
	}
	if got := chain([]string{"a", "", "b", "c"}, false); got != "a; if ($?) { b; if ($?) { c } }" {
		t.Errorf("chain ps: %q", got)
	}
	if got := chain([]string{"a", "b"}, true); got != "a && b" {
		t.Errorf("chain cmd: %q", got)
	}
}

func TestVars(t *testing.T) {
	v := cfgVars{root: filepath.FromSlash("/w/proj"), file: filepath.FromSlash("/w/proj/src/main.go")}
	for in, want := range map[string]string{
		"${workspaceFolder}":                filepath.FromSlash("/w/proj"),
		"${fileBasename}":                   "main.go",
		"${fileBasenameNoExtension}":        "main",
		"${fileExtname}":                    ".go",
		"${fileDirname}":                    filepath.FromSlash("/w/proj/src"),
		"${relativeFile}":                   filepath.FromSlash("src/main.go"),
		"${workspaceFolderBasename}":        "proj",
		"${input:nope} stays":               "${input:nope} stays",
		"-o ${fileBasenameNoExtension}.exe": "-o main.exe",
	} {
		if got := v.expand(in); got != want {
			t.Errorf("%q -> %q, want %q", in, got, want)
		}
	}
	t.Setenv("RADGIN_V", "hello")
	if v.expand("${env:RADGIN_V}") != "hello" {
		t.Error("env")
	}
}

// the command lines are PowerShell: run one for real.
func TestTaskLineRuns(t *testing.T) {
	if runtime.GOOS != "windows" {
		t.Skip()
	}
	ps, err := exec.LookPath("powershell")
	if err != nil {
		t.Skip("no powershell")
	}
	d := t.TempDir()
	os.MkdirAll(filepath.Join(d, "sub dir"), 0o755)
	td := taskDef{Label: "x", Type: "shell", Command: "Write-Output",
		Args: []string{"${env:RADGIN_X}", "two words", "${workspaceFolderBasename}"}, Cwd: "${workspaceFolder}/sub dir", Env: map[string]string{"RADGIN_X": "E V"}}
	line := td.line(cfgVars{root: d}, shellFor(false), false)
	out, err := exec.Command(ps, "-NoProfile", "-Command", line+"; (Get-Location).Path").CombinedOutput()
	if err != nil {
		t.Fatalf("%v: %s\n%s", err, line, out)
	}
	s := string(out)
	if !strings.Contains(s, "two words") || !strings.Contains(s, filepath.Base(d)) {
		t.Errorf("output %q for %q", s, line)
	}
	// Pop-Location ran: back in the folder this test started in
	wd, _ := os.Getwd()
	if !strings.Contains(s, wd) {
		t.Errorf("not back in %s: %q", wd, s)
	}
}

func TestLaunchConfigs(t *testing.T) {
	cfgs, err := parseLaunch([]byte(`{ "version": "0.2.0", "configurations": [
	  { "name": "py", "type": "debugpy", "request": "launch", "args": ["-n", "5"], "cwd": "${fileDirname}", "env": {"A": "1"}, },
	  { "name": "cpp1", "type": "cppdbg", "args": ["x y"] },
	  { "name": "cpp2", "type": "cppdbg", "args": "a b" },
	  { "name": "node", "type": "node" },
	  { "type": "python" }
	] }`))
	if err != nil {
		t.Fatal(err)
	}
	if len(cfgs) != 4 || cfgs[0].Lang != "python" || cfgs[1].Lang != "cpp" || cfgs[3].Lang != "" {
		t.Fatalf("%+v", cfgs)
	}
	if !reflect.DeepEqual(cfgs[2].Args, []string{"a", "b"}) || cfgs[0].Env["A"] != "1" || cfgs[0].Cwd != "${fileDirname}" {
		t.Errorf("%+v", cfgs)
	}
	if c, ok := chooseLaunch(cfgs, "cpp", ""); !ok || c.Name != "cpp1" {
		t.Errorf("first of the language: %+v", c)
	}
	if c, ok := chooseLaunch(cfgs, "cpp", "cpp2"); !ok || c.Name != "cpp2" {
		t.Errorf("chosen: %+v", c)
	}
	if c, ok := chooseLaunch(cfgs, "cpp", "py"); !ok || c.Name != "cpp1" {
		t.Errorf("a choice for another language is ignored: %+v", c)
	}
	if _, ok := chooseLaunch(cfgs, "java", ""); ok {
		t.Error("a configuration for no java file")
	}
}

func TestLaunchOptions(t *testing.T) {
	root := t.TempDir()
	os.MkdirAll(filepath.Join(root, ".vscode"), 0o755)
	os.WriteFile(filepath.Join(root, ".vscode", "launch.json"), []byte(`{"configurations":[
	  {"name":"go run","type":"go","args":["-v","${fileBasename}"],"cwd":"${workspaceFolder}","env":{"K":"${fileBasenameNoExtension}"}}]}`), 0o644)
	u := memUI()
	u.setRoot(root)
	opt, name := u.launchOptions("go", filepath.Join(root, "m.go"))
	if name != "go run" || !reflect.DeepEqual(opt.Args, []string{"-v", "m.go"}) || opt.Cwd != root || opt.Env["K"] != "m" {
		t.Errorf("%q %+v", name, opt)
	}
	if _, name := u.launchOptions("python", filepath.Join(root, "m.py")); name != "" {
		t.Errorf("python took a go configuration: %q", name)
	}
	if !strings.Contains(tasksTemplate("a.cpp"), "g++") || !strings.Contains(tasksTemplate("x.unknown"), "echo") {
		t.Error("tasks template")
	}
}
