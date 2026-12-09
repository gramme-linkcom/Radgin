package editor

import (
	"math/rand"
	"strings"
	"testing"
)

// The buffer against a plain rune slice, under random edits with ASCII,
// Japanese, emoji and newlines.
func TestBufferRandomEdits(t *testing.T) {
	alpha := []rune("ab \n\tあい😀{}\n")
	rng := rand.New(rand.NewSource(1))
	rnd := func(n int) []rune {
		s := make([]rune, n)
		for i := range s {
			s[i] = alpha[rng.Intn(len(alpha))]
		}
		return s
	}
	var b Buffer
	ref := rnd(200)
	b.setText(string(ref))
	for it := 0; it < 3000; it++ {
		x, y := rng.Intn(len(ref)+1), rng.Intn(len(ref)+1)
		if x > y {
			x, y = y, x
		}
		if y-x > 20 {
			y = x + 20
		}
		ins := rnd(rng.Intn(6))
		b.replace(x, y, ins)
		ref = append(append(append([]rune(nil), ref[:x]...), ins...), ref[y:]...)
		checkBuf(t, &b, ref)
		if t.Failed() {
			t.Fatalf("after edit %d", it)
		}
	}
}

func checkBuf(t *testing.T, b *Buffer, ref []rune) {
	t.Helper()
	if b.String() != string(ref) || b.Len() != len(ref) {
		t.Fatalf("text %q, want %q", b.String(), string(ref))
	}
	lines := strings.Split(string(ref), "\n")
	if b.lineCount() != len(lines) {
		t.Fatalf("lines %d, want %d", b.lineCount(), len(lines))
	}
	off := 0
	for i, l := range lines {
		if b.lineStart(i) != off || string(b.line(i)) != l || b.lineEnd(i) != off+len([]rune(l)) {
			t.Fatalf("line %d: start %d %q, want %d %q", i, b.lineStart(i), string(b.line(i)), off, l)
		}
		off += len([]rune(l)) + 1
	}
	for i := 0; i < len(ref); i += 7 {
		if b.at(i) != ref[i] || b.lineOf(i) != strings.Count(string(ref[:i]), "\n") {
			t.Fatalf("at %d", i)
		}
		j := min(len(ref), i+9)
		if string(b.slice(i, j)) != string(ref[i:j]) {
			t.Fatalf("slice %d %d", i, j)
		}
	}
}

func TestBufferCRLFAndBadUTF8(t *testing.T) {
	var b Buffer
	b.setText("a\r\nb\rc\xffd")
	if b.String() != "a\nb\nc�d" || b.Len() != 7 || b.lineCount() != 3 {
		t.Fatalf("%q %d %d", b.String(), b.Len(), b.lineCount())
	}
}

// Undo and redo bring back exactly the earlier texts.
func TestUndoRedoSteps(t *testing.T) {
	e := NewCodeEditor(nil)
	e.SetText("hello\nせかい\n")
	texts := []string{e.Text()}
	edits := []struct {
		a, b int
		s    string
	}{{0, 0, "X"}, {3, 7, "あ\n\n"}, {2, 2, ""}, {0, 5, ""}, {1, 1, "😀z"}}
	for _, ed := range edits {
		e.edit(ed.a, ed.b, ed.s, "other")
		texts = append(texts, e.Text())
	}
	for i := len(texts) - 2; i >= 0; i-- {
		e.restore(&e.undo, &e.redo)
		if e.Text() != texts[i] {
			t.Fatalf("undo to %d: %q, want %q", i, e.Text(), texts[i])
		}
	}
	for i := 1; i < len(texts); i++ {
		e.restore(&e.redo, &e.undo)
		if e.Text() != texts[i] {
			t.Fatalf("redo to %d: %q, want %q", i, e.Text(), texts[i])
		}
	}
}
