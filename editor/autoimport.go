package editor

import (
	"unicode"

	"radgin/sense"
)

// ---------------------------------------------------------------- imports that follow a completion
//
// Confirming "vector" after "std::" puts #include <vector> at the top of
// the file when it is not there; the same for "Scanner" in Java, "deque" in
// Python, and so on (the tables are in sense/imports.go). The two edits are
// one step of undo.

// importFor is the import the name at [start, caret) needs, if any.
func (e *CodeEditor) importFor(name string, start int) (sense.ImportFix, bool) {
	if e.NoAutoImport || name == "" {
		return sense.ImportFix{}, false
	}
	rs := []rune(name)
	if !unicode.IsLetter(rs[0]) && rs[0] != '_' {
		return sense.ImportFix{}, false
	}
	qual := ""
	switch {
	case start >= 5 && e.Buf.str(start-5, start) == "std::":
		qual = "std::"
	case start >= 1 && e.at(start-1) == '.', start >= 2 && e.Buf.str(start-2, start) == "::":
		return sense.ImportFix{}, false // a member of something: it needs nothing of its own
	}
	return sense.FixImport(e.Language().Name, e.Buf.runes(), name, qual)
}

// insertImport puts an import in the file, keeping the caret where it was
// in the text. The step of undo is the one already begun.
func (e *CodeEditor) insertImport(f sense.ImportFix) {
	rs := []rune(f.Text)
	e.apply(f.At, f.At, rs)
	if f.At <= e.caret {
		e.caret += len(rs)
	}
	e.anchor = e.caret
	e.changed()
}

// AddImportAtCaret adds the import that the name at the caret needs (the
// quick fix): std::vector without <vector>, Scanner without its import.
// desc is the line that went in; ok is false when nothing is missing.
func (e *CodeEditor) AddImportAtCaret() (desc string, ok bool) {
	end := e.caret
	for end < e.Buf.Len() && isIdent(e.at(end)) {
		end++
	}
	start := end
	for start > 0 && isIdent(e.at(start-1)) {
		start--
	}
	f, ok := e.importFor(e.Buf.str(start, end), start)
	if !ok {
		return "", false
	}
	e.pushUndo("other", start)
	e.insertImport(f)
	return f.Desc, true
}
