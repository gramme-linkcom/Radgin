package editor

import (
	"reflect"
	"testing"
)

func TestWrapBreaks(t *testing.T) {
	// after a space where it can, else at the edge
	if b := wrapBreaks([]rune("aaa bbb ccc"), 8, nil); !reflect.DeepEqual(b, []int{8}) {
		t.Fatal(b)
	}
	if b := wrapBreaks([]rune("abcdefghij"), 4, nil); !reflect.DeepEqual(b, []int{4, 8}) {
		t.Fatal(b)
	}
	// a wide rune is not split: 3 of them in 5 columns → 2 per row
	if b := wrapBreaks([]rune("あいう"), 5, nil); !reflect.DeepEqual(b, []int{4}) {
		t.Fatal(b)
	}
	if b := wrapBreaks([]rune("short"), 80, nil); len(b) != 0 {
		t.Fatal(b)
	}
}

func TestWrapRows(t *testing.T) {
	e := NewCodeEditor(nil)
	e.SetText("abcdefghij\nxy\n0123456789ab")
	e.Wrap, e.wrapCols = true, 4
	// line 0: 3 rows, line 1: 1, line 2: 3
	if e.totalRows() != 7 || e.lineRow(1) != 3 || e.lineRow(2) != 4 || e.lineOfRow(5) != 2 {
		t.Fatal(e.totalRows(), e.lineRow(1), e.lineRow(2), e.lineOfRow(5))
	}
	if r, c := e.visRow(6); r != 1 || c != 2 { // "g" on line 0's second row
		t.Fatal(r, c)
	}
	if off := e.offsetAtRow(1, 2); off != 6 {
		t.Fatal(off)
	}
	if off := e.offsetAtRow(0, 99); off != 3 { // stays on the row
		t.Fatal(off)
	}
	e.Wrap = false
	if e.totalRows() != 3 || e.lineRow(2) != 2 {
		t.Fatal("unwrapped")
	}
}
