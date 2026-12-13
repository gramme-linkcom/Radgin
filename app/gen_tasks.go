package main

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"

	"gioui.org/layout"

	"radgin/core"
)

// ---------------------------------------------------------------- tasks.json
//
// The tasks of .vscode/tasks.json (VS Code's file) run in the terminal: "タスクを実行"
// asks which, Ctrl+Shift+B runs the build task. Supported: shell, process and
// npm tasks, args, options.cwd and options.env, group, dependsOn (in a row), the
// windows override and the ${variables}.

type taskDef struct {
	Label     string
	Type      string // shell, process
	Command   string
	Args      []string
	Cwd       string
	Env       map[string]string
	Group     string // build, test, ""
	Default   bool
	DependsOn []string
}

type rawTask struct {
	Label     string            `json:"label"`
	Type      string            `json:"type"`
	Command   json.RawMessage   `json:"command"`
	Args      []json.RawMessage `json:"args"`
	Script    string            `json:"script"`
	Options   rawOptions        `json:"options"`
	Group     json.RawMessage   `json:"group"`
	DependsOn json.RawMessage   `json:"dependsOn"`
	Windows   *rawTask          `json:"windows"`
}

type rawOptions struct {
	Cwd string            `json:"cwd"`
	Env map[string]string `json:"env"`
}

// jstr reads a JSON string, or the "value" of {"value": ..., "quoting": ...}.
func jstr(raw json.RawMessage) string {
	var s string
	if json.Unmarshal(raw, &s) == nil {
		return s
	}
	var o struct {
		Value string `json:"value"`
	}
	if json.Unmarshal(raw, &o) == nil {
		return o.Value
	}
	return ""
}

func parseTasks(data []byte) ([]taskDef, error) {
	var f struct {
		Tasks []rawTask `json:"tasks"`
	}
	if err := json.Unmarshal(core.StripJSONC(data), &f); err != nil {
		return nil, errors.New(tr("tasks.json を読めません: ") + err.Error())
	}
	var out []taskDef
	for _, r := range f.Tasks {
		if runtime.GOOS == "windows" && r.Windows != nil {
			w := r.Windows
			if len(w.Command) > 0 {
				r.Command = w.Command
			}
			if w.Args != nil {
				r.Args = w.Args
			}
			if w.Options.Cwd != "" {
				r.Options.Cwd = w.Options.Cwd
			}
			if w.Options.Env != nil {
				r.Options.Env = w.Options.Env
			}
		}
		t := taskDef{Label: r.Label, Type: r.Type, Command: jstr(r.Command), Cwd: r.Options.Cwd, Env: r.Options.Env}
		for _, a := range r.Args {
			t.Args = append(t.Args, jstr(a))
		}
		if t.Type == "npm" || (t.Command == "" && r.Script != "") {
			t.Type, t.Command, t.Args = "shell", "npm", []string{"run", r.Script}
			if t.Label == "" {
				t.Label = "npm: " + r.Script
			}
		}
		if t.Label == "" || t.Command == "" && len(r.DependsOn) == 0 {
			continue
		}
		var g string
		if json.Unmarshal(r.Group, &g) == nil {
			t.Group = g
		} else {
			var o struct {
				Kind      string `json:"kind"`
				IsDefault bool   `json:"isDefault"`
			}
			if json.Unmarshal(r.Group, &o) == nil {
				t.Group, t.Default = o.Kind, o.IsDefault
			}
		}
		var one string
		if json.Unmarshal(r.DependsOn, &one) == nil && one != "" {
			t.DependsOn = []string{one}
		} else {
			var many []json.RawMessage
			if json.Unmarshal(r.DependsOn, &many) == nil {
				for _, m := range many {
					if s := jstr(m); s != "" {
						t.DependsOn = append(t.DependsOn, s)
					}
				}
			}
		}
		out = append(out, t)
	}
	return out, nil
}

func quoteArg(sh shell, a string) string {
	if a == "" || strings.ContainsAny(a, " \t\"'") {
		return sh.q(a)
	}
	return a
}

