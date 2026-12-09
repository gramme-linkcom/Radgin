package editor

import (
	"math/rand"
	"slices"
	"testing"
)

// Updating the line states after each edit gives the same states as lexing
// the whole text again.
func TestLexIncremental(t *testing.T) {
	for _, L := range []*LangDef{LangCpp, LangPy, LangGo} {
		rng := rand.New(rand.NewSource(2))
		pieces := []string{"/*", "*/", "\"\"\"", "'''", "`", "\"", "\n", "\n", "x = 1", "//", "#", " ", "\\"}
		e := NewCodeEditor(nil)
		e.Lang = L
		e.SetText("int a;\n/* c */\nx\n")
		e.ensureLex(0)
		for it := 0; it < 2000; it++ {
			a := rng.Intn(e.Buf.Len() + 1)
			b := min(e.Buf.Len(), a+rng.Intn(4))
			s := ""
			for k := rng.Intn(3); k > 0; k-- {
				s += pieces[rng.Intn(len(pieces))]
			}
			e.edit(a, b, s, "other")
			if rng.Intn(3) > 0 { // sometimes several edits between frames
				e.ensureLex(0)
			}
			if rng.Intn(10) == 0 {
				e.restore(&e.undo, &e.redo)
			}
			e.ensureLex(0)
			got := slices.Clone(e.lineStates)
			e.lexVer, e.lexInc = -1, false
			e.ensureLex(0)
			if !slices.Equal(got, e.lineStates) {
				t.Fatalf("%s edit %d: incremental %v, full %v\n%q", L.Name, it, got, e.lineStates, e.Text())
			}
		}
	}
}
