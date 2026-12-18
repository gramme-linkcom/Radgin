package editor

import "radgin/sense"

// ---------------------------------------------------------------- F12: going to a definition

// JumpTo puts the caret at a 0-based line and rune column, bringing the
// line to the middle of the view when it is off screen.
func (e *CodeEditor) JumpTo(line, col int) {
	line = min(max(line, 0), e.Buf.lineCount()-1)
	st := e.Buf.lineStart(line)
	e.PlaceCaret(st + min(max(col, 0), e.Buf.lineEnd(line)-st))
	e.centerLine = line
}

// goDefinition asks for the definition of the name at the caret.
func (e *CodeEditor) goDefinition() {
	if e.Definition == nil {
		e.senseDefinition()
		return
	}
	l := e.Buf.lineOf(e.caret)
	e.Definition(e.Buf.String(), l, e.caret-e.Buf.lineStart(l))
}

// hasDefinition: F12 has somewhere to go, from a language server or from the
// built-in analysis.
func (e *CodeEditor) hasDefinition() bool {
	return e.Definition != nil || e.OpenDef != nil && e.senseSpec() != nil
}

// senseDefinition goes to the definition the built-in analysis finds.
func (e *CodeEditor) senseDefinition() {
	if e.OpenDef == nil {
		return
	}
	r := e.senseResult()
	if r == nil {
		return
	}
	src := e.Buf.runes()
	local, lok := r.Definition(src, e.caret)
	if ref, ok := r.Unresolved(src, e.caret); ok && e.Post != nil && e.FilePath != nil && e.FilePath() != "" {
		// defined in another file of the project (the import line is a last resort)
		sp, path, open := e.senseSpec(), e.FilePath(), e.OpenDef
		go func() {
			d, ok := sense.FindInProject(sp, path, ref)
			e.Post(func() {
				switch {
				case ok:
					open(d.Path, d.Line, d.Col)
				case lok:
					open(local.Path, local.Line, local.Col)
				}
			})
		}()
		return
	}
	if lok {
		e.OpenDef(local.Path, local.Line, local.Col)
	}
}
