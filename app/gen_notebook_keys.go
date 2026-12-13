package main

import (
	"net/url"
	"strings"

	"gioui.org/io/key"
	"gioui.org/layout"

	"radgin/editor"
	"radgin/jupyter"
)

// ---------------------------------------------------------------- keys

// nbEditorKey handles the notebook's keys while a cell is being edited.
func (u *UI) nbEditorKey(gtx layout.Context, nb *notebook, e *editor.CodeEditor, k key.Event) bool {
	i := nb.indexOf(e)
	if i < 0 {
		return false
	}
	c := nb.cells[i]
	shift, ctrl, alt := k.Modifiers.Contain(key.ModShift), k.Modifiers.Contain(key.ModShortcut), k.Modifiers.Contain(key.ModAlt)
	switch k.Name {
	case key.NameReturn, key.NameEnter:
		switch {
		case shift: // run, then go to the next cell (adding one at the end)
			u.runCell(nb, c)
			if i == len(nb.cells)-1 {
				u.insertCell(nb, i+1, "code")
			}
			nb.active = i + 1
			nb.focusActive(gtx, true)
			return true
		case ctrl:
			u.runCell(nb, c)
			if c.kind != "code" {
				nb.focusActive(gtx, false)
			}
			return true
		case alt:
			u.runCell(nb, c)
			u.insertCell(nb, i+1, "code")
			nb.active = i + 1
			nb.focusActive(gtx, true)
			return true
		}
	case key.NameEscape:
		if e.Completing() {
			return false
		}
		if c.kind == "markdown" {
			c.editing = false
		}
		gtx.Execute(key.FocusCmd{Tag: &nb.keys})
		return true
	}
	return false
}

func (nb *notebook) indexOf(e *editor.CodeEditor) int {
	for i, c := range nb.cells {
		if c.ed == e {
			return i
		}
	}
	return -1
}

// focusActive puts the keyboard on the active cell's editor (edit) or on
// the notebook (command mode).
func (nb *notebook) focusActive(gtx layout.Context, edit bool) {
	if nb.active < 0 || nb.active >= len(nb.cells) {
		return
	}
	c := nb.cells[nb.active]
	nb.scrollTo = nb.active
	if edit {
		if c.kind == "markdown" {
			c.editing = true
		}
		c.ed.Focus()
		return
	}
	gtx.Execute(key.FocusCmd{Tag: &nb.keys})
}

func (u *UI) insertCell(nb *notebook, at int, kind string) {
	at = min(max(at, 0), len(nb.cells))
	c := u.newCell(nb, kind, "")
	nb.cells = append(nb.cells, nil)
	copy(nb.cells[at+1:], nb.cells[at:])
	nb.cells[at] = c
	nb.active = at
	nb.touch()
}

func (u *UI) deleteCell(nb *notebook, i int) {
	if i < 0 || i >= len(nb.cells) {
		return
	}
	nb.cells = append(nb.cells[:i], nb.cells[i+1:]...)
	if len(nb.cells) == 0 {
		nb.cells = append(nb.cells, u.newCell(nb, "code", ""))
	}
	nb.active = min(i, len(nb.cells)-1)
	nb.touch()
}

func (u *UI) moveCell(nb *notebook, i, d int) {
	j := i + d
	if i < 0 || j < 0 || i >= len(nb.cells) || j >= len(nb.cells) {
		return
	}
	nb.cells[i], nb.cells[j] = nb.cells[j], nb.cells[i]
	nb.active = j
	nb.touch()
}

func (u *UI) setCellKind(nb *notebook, i int, kind string) {
	c := nb.cells[i]
	if c.kind == kind {
		return
	}
	c.kind = kind
	text := c.ed.Text()
	c.ed = u.newCellEditor(nb, kind, text)
	c.outs, c.count = nil, 0
	c.editing = false
	nb.touch()
}

