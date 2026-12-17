package main

import (
	"time"

	"gioui.org/io/event"
	"gioui.org/io/key"
	"gioui.org/layout"
	"gioui.org/op"
)

// The keys that work everywhere in the window (save, open, the palette, zoom,
// running, the panels...). They are read before the editors, so a key taken
// here never reaches a focused widget.

func (u *UI) globalKeys(gtx layout.Context) {
	filters := []event.Filter{
		key.Filter{Name: "S", Required: key.ModShortcut, Optional: key.ModShift},
		key.Filter{Name: "O", Required: key.ModShortcut, Optional: key.ModShift},
		key.Filter{Name: "N", Required: key.ModShortcut},
		key.Filter{Name: "W", Required: key.ModShortcut},
		key.Filter{Name: "\\", Required: key.ModShortcut},
		key.Filter{Name: "V", Required: key.ModShortcut | key.ModShift},
		key.Filter{Name: key.NameTab, Required: key.ModShortcut, Optional: key.ModShift},
		key.Filter{Name: "F", Required: key.ModShortcut, Optional: key.ModShift},
		key.Filter{Name: "P", Required: key.ModShortcut, Optional: key.ModShift},
		key.Filter{Name: "G", Required: key.ModShortcut},
		key.Filter{Name: "T", Required: key.ModShortcut},
		key.Filter{Name: key.NameF2},
		key.Filter{Name: key.NameF12, Required: key.ModShift},
		key.Filter{Name: key.NameF1}, // the command palette, as in VS Code
		key.Filter{Name: "B", Required: key.ModShortcut | key.ModShift},
		key.Filter{Name: "F", Required: key.ModShift | key.ModAlt},
		key.Filter{Name: ".", Required: key.ModShortcut},
		key.Filter{Name: "C", Required: key.ModShortcut | key.ModShift},
		key.Filter{Name: "H", Required: key.ModShortcut},
		key.Filter{Name: key.NameF3, Optional: key.ModShift},
		key.Filter{Name: key.NameF5, Optional: key.ModShift | key.ModShortcut},
		key.Filter{Name: key.NameF6},
		key.Filter{Name: key.NameF7},
		key.Filter{Name: key.NameF8},
		key.Filter{Name: key.NameF9},
		key.Filter{Name: key.NameF10},
		key.Filter{Name: key.NameF11, Optional: key.ModShift},
		key.Filter{Name: "`", Required: key.ModShortcut, Optional: key.ModShift},
	}
	// Keys go to the first handler asking for them, and this runs before the
	// editors: leave Esc to the editor while it has a list or hint to close.
	// A notebook's cell editor takes Esc itself: it leaves the cell.
	inCell := false
	if t := u.curTab(); t != nil && t.nb != nil {
		inCell = t.nb.curEditor() != nil && t.nb.curEditor().Focused()
	}
	if ed := u.cur(); ed == nil || !ed.WantsEscape() && !inCell || u.settingsOpen || u.confirm != nil || u.about.open || u.gen.tabDrag.moved || u.pal.open {
		filters = append(filters, key.Filter{Name: key.NameEscape})
	}
	// Alt+←: back from a jump to a definition, only from the code (the
	// terminal has its own use for it)
	if ed := u.cur(); u.mode == modeGen && ed != nil && ed.Focused() {
		if len(u.jumps) > 0 {
			filters = append(filters, key.Filter{Name: key.NameLeftArrow, Required: key.ModAlt})
		}
		if len(u.fwd) > 0 {
			filters = append(filters, key.Filter{Name: key.NameRightArrow, Required: key.ModAlt})
		}
	}
	// Ctrl+K starts a chord (Ctrl+K Z: Zen mode, Ctrl+K Q: the last edit); only
	// while one is pending do Z and Q belong to it, so Ctrl+Z stays undo
	if ed := u.cur(); ed != nil && ed.Focused() {
		filters = append(filters, key.Filter{Name: "K", Required: key.ModShortcut})
	}
	if time.Since(u.chordAt) < 2*time.Second {
		filters = append(filters, key.Filter{Name: "Z", Optional: key.ModShortcut}, key.Filter{Name: "Q", Optional: key.ModShortcut})
	}
	filters = append(filters,
		key.Filter{Name: "=", Required: key.ModShortcut, Optional: key.ModShift},
		key.Filter{Name: "+", Required: key.ModShortcut, Optional: key.ModShift},
		key.Filter{Name: ";", Required: key.ModShortcut | key.ModShift},
		key.Filter{Name: "-", Required: key.ModShortcut},
		key.Filter{Name: "0", Required: key.ModShortcut},
		key.Filter{Name: key.NameF8, Required: key.ModAlt, Optional: key.ModShift},
		key.Filter{Name: "P", Required: key.ModShortcut | key.ModAlt},
		key.Filter{Name: "M", Required: key.ModShortcut | key.ModShift})
	// Page Up/Down scroll the PDF under the pointer, even while the focus is
	// in the code beside it
	hovered := u.pdfHover
	u.pdfHover = nil // the PDF sets it again as it is drawn
	if hovered != nil {
		filters = append(filters, key.Filter{Name: key.NamePageUp}, key.Filter{Name: key.NamePageDown})
	}
	for {
		ev, ok := gtx.Event(filters...)
		if !ok {
			break
		}
		k, ok := ev.(key.Event)
		if !ok || k.State != key.Press {
			continue
		}
		if hovered != nil && (k.Name == key.NamePageUp || k.Name == key.NamePageDown) && k.Modifiers == 0 {
			page := max(hovered.viewH*9/10, 1)
			if k.Name == key.NamePageUp {
				page = -page
			}
			hovered.scrollBy(page)
			gtx.Execute(op.InvalidateCmd{})
			continue
		}
		if time.Since(u.chordAt) < 2*time.Second && (k.Name == "Z" || k.Name == "Q") {
			u.chordAt = time.Time{}
			if ed := u.cur(); ed != nil {
				ed.MuteText(300 * time.Millisecond) // the letter itself must not be typed
			}
			if k.Name == "Z" {
				u.toggleZen()
			} else {
				u.goLastEdit()
			}
			continue
		}
		if k.Name == "K" {
			u.chordAt = time.Now()
			u.status(tr("Ctrl+K を押しました — Z: Zen モード、Q: 最後の編集位置"), msgNormal)
			continue
		}
		switch {
		case k.Name == "=" || k.Name == "+" || k.Name == ";":
			u.zoom(1)
			continue
		case k.Name == "-":
			u.zoom(-1)
			continue
		case k.Name == "0":
			u.zoom(0)
			continue
		}
		if k.Name == key.NameEscape && u.zen && !u.pal.open {
			u.zen = false
			continue
		}
		if k.Name == key.NameEscape && u.pal.open {
			u.pal.open = false
			if ed := u.cur(); ed != nil {
				gtx.Execute(key.FocusCmd{Tag: ed})
			}
			continue
		}
		if k.Name == "P" {
			if k.Modifiers.Contain(key.ModAlt) { // Ctrl+Alt+P
				if u.mode == modeGen {
					u.attachProcess()
				}
				continue
			}
			if k.Modifiers.Contain(key.ModShift) {
				u.openPalette(">")
			} else {
				u.openPalette("")
			}
			continue
		}
		if k.Name == key.NameF1 {
			u.openPalette(">")
			continue
		}
		if k.Name == key.NameF2 {
			u.openRename()
			continue
		}
		if k.Name == key.NameF12 {
			u.findRefs()
			continue
		}
		if k.Name == "B" && k.Modifiers.Contain(key.ModShift) {
			u.runBuildTask()
			continue
		}
		if k.Name == "F" && k.Modifiers.Contain(key.ModAlt) {
			u.formatCmd()
			continue
		}
		if k.Name == "." {
			u.quickFix()
			continue
		}
		if k.Name == "G" {
			u.openPalette(":")
			continue
		}
		if k.Name == "T" {
			u.openPalette("#")
			continue
		}
		if k.Name == key.NameEscape && u.gen.tabDrag.moved {
			u.gen.tabDrag = tabDrag{} // the dragged tab stays where it was
			continue
		}
		shift := k.Modifiers.Contain(key.ModShift)
		if k.Name == "`" {
			// Ctrl+@ (Ctrl+` on US keyboards): the terminal, as in VS Code
			if u.mode != modeGen {
				u.setMode(modeGen)
			}
			if shift {
				if s := u.newTerminal(""); s != nil {
					u.bottomTab = bottomTerminal
					gtx.Execute(key.FocusCmd{Tag: s})
				}
			} else {
				u.toggleTerminal(gtx)
			}
			continue
		}
		if u.settingsOpen || u.confirm != nil || u.about.open {
			if k.Name == key.NameEscape {
				u.settingsOpen, u.confirm, u.about.open = false, nil, false
			}
			continue
		}
		if k.Name == key.NameLeftArrow {
			u.jumpBack()
			continue
		}
		if k.Name == key.NameRightArrow {
			u.jumpForward()
			continue
		}
		if k.Name == key.NameF8 && k.Modifiers.Contain(key.ModAlt) {
			if k.Modifiers.Contain(key.ModShift) {
				u.nextProblem(-1)
			} else {
				u.nextProblem(1)
			}
			continue
		}
		if k.Name == "M" {
			u.showProblems()
			continue
		}
		if u.mode == modeGen {
			u.genKey(k)
			continue
		}
		switch k.Name {
		case "S":
			u.saveFile()
		case "O":
			u.openFile()
		case "N":
			u.newFile()
		case "F":
			if k.Modifiers.Contain(key.ModShift) && u.mode == modeGen {
				u.openSearch()
			} else {
				u.openFind(false)
			}
		case "C":
			u.copyForSubmit(gtx)
		case "H":
			u.openFind(true)
		case key.NameF3:
			u.findStep(shift)
		case key.NameF5:
			switch {
			case shift && u.dbg.active:
				go u.eng.DebugStop()
			case u.dbg.active:
				if u.dbg.paused {
					u.debugCmd("continue")
				}
			default:
				u.runTests(nil)
			}
		case key.NameF6:
			u.runCustom()
		case key.NameF7:
			u.build()
		case key.NameF8:
			if !u.dbg.active {
				u.startDebug(nil)
			}
		case key.NameF9:
			u.ed.ToggleBreakpointAtCaret()
		case key.NameF10:
			if u.dbg.paused {
				u.debugCmd("next")
			}
		case key.NameF11:
			if u.dbg.paused {
				if shift {
					u.debugCmd("finish")
				} else {
					u.debugCmd("step")
				}
			}
		case key.NameEscape:
			if u.find.open && !u.pickOpen && !u.dbgMenuOpen {
				u.closeFind()
			}
			u.dbgMenuOpen, u.pickOpen = false, false
			if u.wait != nil {
				u.wait = nil
				u.status(tr("コンテスト開始の待機をやめました"), msgNormal)
			}
		}
	}
}
