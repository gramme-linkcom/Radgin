package main

import (
	"os"
	"path/filepath"
	"strings"

	"gioui.org/io/key"
	"gioui.org/layout"
	"gioui.org/unit"
	"gioui.org/widget"

	"radgin/core"
	"radgin/editor"
	"radgin/jupyter"
)

// ---------------------------------------------------------------- notebooks (.ipynb)
//
// A notebook tab, laid out like VS Code's: code and Markdown cells, each
// code cell with its outputs; a kernel chosen from the installed Jupyter
// kernels and the Python environments runs them.

const (
	cellIdle = iota
	cellQueued
	cellRunning
)

type nbCell struct {
	raw     map[string]any
	kind    string // code, markdown, raw
	ed      *editor.CodeEditor
	outs    []*jupyter.Output
	count   int // execution count, 0 when none
	state   int
	editing bool // a Markdown cell shows its source
	clearOn bool // clear_output(wait=True) pending
	display map[string]*jupyter.Output

	area                   int // tag for clicks on the cell
	bRun, bUp, bDown, bDel widget.Clickable
	bAddCode, bAddMd       widget.Clickable
	outTag                 int
}

type notebook struct {
	u        *UI
	path     string
	file     *jupyter.File
	cells    []*nbCell
	active   int
	ver      int
	savedVer int
	list     layout.List
	sbar     widget.Scrollbar
	heights  []int // each row's height when last drawn, 0 if never: the scrollbar's measure
	keys     int   // focus tag for the command mode
	lastD    bool
	lastD2   bool
	last0    bool
	scrollTo int // the cell to bring into view, or -1

	k        *jupyter.Kernel
	choice   string // kernel choice key
	kLabel   string
	kLang    string
	kState   string // "", 起動中, idle, busy, 停止
	starting bool
	pending  []*nbCell // to run once the kernel is up

	bKernel, bRunAll, bRestart, bInterrupt, bClear, bAddCode, bAddMd widget.Clickable
	vars                                                             nbVarsUI // gen_notebook_vars.go
	kMenu                                                            bool
	kAway                                                            int
	kBtns                                                            []widget.Clickable
	bEndCode, bEndMd                                                 widget.Clickable
}

func isNotebook(path string) bool { return strings.EqualFold(filepath.Ext(path), ".ipynb") }

func (nb *notebook) dirty() bool { return nb.ver != nb.savedVer }

func (nb *notebook) touch() {
	nb.ver++
	nb.u.stateDirty = true
}

func (u *UI) newCellEditor(nb *notebook, kind, text string) *editor.CodeEditor {
	e := editor.NewCodeEditor(u.f)
	e.FontSize = unit.Sp(u.cfg.FontSize)
	switch kind {
	case "markdown":
		e.Lang = editor.LangMarkdown
	case "raw":
		e.Lang = editor.LangPlain
	default:
		e.Lang = editor.LangFor("x" + nbLangExt(nb.kLang))
	}
	e.NoBreakpoints = true
	e.Fit = true
	e.NoLint = func() bool { return u.cfg.NoLiveCheck }
	e.LintSyntaxOnly = true // the other cells define names this one uses
	e.Snippets = func() []core.Snippet { return core.WithLibrary(u.cfg.Snippets) }
	e.SetText(text)
	e.OnChange = func() { nb.touch() }
	e.OnKey = func(gtx layout.Context, k key.Event) bool { return u.nbEditorKey(gtx, nb, e, k) }
	return e
}

func nbLangExt(lang string) string {
	switch strings.ToLower(lang) {
	case "", "python":
		return ".py"
	case "julia":
		return ".jl"
	case "r":
		return ".r"
	case "c++", "cpp":
		return ".cpp"
	case "javascript":
		return ".js"
	case "typescript":
		return ".ts"
	case "go":
		return ".go"
	case "rust":
		return ".rs"
	case "java":
		return ".java"
	}
	return "." + strings.ToLower(lang)
}