// nbCommandKeys: the command mode (no cell editor focused), as in Jupyter.
func (u *UI) nbCommandKeys(gtx layout.Context, nb *notebook) {
	tag := &nb.keys
	for {
		ev, ok := gtx.Event(
			key.Filter{Focus: tag, Name: key.NameReturn, Optional: key.ModShift | key.ModShortcut | key.ModAlt},
			key.Filter{Focus: tag, Name: key.NameEnter, Optional: key.ModShift | key.ModShortcut},
			key.Filter{Focus: tag, Name: key.NameUpArrow},
			key.Filter{Focus: tag, Name: key.NameDownArrow},
			key.Filter{Focus: tag, Name: "A"}, key.Filter{Focus: tag, Name: "B"},
			key.Filter{Focus: tag, Name: "D"}, key.Filter{Focus: tag, Name: "M"},
			key.Filter{Focus: tag, Name: "Y"}, key.Filter{Focus: tag, Name: "J"},
			key.Filter{Focus: tag, Name: "K"}, key.Filter{Focus: tag, Name: "I"},
			key.Filter{Focus: tag, Name: "0"},
		)
		if !ok {
			break
		}
		k, ok := ev.(key.Event)
		if !ok || k.State != key.Press {
			continue
		}
		i := nb.active
		dd := false
		switch k.Name {
		case key.NameReturn, key.NameEnter:
			switch {
			case k.Modifiers.Contain(key.ModShift):
				u.runCell(nb, nb.cells[i])
				if i == len(nb.cells)-1 {
					u.insertCell(nb, i+1, "code")
					nb.active = i + 1
					nb.focusActive(gtx, true)
				} else {
					nb.active = i + 1
					nb.scrollTo = nb.active
				}
			case k.Modifiers.Contain(key.ModShortcut):
				u.runCell(nb, nb.cells[i])
			default:
				nb.focusActive(gtx, true)
			}
		case key.NameUpArrow, "K":
			nb.active = max(i-1, 0)
			nb.scrollTo = nb.active
		case key.NameDownArrow, "J":
			nb.active = min(i+1, len(nb.cells)-1)
			nb.scrollTo = nb.active
		case "A":
			u.insertCell(nb, i, "code")
		case "B":
			u.insertCell(nb, i+1, "code")
		case "D":
			if nb.lastD {
				u.deleteCell(nb, i)
			} else {
				dd = true
			}
		case "M":
			u.setCellKind(nb, i, "markdown")
		case "Y":
			u.setCellKind(nb, i, "code")
		case "I":
			if nb.lastD2 && nb.k != nil {
				nb.k.Interrupt()
			} else {
				nb.lastD2 = true
				continue
			}
		case "0":
			if nb.last0 {
				u.restartKernel(nb)
			} else {
				nb.last0 = true
				continue
			}
		}
		nb.lastD = dd
		nb.lastD2, nb.last0 = false, false
	}
}

// newNotebook asks where to save a new notebook and opens it.
func (u *UI) newNotebook() {
	go func() {
		wc, err := u.expl.CreateFile("Untitled.ipynb")
		if err != nil {
			return
		}
		_, err = wc.Write(jupyter.NewNotebookJSON())
		wc.Close()
		name := ""
		if f, ok := wc.(interface{ Name() string }); ok {
			name = f.Name()
		}
		u.post(func() {
			if err != nil || name == "" {
				if err != nil {
					u.status(err.Error(), msgBad)
				}
				return
			}
			u.refreshDirOf(name)
			u.openPath(name)
		})
	}()
}

// nbKernelErr puts why the kernel could not start or stopped into the first
// of cells (else the active cell) as an error output, where all of it can be
// read and copied; the status bar has room for only a part.
func (u *UI) nbKernelErr(nb *notebook, cells []*nbCell, err error) {
	var c *nbCell
	if len(cells) > 0 {
		c = cells[0]
	} else if nb.active >= 0 && nb.active < len(nb.cells) {
		c = nb.cells[nb.active]
	}
	if c == nil {
		return
	}
	msg := tr("[Radgin] カーネルのエラー:\n") + strings.TrimSpace(err.Error()) + "\n"
	if strings.Contains(err.Error(), "No module named") && strings.Contains(err.Error(), "ipykernel") {
		msg += tr("\nこの Python には ipykernel が入っていません。ターミナルで次を実行してください:\n  python -m pip install ipykernel\n")
	}
	c.outs = append(c.outs, jupyter.DecodeOutput(map[string]any{"output_type": "stream", "name": "stderr", "text": msg}))
	nb.touch()
}

// remoteChoice is a kernel on a Jupyter server.
func remoteChoice(server string) kernelChoice {
	label := server
	if u, err := url.Parse(server); err == nil && u.Host != "" {
		label = u.Host
	}
	return kernelChoice{key: "remote:" + server, label: tr("リモート: ") + label, detail: tr("Jupyter サーバー（既定のカーネル）"), lang: "python"}
}

// rememberRemote keeps the server at the top of the list (five at most).
func (u *UI) rememberRemote(s string) {
	out := []string{s}
	for _, x := range u.S.Remotes {
		if x != s && len(out) < 5 {
			out = append(out, x)
		}
	}
	u.S.Remotes = out
	u.stateDirty = true
}
