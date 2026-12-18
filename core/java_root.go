package core

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
)

var javaPkgDecl = regexp.MustCompile(`(?m)^\s*package\s+([\w.]+)\s*;`)

// JavaSourceRoot is the folder a Java file's package starts from: for
// week25/app/Main.java with "package week25.app;" it is the folder holding
// week25, so javac finds week25.model.Person in week25/model. A file with no
// package, or not in its package's folders, has its own folder.
func JavaSourceRoot(file string) string {
	dir := filepath.Dir(file)
	b, err := os.ReadFile(file)
	if err != nil {
		return dir
	}
	m := javaPkgDecl.FindSubmatch(b)
	if m == nil {
		return dir
	}
	root := dir
	parts := strings.Split(string(m[1]), ".")
	for i := len(parts) - 1; i >= 0; i-- {
		if !strings.EqualFold(filepath.Base(root), parts[i]) {
			return dir
		}
		root = filepath.Dir(root)
	}
	return root
}
