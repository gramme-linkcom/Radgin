package main

import (
	"gioui.org/font"
	"image"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"

	"gioui.org/gesture"
	"gioui.org/io/key"
	"gioui.org/layout"
	"gioui.org/unit"
	"gioui.org/widget"
	"radgin/term"
)

// ---------------------------------------------------------------- integrated terminal
//
// The panel under the editor, as in VS Code: shells running in pseudo
// consoles (pty_windows.go), drawn from the emulator in term_vt.go.

type termSession struct {
	t      *term.VT
	p      *term.PTY
	shell  string
	exited atomic.Bool
	wake   atomic.Bool // a redraw is already asked for

	scroll int // lines scrolled back from the bottom
	// selection, in whole-text coordinates (row, column)
	selOn            bool
	selA, selB       image.Point // X column, Y row
	selecting        bool
	ime              []rune
	comp             key.Range
	focused          bool
	focusNext        bool // take the keys when next drawn (a path was dropped in)
	tab, bKill       widget.Clickable
	cellW            float32 // exact advance of one column (fractional: rounding would drift)
	lineH            int
	cellFor          termCellKey // what cellW and lineH were measured for
	prop             bool        // the font is not monospaced: each character is put on its own cell
	originX, originY int
	lastCols, rows   int
}

// termCellKey: the font and scale a cell was measured with. When either
// changes (the font is changed in the settings, or the window moves to a
// screen of another scale) the cell is measured again; with the old size the
// text drifted off its cells and ran into wide characters.
type termCellKey struct {
	f    font.Font
	sp   float32
	size unit.Sp
}

type termPanel struct {
	open      bool
	h         int // height in pixels (unset: a third of the window)
	shownH    int
	sessions  []*termSession
	cur       int
	bar       resizeBar // above the panel
	wheel     gesture.Scroll
	bNew      widget.Clickable
	bKill     widget.Clickable
	bHide     widget.Clickable
	bShell    widget.Clickable
	shellMenu bool
	shellAway int
	shellBtns [6]widget.Clickable
	win       image.Rectangle // where the panel is in the window, when last drawn
}

// termSize is the terminal's text size (設定 > ターミナルの文字の大きさ).
func (u *UI) termSize() unit.Sp {
	if n := u.cfg.TermFontSize; n > 0 {
		return unit.Sp(n)
	}
	return 13
}

// newTerminal starts a shell (the default when shell is "") and shows it.
func (u *UI) newTerminal(shell string) *termSession {
	tp := &u.term
	if shell == "" {
		shell = term.DefaultShells()[0]
	}
	dir := u.gen.root
	if dir == "" {
		dir, _ = os.UserHomeDir()
	}
	s := &termSession{t: term.NewVT(80, 24), shell: shell, comp: key.Range{Start: -1, End: -1}}
	p, err := term.StartPTY(shellCmdline(shell), dir, nil, 80, 24)
	if err != nil {
		u.status(tr("ターミナルを開けません: ")+err.Error(), msgBad)
		return nil
	}
	s.p = p
	s.t.Reply = func(b []byte) { go p.Write(b) }
	tp.sessions = append(tp.sessions, s)
	tp.cur = len(tp.sessions) - 1
	tp.open = true
	go func() {
		buf := make([]byte, 32<<10)
		for {
			n, err := p.Read(buf)
			if n > 0 {
				s.t.Write(buf[:n])
				logM.feed(buf[:n])
				if !s.wake.Swap(true) {
					u.w.Invalidate()
				}
			}
			if err != nil {
				return
			}
		}
	}()
	go u.watchCommands(s)
	go func() {
		p.Wait()
		s.exited.Store(true)
		u.post(func() { u.removeTerminal(s) })
	}()
	return s
}

func shellCmdline(shell string) string {
	q := shell
	if strings.ContainsRune(q, ' ') {
		q = `"` + q + `"`
	}
	switch strings.ToLower(strings.TrimSuffix(filepath.Base(shell), ".exe")) {
	case "powershell", "pwsh":
		return q + " -NoLogo"
	case "bash":
		return q + " --login -i"
	}
	return q
}

// runInTerminal types a command line into a terminal (a new one if needed)
// and shows it.
func (u *UI) runInTerminal(cmd string) {
	tp := &u.term
	var s *termSession
	if tp.cur >= 0 && tp.cur < len(tp.sessions) {
		s = tp.sessions[tp.cur]
	} else {
		s = u.newTerminal("")
	}
	if s == nil {
		return
	}
	tp.open = true
	u.bottomTab = bottomTerminal
	s.scroll = 0
	go s.p.Write([]byte(cmd + "\r"))
}

func (u *UI) removeTerminal(s *termSession) {
	tp := &u.term
	for i, x := range tp.sessions {
		if x == s {
			s.p.Close()
			tp.sessions = append(tp.sessions[:i], tp.sessions[i+1:]...)
			if tp.cur >= len(tp.sessions) {
				tp.cur = len(tp.sessions) - 1
			}
			break
		}
	}
	if len(tp.sessions) == 0 && u.bottomTab == bottomTerminal {
		tp.open = false
		if e := u.cur(); e != nil {
			e.Focus()
		}
	}
}

func (u *UI) closeAllTerminals() {
	for _, s := range u.term.sessions {
		s.p.Close()
	}
	u.term.sessions = nil
}

// toggleTerminal shows or hides the panel (Ctrl+@), opening a shell the
// first time.
func (u *UI) toggleTerminal(gtx layout.Context) {
	tp := &u.term
	if tp.open && u.bottomTab == bottomTerminal {
		tp.open = false
		if e := u.cur(); e != nil {
			e.Focus()
		}
		return
	}
	tp.open = true
	u.bottomTab = bottomTerminal
	if len(tp.sessions) == 0 {
		u.newTerminal("")
	}
	if s := u.curTerm(); s != nil {
		gtx.Execute(key.FocusCmd{Tag: s})
	}
}

func (u *UI) curTerm() *termSession {
	tp := &u.term
	if tp.cur < 0 || tp.cur >= len(tp.sessions) {
		return nil
	}
	return tp.sessions[tp.cur]
}
