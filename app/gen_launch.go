package main

import (
	"encoding/json"
	"errors"
	"os"
	"strings"

	"gioui.org/layout"

	"radgin/core"
	"radgin/dap"
)

// ---------------------------------------------------------------- launch.json
//
// The configurations of .vscode/launch.json add arguments, a working folder and
// environment variables to F5. The file being debugged is still the active one:
// "program" is not read. A configuration is used for the files of its language
// (python/debugpy, cppdbg/lldb, go, java): the one chosen with "起動構成を選ぶ", else
// the first of that language.

type launchCfg struct {
	Name string
	Type string
	Lang string // the dap language: python, cpp, go, java, "" for others
	Args []string
	Cwd  string
	Env  map[string]string
}

func launchLang(typ string) string {
	switch strings.ToLower(typ) {
	case "python", "debugpy":
		return "python"
	case "cppdbg", "cppvsdbg", "lldb", "gdb", "cdb", "cppdebug":
		return "cpp"
	case "go", "delve":
		return "go"
	case "java":
		return "java"
	}
	return ""
}

func parseLaunch(data []byte) ([]launchCfg, error) {
	var f struct {
		Configurations []struct {
			Name string            `json:"name"`
			Type string            `json:"type"`
			Args json.RawMessage   `json:"args"`
			Cwd  string            `json:"cwd"`
			Env  map[string]string `json:"env"`
		} `json:"configurations"`
	}
	if err := json.Unmarshal(core.StripJSONC(data), &f); err != nil {
		return nil, errors.New(tr("launch.json を読めません: ") + err.Error())
	}
	var out []launchCfg
	for _, c := range f.Configurations {
		if c.Name == "" {
			continue
		}
		l := launchCfg{Name: c.Name, Type: c.Type, Lang: launchLang(c.Type), Cwd: c.Cwd, Env: c.Env}
		var args []json.RawMessage
		if json.Unmarshal(c.Args, &args) == nil {
			for _, a := range args {
				l.Args = append(l.Args, jstr(a))
			}
		} else if s := jstr(c.Args); s != "" {
			l.Args = strings.Fields(s) // "args": "a b" as one string
		}
		out = append(out, l)
	}
	return out, nil
}

func (u *UI) launchConfigs() ([]launchCfg, error) {
	p := u.vscodeFile("launch.json")
	if p == "" {
		return nil, nil
	}
	b, err := os.ReadFile(p)
	if err != nil {
		return nil, err
	}
	return parseLaunch(b)
}

// chooseLaunch is the configuration F5 uses for a file of language lang.
func chooseLaunch(cfgs []launchCfg, lang, selected string) (launchCfg, bool) {
	for _, c := range cfgs {
		if c.Name == selected && c.Lang == lang {
			return c, true
		}
	}
	for _, c := range cfgs {
		if c.Lang == lang {
			return c, true
		}
	}
	return launchCfg{}, false
}

// launchOptions gives the options for debugging file, and the name of the
// configuration they came from ("" when there is none).
func (u *UI) launchOptions(lang, file string) (dap.Options, string) {
	cfgs, err := u.launchConfigs()
	if err != nil {
		u.dbgLog("stderr", err.Error()+"\n")
		return dap.Options{}, ""
	}
	c, ok := chooseLaunch(cfgs, lang, u.S.Launch)
	if !ok {
		return dap.Options{}, ""
	}
	v := cfgVars{root: u.gen.root, file: file}
	opt := dap.Options{Cwd: v.expand(c.Cwd)}
	for _, a := range c.Args {
		opt.Args = append(opt.Args, v.expand(a))
	}
	if len(c.Env) > 0 {
		opt.Env = map[string]string{}
		for k, val := range c.Env {
			opt.Env[k] = v.expand(val)
		}
	}
	return opt, c.Name
}

// pickLaunch asks which configuration to use.
func (u *UI) pickLaunch() {
	cfgs, err := u.launchConfigs()
	switch {
	case err != nil:
		u.status(err.Error(), msgBad)
		return
	case u.gen.root == "":
		u.status(tr("起動構成を使うにはフォルダーを開いてください"), msgNormal)
		return
	case len(cfgs) == 0:
		u.askConfirm(tr("このフォルダーには launch.json（または構成）がありません。雛形を作って開きますか？"), u.openLaunchFile)
		return
	}
	var items []palItem
	for _, c := range cfgs {
		c := c
		detail := c.Type
		if c.Lang == "" {
			detail += tr("（Radgin では使われません）")
		}
		if c.Name == u.S.Launch {
			detail += tr("  ✓ 選択中")
		}
		items = append(items, palItem{label: c.Name, detail: detail, run: func(layout.Context) {
			u.S.Launch = c.Name
			u.stateDirty = true
			u.status(tr("F5 の起動構成: ")+c.Name, msgNormal)
		}})
	}
	u.pickFrom(tr("F5 で使う起動構成を選んでください"), items)
}

const launchTemplate = `{
  // F5 adds these to the debug run of the active file. "program" is not read.
  "version": "0.2.0",
  "configurations": [
    {
      "name": "Debug with arguments",
      "type": "python",
      "request": "launch",
      "args": ["--example"],
      "cwd": "${fileDirname}",
      "env": { "EXAMPLE": "1" }
    }
  ]
}
`

func (u *UI) openLaunchFile() {
	t := launchTemplate
	if f := u.cfgVarsNow().file; f != "" {
		typ := map[string]string{"python": "python", "cpp": "cppdbg", "go": "go", "java": "java"}[dap.Lang(f)]
		if typ != "" {
			t = strings.Replace(t, `"type": "python"`, `"type": "`+typ+`"`, 1)
		}
	}
	u.openOrCreateConfig("launch.json", t)
}
