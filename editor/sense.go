package editor

import (
	"radgin/i18n"
	"strings"
	"time"
	"unicode"

	"gioui.org/layout"
	"gioui.org/op"

	"radgin/cxx"
	"radgin/sense"
)

// ---------------------------------------------------------------- sense
//
// Completion and lint for the languages other than C/C++ (package sense):
// the text is read again when it changes and completion or the lint asks;
// nothing runs in the background.

// senseMax: larger files go without (the analysis reads the whole text).
const senseMax = 512 << 10

// lintWait: the lint waits for the typing to pause.
const lintWait = 400 * time.Millisecond

func (e *CodeEditor) senseSpec() *sense.Spec {
	if e.isCxx() || e.Buf.Len() > senseMax {
		return nil
	}
	return sense.For(e.Language().Name)
}

// senseResult analyses the text if it changed since the last time.
func (e *CodeEditor) senseResult() *sense.Result {
	sp := e.senseSpec()
	if sp == nil {
		e.sense = nil
		return nil
	}
	stale := e.sense == nil || e.senseVer != e.Buf.Version || e.senseSp != sp
	var src []rune
	if stale {
		src = e.Buf.runes()
	}
	if sp.Name == "C#" && e.FilePath != nil {
		if stale {
			sense.NoteScript(e.FilePath(), src) // the DLLs of its #r lines
		}
		sense.UseProject(e.FilePath()) // the types of the project's DLLs
	}
	if stale {
		e.sense, e.senseVer, e.senseSp = sense.Analyze(sp, src), e.Buf.Version, sp
	}
	return e.sense
}

// updateLint refreshes the lint marks once the text has stopped changing.
func (e *CodeEditor) updateLint(gtx layout.Context) {
	sp := e.senseSpec()
	if sp == nil || e.NoLint != nil && e.NoLint() || sp != e.senseSp && e.lintVer >= 0 {
		// off, or another language now (a file saved under a new name)
		e.lint, e.lintVer = nil, -1
		if sp == nil || e.NoLint != nil && e.NoLint() {
			return
		}
	}
	v := e.Buf.Version
	if e.lintVer == v {
		return
	}
	if e.lintSeen != v {
		e.lintSeen, e.lintAt = v, gtx.Now
	}
	// the first marks of a file come at once; later ones when typing pauses
	if e.lintVer >= 0 {
		if at := e.lintAt.Add(lintWait); gtx.Now.Before(at) {
			gtx.Execute(op.InvalidateCmd{At: at})
			return
		}
	}
	r := e.senseResult()
	e.lint = e.lint[:0]
	for _, d := range r.Diags {
		if (e.LintSyntaxOnly || e.namesChecked) && !d.Error {
			continue
		}
		sev := "warning"
		if d.Error {
			sev = "error"
		}
		e.lint = append(e.lint, diagLine{line: d.Line, col: d.Col, sev: sev, msg: d.Msg})
	}
	e.lintVer = v
}

func compKind(k sense.SymKind) int {
	switch k {
	case sense.KFunc:
		return CompFunc
	case sense.KMethod:
		return CompMethod
	case sense.KField:
		return CompField
	case sense.KClass, sense.KType, sense.KModule:
		return CompType
	case sense.KKeyword:
		return CompKeyword
	}
	return CompVar
}

func compItems(items []sense.Item) []CompItem {
	out := make([]CompItem, 0, len(items))
	for _, it := range items {
		out = append(out, CompItem{Label: it.Label, Detail: it.Detail, Kind: compKind(it.Kind)})
	}
	return out
}

// annotationItems: SuppressWarnings brings its argument along.
func annotationItems(items []sense.Item) []CompItem {
	out := compItems(items)
	for i := range out {
		if out[i].Label == "SuppressWarnings" {
			out[i].Body = `SuppressWarnings("${unchecked}")`
		}
	}
	return out
}

// senseMember: the caret follows "something." in a language sense knows.
func (e *CodeEditor) senseMember(start int) bool {
	return start > 0 && e.at(start-1) == '.' && !unicode.IsDigit(e.at(start-2)) ||
		start > 1 && e.at(start-1) == ':' && e.at(start-2) == ':' // Rust Vec::new
}

// senseWords: the names for prefix, then the other words in the document.
func (e *CodeEditor) senseWords(r *sense.Result, prefix string) []CompItem {
	items := compItems(r.Complete(e.Buf.runes(), e.caret, prefix))
	if prefix == "" {
		return items
	}
	items = append(e.snippetItems(prefix), items...)
	seen := map[string]bool{prefix: true}
	for _, it := range items {
		seen[it.Label] = true
	}
	if !e.NoAutoImport {
		// library names that are not imported yet: confirming one imports it
		for _, it := range compItems(sense.ImportItems(e.Language().Name, e.Buf.runes(), prefix)) {
			if !seen[it.Label] {
				seen[it.Label] = true
				items = append(items, it)
			}
		}
	}
	for _, w := range e.docWords() {
		if !seen[w] && len(w) >= len(prefix) && w[:len(prefix)] == prefix {
			seen[w] = true
			items = append(items, CompItem{Label: w, Kind: CompWord})
		}
	}
	return items
}

// senseMembers: what may follow the '.' before start.
func (e *CodeEditor) senseMembers(r *sense.Result, start int, prefix string) []CompItem {
	dot := start - 1
	if e.at(dot) == ':' {
		dot-- // ::
	}
	items, _ := r.Members(e.Buf.runes(), dot, prefix)
	return compItems(items)
}

// ---------------------------------------------------------------- the memory of arrays

// memSpec is the language whose memory estimate the hover can show (C/C++
// have theirs in the code analysis).
func (e *CodeEditor) memSpec() *sense.Spec { return e.senseSpec() }

// memHover is the hover of a variable holding an array, for the languages
// other than C/C++: how much memory it takes.
func (e *CodeEditor) memHover(off int) *cxx.Hover {
	sp := e.memSpec()
	if sp == nil {
		return nil
	}
	var hv *cxx.Hover
	if r := e.senseResult(); r != nil {
		if hi, ok := r.Hover(e.Buf.runes(), off); ok {
			hv = &cxx.Hover{Kind: hi.Kind, Title: hi.Title, Lines: hi.Lines, Doc: hi.Doc}
		}
	}
	if mi, ok := sense.Memory(sp, e.Buf.runes(), off); ok {
		if hv == nil {
			hv = &cxx.Hover{Kind: i18n.T("変数"), Title: mi.Title}
		}
		hv.Doc = strings.TrimSpace(hv.Doc + "\n" + mi.Note)
	}
	return hv
}

// memNote is the memory line added to a language server's hover.
func (e *CodeEditor) memNote(off int) string {
	if e.analyze() {
		return cxx.MemoryNote(e.Buf.runes(), off)
	}
	if sp := e.memSpec(); sp != nil {
		if mi, ok := sense.Memory(sp, e.Buf.runes(), off); ok {
			return mi.Note
		}
	}
	return ""
}
