package main

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
)

// ---------------------------------------------------------------- ${variables}
//
// tasks.json and launch.json (the VS Code files, read from .vscode/) write
// paths with variables: ${workspaceFolder}, ${file}, ${fileBasename} ...

type cfgVars struct {
	root string // the folder that is open
	file string // the file the run is about ("" when there is none)
}

var varRe = regexp.MustCompile(`\$\{([^}]*)\}`)

// expand replaces the variables it knows; others stay as they are.
func (v cfgVars) expand(s string) string {
	if !strings.Contains(s, "${") {
		return s
	}
	return varRe.ReplaceAllStringFunc(s, func(m string) string {
		name := m[2 : len(m)-1]
		if strings.HasPrefix(name, "env:") {
			return os.Getenv(name[4:])
		}
		file := v.file
		base := filepath.Base(file)
		ext := filepath.Ext(file)
		switch name {
		case "workspaceFolder", "workspaceRoot":
			return v.root
		case "workspaceFolderBasename":
			return filepath.Base(v.root)
		case "file":
			return file
		case "fileBasename":
			return base
		case "fileBasenameNoExtension":
			return strings.TrimSuffix(base, ext)
		case "fileExtname":
			return ext
		case "fileDirname":
			return filepath.Dir(file)
		case "fileDirnameBasename":
			return filepath.Base(filepath.Dir(file))
		case "relativeFile":
			if r, err := filepath.Rel(v.root, file); err == nil && file != "" {
				return r
			}
			return file
		case "relativeFileDirname":
			if r, err := filepath.Rel(v.root, filepath.Dir(file)); err == nil && file != "" {
				return r
			}
			return filepath.Dir(file)
		case "cwd":
			wd, _ := os.Getwd()
			return wd
		case "pathSeparator", "/":
			return string(filepath.Separator)
		}
		return m
	})
}

// vscodeFile finds .vscode/<name> (else .radgin/<name>) in the open folder.
func (u *UI) vscodeFile(name string) string {
	if u.gen.root == "" {
		return ""
	}
	for _, d := range []string{".vscode", ".radgin"} {
		p := filepath.Join(u.gen.root, d, name)
		if st, err := os.Stat(p); err == nil && !st.IsDir() {
			return p
		}
	}
	return ""
}