// line is the command line of the task alone, for the shell of the terminal.
func (t taskDef) line(v cfgVars, sh shell, cmd bool) string {
	command := v.expand(t.Command)
	var parts []string
	if t.Type == "process" {
		parts = append(parts, sh.call+sh.q(command))
		for _, a := range t.Args {
			parts = append(parts, sh.q(v.expand(a)))
		}
	} else {
		parts = append(parts, command)
		for _, a := range t.Args {
			parts = append(parts, quoteArg(sh, v.expand(a)))
		}
	}
	body := strings.Join(parts, " ")
	if command == "" {
		return "" // only dependencies
	}
	cwd := v.expand(t.Cwd)
	if cmd {
		pre, post := "", ""
		for k, val := range t.Env {
			pre += `set "` + k + "=" + v.expand(val) + `" && `
		}
		if cwd != "" {
			pre = "pushd " + sh.q(cwd) + " && " + pre
			post = " & popd"
		}
		return pre + body + post
	}
	var seq []string
	for k, val := range t.Env {
		seq = append(seq, "$env:"+k+" = "+sh.q(v.expand(val)))
	}
	if cwd != "" {
		seq = append(seq, "Push-Location -LiteralPath "+sh.q(cwd))
	}
	seq = append(seq, body)
	if cwd != "" {
		seq = append(seq, "Pop-Location")
	}
	return strings.Join(seq, "; ")
}

// order lists the tasks to run for t: its dependencies first, each once.
func order(all []taskDef, t taskDef) ([]taskDef, error) {
	var out []taskDef
	seen := map[string]int{} // 1 in progress, 2 done
	var visit func(t taskDef) error
	visit = func(t taskDef) error {
		switch seen[t.Label] {
		case 1:
			return errors.New(trf("タスク「%s」の dependsOn がぐるぐるつながっています", t.Label))
		case 2:
			return nil
		}
		seen[t.Label] = 1
		for _, d := range t.DependsOn {
			found := false
			for _, x := range all {
				if x.Label == d {
					found = true
					if err := visit(x); err != nil {
						return err
					}
				}
			}
			if !found {
				return errors.New(trf("dependsOn のタスク「%s」が見つかりません", d))
			}
		}
		seen[t.Label] = 2
		out = append(out, t)
		return nil
	}
	return out, visit(t)
}

// chain joins the command lines so that each runs when the one before worked.
func chain(lines []string, cmd bool) string {
	var keep []string
	for _, l := range lines {
		if l != "" {
			keep = append(keep, l)
		}
	}
	if len(keep) == 0 {
		return ""
	}
	if cmd {
		return strings.Join(keep, " && ")
	}
	s := keep[len(keep)-1]
	for i := len(keep) - 2; i >= 0; i-- {
		s = keep[i] + "; if ($?) { " + s + " }"
	}
	return s
}

// tasks reads the tasks of the open folder.
func (u *UI) loadTasks() ([]taskDef, error) {
	p := u.vscodeFile("tasks.json")
	if p == "" {
		return nil, nil
	}
	b, err := os.ReadFile(p)
	if err != nil {
		return nil, err
	}
	return parseTasks(b)
}

func (u *UI) cfgVarsNow() cfgVars {
	v := cfgVars{root: u.gen.root}
	if t := u.curTab(); t != nil {
		v.file = t.path
	}
	return v
}

// runTask runs the task, after the tasks it depends on, in the terminal.
func (u *UI) runTask(all []taskDef, t taskDef) {
	list, err := order(all, t)
	if err != nil {
		u.status(err.Error(), msgBad)
		return
	}
	if tab := u.curTab(); tab != nil && tab.path != "" && tab.dirty() && tab.nb == nil {
		u.saveTab(tab, true) // the tools read the file from the disk
	}
	cmd := u.termIsCmd()
	sh := shellFor(cmd)
	v := u.cfgVarsNow()
	var lines []string
	for _, x := range list {
		lines = append(lines, x.line(v, sh, cmd))
	}
	line := chain(lines, cmd)
	if line == "" {
		u.status(trf("タスク「%s」には実行するコマンドがありません", t.Label), msgBad)
		return
	}
	u.status(trf("タスク「%s」を実行します", t.Label), msgNormal)
	u.runInTerminal(line)
}

// noTasks says there is nothing to run.
func (u *UI) noTasks(err error) bool {
	switch {
	case err != nil:
		u.status(err.Error(), msgBad)
	case u.gen.root == "":
		u.status(tr("タスクを使うにはフォルダーを開いてください"), msgNormal)
	default:
		return false
	}
	return true
}

