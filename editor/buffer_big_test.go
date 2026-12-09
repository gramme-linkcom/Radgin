package editor

import (
	"math/rand"
	"strings"
	"testing"
)

// Many lines, so the sparse line index (blocks of blockLines) is exercised:
// edits across blocks, large pastes that split blocks, deletions that drop
// them, and undo through pieces.
func TestBufferBlocks(t *testing.T) {
	rng := rand.New(rand.NewSource(3))
	var sb strings.Builder
	for i := 0; i < 3000; i++ {
		sb.WriteString(strings.Repeat("aあ", rng.Intn(4)))
		sb.WriteByte('\n')
	}
	e := NewCodeEditor(nil)
	e.SetText(sb.String())
	ref := []rune(sb.String())
	var texts []string
	for it := 0; it < 1500; it++ {
		x := rng.Intn(len(ref) + 1)
		y := min(len(ref), x+rng.Intn(3)*rng.Intn(400))
		var ins string
		switch rng.Intn(6) {
		case 0:
			ins = strings.Repeat("x\n", rng.Intn(700)) // a large paste
		case 1:
			ins = "😀\n"
		default:
			ins = strings.Repeat("b", rng.Intn(3))
		}
		texts = append(texts, e.Text())
		e.lastTime = e.lastTime.AddDate(-1, 0, 0) // one undo step each
		e.edit(x, y, ins, "other")
		ref = append(append(append([]rune(nil), ref[:x]...), []rune(ins)...), ref[y:]...)
		if it%50 == 0 || it > 1450 {
			checkBuf(t, &e.Buf, ref)
		}
	}
	checkBuf(t, &e.Buf, ref)
	for i := len(texts) - 1; i >= len(texts)-300; i-- {
		e.restore(&e.undo, &e.redo)
		if e.Text() != texts[i] {
			t.Fatalf("undo %d", i)
		}
	}
	checkBuf(t, &e.Buf, []rune(e.Text()))
}