// loadNotebook opens a notebook from data (the file, or unsaved text).
func (u *UI) loadNotebook(path string, data []byte) (*genTab, error) {
	f, err := jupyter.Parse(data)
	if err != nil {
		return nil, err
	}
	nb := &notebook{u: u, path: path, file: f, scrollTo: -1}
	nb.list.Axis = layout.Vertical
	if md, ok := f.Raw["metadata"].(map[string]any); ok {
		if li, ok := md["language_info"].(map[string]any); ok {
			nb.kLang, _ = li["name"].(string)
		}
		if ks, ok := md["kernelspec"].(map[string]any); ok {
			if l, ok := ks["language"].(string); ok && l != "" {
				nb.kLang = l
			}
		}
	}
	for _, raw := range f.Cells {
		kind, _ := raw["cell_type"].(string)
		if kind == "" {
			kind = "code"
		}
		c := &nbCell{raw: raw, kind: kind}
		c.ed = u.newCellEditor(nb, kind, jupyter.SourceText(raw["source"]))
		if kind == "code" {
			if n, ok := raw["execution_count"].(float64); ok {
				c.count = int(n)
			}
			if os, ok := raw["outputs"].([]any); ok {
				for _, o := range os {
					if m, ok := o.(map[string]any); ok {
						c.outs = append(c.outs, jupyter.DecodeOutput(m))
					}
				}
			}
		}
		nb.cells = append(nb.cells, c)
	}
	if len(nb.cells) == 0 {
		nb.cells = append(nb.cells, u.newCell(nb, "code", ""))
	}
	t := u.newTab(path)
	t.nb = nb
	nb.autoChooseKernel()
	return t, nil
}

func (u *UI) newCell(nb *notebook, kind, text string) *nbCell {
	raw := map[string]any{"cell_type": kind, "metadata": map[string]any{}, "source": []any{}}
	if kind == "code" {
		raw["outputs"], raw["execution_count"] = []any{}, nil
	}
	if minor, _ := nb.file.Raw["nbformat_minor"].(float64); minor >= 5 || nb.file.Raw["nbformat_minor"] == 5 {
		raw["id"] = jupyter.NewID()[:8]
	}
	c := &nbCell{raw: raw, kind: kind, ed: u.newCellEditor(nb, kind, text)}
	if kind == "markdown" {
		c.editing = true
	}
	return c
}

// encode gives the notebook's JSON as it is now.
func (nb *notebook) encode() []byte {
	var cells []map[string]any
	for _, c := range nb.cells {
		raw := c.raw
		raw["cell_type"] = c.kind
		raw["source"] = jupyter.SplitSource(c.ed.Text())
		if c.kind == "code" {
			outs := []any{}
			for _, o := range c.outs {
				outs = append(outs, o.Raw)
			}
			raw["outputs"] = outs
			if c.count > 0 {
				raw["execution_count"] = c.count
			} else {
				raw["execution_count"] = nil
			}
		} else {
			delete(raw, "outputs")
			delete(raw, "execution_count")
		}
		cells = append(cells, raw)
	}
	return jupyter.Encode(nb.file.Raw, cells)
}

func (u *UI) saveNotebook(t *genTab, quiet bool) {
	nb := t.nb
	if t.path == "" {
		u.status(tr("ノートブックはエクスプローラーで .ipynb ファイルを作って開いてください"), msgBad)
		return
	}
	ver := nb.ver
	if err := os.WriteFile(t.path, nb.encode(), 0o644); err != nil {
		u.status(err.Error(), msgBad)
		return
	}
	nb.savedVer = ver
	u.refreshDirOf(t.path)
	u.stateDirty = true
	if !quiet {
		u.status(tr("保存しました"), msgNormal)
	}
}

func (nb *notebook) close() {
	jupyter.DropImages() // the open notebooks decode theirs again when drawn
	if nb.k != nil {
		nb.k.Shutdown()
		nb.k = nil
	}
}

func (nb *notebook) curEditor() *editor.CodeEditor {
	if nb.active < 0 || nb.active >= len(nb.cells) {
		nb.active = 0
	}
	return nb.cells[nb.active].ed
}