// pickTaskToRun asks which task to run.
func (u *UI) pickTaskToRun() {
	all, err := u.loadTasks()
	if u.noTasks(err) {
		return
	}
	if len(all) == 0 {
		u.askConfirm(tr("このフォルダーには tasks.json がありません。雛形を作って開きますか？"), u.openTasksFile)
		return
	}
	var items []palItem
	for _, t := range all {
		t := t
		detail := t.Command
		if len(t.Args) > 0 {
			detail += " " + strings.Join(t.Args, " ")
		}
		if t.Group != "" {
			detail = "[" + t.Group + "] " + detail
		}
		items = append(items, palItem{label: t.Label, detail: detail, run: func(layout.Context) { u.runTask(all, t) }})
	}
	u.pickFrom(tr("実行するタスクを選んでください"), items)
}

// runBuildTask (Ctrl+Shift+B) runs the default build task; with several
// build tasks and no default it asks.
func (u *UI) runBuildTask() {
	all, err := u.loadTasks()
	if u.noTasks(err) {
		return
	}
	if len(all) == 0 {
		u.askConfirm(tr("このフォルダーには tasks.json がありません。雛形を作って開きますか？"), u.openTasksFile)
		return
	}
	var builds []taskDef
	for _, t := range all {
		if t.Group == "build" {
			if t.Default {
				u.runTask(all, t)
				return
			}
			builds = append(builds, t)
		}
	}
	switch len(builds) {
	case 0:
		u.pickTaskToRun() // no build task: any of them
	case 1:
		u.runTask(all, builds[0])
	default:
		var items []palItem
		for _, t := range builds {
			t := t
			items = append(items, palItem{label: t.Label, detail: t.Command, run: func(layout.Context) { u.runTask(all, t) }})
		}
		u.pickFrom(tr("ビルドタスクを選んでください"), items)
	}
}

// tasksTemplate is a first tasks.json for the active file's language.
func tasksTemplate(file string) string {
	ext := strings.ToLower(filepath.Ext(file))
	label, command, args := "echo", "echo", `"Edit .vscode/tasks.json"`
	switch ext {
	case ".cpp", ".cc", ".cxx":
		label, command, args = "build", "g++", `"-std=c++20", "-O2", "-o", "${fileDirname}/${fileBasenameNoExtension}.exe", "${file}"`
	case ".c":
		label, command, args = "build", "gcc", `"-O2", "-o", "${fileDirname}/${fileBasenameNoExtension}.exe", "${file}"`
	case ".go":
		label, command, args = "build", "go", `"build", "./..."`
	case ".rs":
		label, command, args = "build", "cargo", `"build"`
	case ".java":
		label, command, args = "build", "javac", `"-encoding", "UTF-8", "${file}"`
	case ".cs":
		label, command, args = "build", "dotnet", `"build"`
	case ".py":
		label, command, args = "run", "python", `"${file}"`
	case ".js":
		label, command, args = "run", "node", `"${file}"`
	}
	group := ""
	if label == "build" {
		group = `,
      "group": { "kind": "build", "isDefault": true }`
	}
	return `{
  // Radgin runs these in the terminal. Ctrl+Shift+B runs the default build task.
  "version": "2.0.0",
  "tasks": [
    {
      "label": "` + label + `",
      "type": "shell",
      "command": "` + command + `",
      "args": [` + args + `]` + group + `
    }
  ]
}
`
}

// openTasksFile opens .vscode/tasks.json, making it first if it is not there.
func (u *UI) openTasksFile() { u.openOrCreateConfig("tasks.json", tasksTemplate(u.cfgVarsNow().file)) }

// openOrCreateConfig opens .vscode/<name> in the open folder, writing
// template first when it does not exist.
func (u *UI) openOrCreateConfig(name, template string) {
	if u.gen.root == "" {
		u.status(tr("先にフォルダーを開いてください"), msgNormal)
		return
	}
	p := u.vscodeFile(name)
	if p == "" {
		dir := filepath.Join(u.gen.root, ".vscode")
		if err := os.MkdirAll(dir, 0o755); err != nil {
			u.status(err.Error(), msgBad)
			return
		}
		p = filepath.Join(dir, name)
		if err := os.WriteFile(p, []byte(template), 0o644); err != nil {
			u.status(err.Error(), msgBad)
			return
		}
		u.refreshDirOf(p)
	}
	u.openPath(p)
}
