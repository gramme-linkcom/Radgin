package core

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"go/format"
	"os/exec"
	"path/filepath"
	"radgin/i18n"
	"strings"
	"time"
)

// ---------------------------------------------------------------- document formatting
//
// Go and JSON are formatted inside Radgin; the other languages use the
// formatter the language's own community uses, when it is installed and on the
// PATH (it is run once, on the text, and nothing is kept running).

// ErrNoFormatter: nothing can format this file (the tool is not installed, or
// the language has none).
var ErrNoFormatter error = i18n.Err(i18n.N("この種類のファイルを整形するツールがありません"))

const formatMaxBytes = 4 << 20

type formatter struct {
	exts []string
	cmd  string // the program, "" for one built in
	args func(name string) []string
	run  func(src []byte) ([]byte, error) // built in
}

var formatters = []formatter{
	{exts: []string{".go"}, run: func(src []byte) ([]byte, error) { return format.Source(src) }},
	{exts: []string{".json"}, run: formatJSON},
	{exts: []string{".c", ".h", ".cc", ".cpp", ".cxx", ".hpp", ".hh", ".hxx", ".java", ".cs"}, cmd: "clang-format",
		args: func(n string) []string { return []string{"--assume-filename=" + n} }},
	{exts: []string{".py", ".pyi"}, cmd: "ruff", args: func(n string) []string { return []string{"format", "--stdin-filename", n, "-"} }},
	{exts: []string{".py", ".pyi"}, cmd: "black", args: func(string) []string { return []string{"-q", "-"} }},
	{exts: []string{".rs"}, cmd: "rustfmt", args: func(string) []string { return []string{"--edition", "2021", "--emit", "stdout"} }},
	{exts: []string{".js", ".jsx", ".mjs", ".ts", ".tsx", ".css", ".scss", ".html", ".md", ".yaml", ".yml", ".vue"}, cmd: "prettier",
		args: func(n string) []string { return []string{"--stdin-filepath", n} }},
}

func formatJSON(src []byte) ([]byte, error) {
	var out bytes.Buffer
	if err := json.Indent(&out, src, "", "  "); err != nil {
		return nil, err
	}
	out.WriteByte('\n')
	return out.Bytes(), nil
}

// formatterFor is the first formatter for the file that can run.
func formatterFor(name string) (formatter, string, bool) {
	ext := strings.ToLower(filepath.Ext(name))
	for _, f := range formatters {
		ok := false
		for _, e := range f.exts {
			if e == ext {
				ok = true
				break
			}
		}
		if !ok {
			continue
		}
		if f.run != nil {
			return f, "", true
		}
		if p := lookTool(f.cmd); p != "" {
			return f, p, true
		}
	}
	return formatter{}, "", false
}

// CanFormat tells whether Format can do something for the file.
func CanFormat(name string) bool {
	_, _, ok := formatterFor(name)
	return ok
}

// FormatHint says what to install to format the file, for a message.
func FormatHint(name string) string {
	switch strings.ToLower(filepath.Ext(name)) {
	case ".c", ".h", ".cc", ".cpp", ".cxx", ".hpp", ".hh", ".hxx", ".java", ".cs":
		return "clang-format"
	case ".py", ".pyi":
		return "ruff か black"
	case ".rs":
		return "rustfmt"
	case ".js", ".jsx", ".mjs", ".ts", ".tsx", ".css", ".scss", ".html", ".md", ".yaml", ".yml", ".vue":
		return "prettier"
	}
	return ""
}

// Format returns the text of the file named name, formatted. It is
// ErrNoFormatter when there is nothing to format it with; any other error
// is the formatter's own message (a syntax error, say).
func Format(name, text string) (string, error) {
	if len(text) > formatMaxBytes {
		return "", errors.New(i18n.T("大きすぎて整形できません"))
	}
	f, path, ok := formatterFor(name)
	if !ok {
		return "", ErrNoFormatter
	}
	if f.run != nil {
		out, err := f.run([]byte(text))
		if err != nil {
			return "", err
		}
		return string(out), nil
	}
	ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, path, f.args(filepath.Base(name))...)
	cmd.Stdin = strings.NewReader(text)
	var out, errb bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &errb
	HideWindow(cmd)
	if err := cmd.Run(); err != nil {
		msg := strings.TrimSpace(errb.String())
		if msg == "" {
			msg = err.Error()
		}
		if i := strings.IndexByte(msg, '\n'); i > 0 {
			msg = msg[:i]
		}
		return "", errors.New(f.cmd + ": " + msg)
	}
	if out.Len() == 0 && len(text) > 0 {
		return "", errors.New(i18n.Tf("%s: 出力がありません", f.cmd))
	}
	return out.String(), nil
}
