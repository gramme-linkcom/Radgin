package term

import "testing"

func TestVTBasic(t *testing.T) {
	v := NewVT(10, 3)
	v.Write([]byte("hello\r\nworld\r\n\x1b[31mred\x1b[0m"))
	if got := v.Text(0, 0, 2, 10); got != "hello\nworld\nred" {
		t.Fatalf("got %q", got)
	}
	if v.Lines[2][0].FG != 2 {
		t.Fatalf("fg %d", v.Lines[2][0].FG)
	}
	v.Write([]byte("\r\nnext")) // scrolls
	if len(v.Scrollback) != 1 || v.Text(1, 0, 3, 10) != "world\nred\nnext" {
		t.Fatalf("scroll: %d %q", len(v.Scrollback), v.Text(0, 0, 3, 10))
	}
	v.Write([]byte("\x1b[2J\x1b[H日本語abcdefg"))
	if got := v.Text(1, 0, 2, 10); got != "日本語abcd\nefg" {
		t.Fatalf("wide: %q", got)
	}
	var rep string
	v.Reply = func(b []byte) { rep = string(b) }
	v.Write([]byte("\x1b[2;3H\x1b[6n"))
	if rep != "\x1b[2;3R" {
		t.Fatalf("dsr %q", rep)
	}
	v.Write([]byte("\x1b]0;title\x07\x1b[38;2;1;2;3mX"))
	if v.Title != "title" || v.Lines[1][2].FG != ColRGB|0x010203 {
		t.Fatalf("osc/rgb %q %x", v.Title, v.Lines[1][2].FG)
	}
	// split UTF-8
	v.Write([]byte{0xe3, 0x81})
	v.Write([]byte{0x82})
	if v.Lines[1][3].R != 'あ' {
		t.Fatalf("utf8 split %q", v.Lines[1][3].R)
	}
}

// Writing over half of a wide character blanks its other half (a half left
// behind was drawn over the new text).
func TestVTWideOverwrite(t *testing.T) {
	v := NewVT(10, 2)
	v.Write([]byte("abあcd"))   // a b [あ あ] c d
	v.Write([]byte("[1;4HX")) // over the second half of あ
	if v.Lines[0][2].R != ' ' || v.Lines[0][3].R != 'X' || v.Lines[0][3].At&AtWideCont != 0 {
		t.Fatalf("second half: %+v", v.Lines[0][:5])
	}
	v.Write([]byte("[2;1Hいz[2;1HY")) // over the first half of い
	if v.Lines[1][0].R != 'Y' || v.Lines[1][1].At&AtWideCont != 0 || v.Lines[1][1].R != ' ' {
		t.Fatalf("first half: %+v", v.Lines[1][:3])
	}
	// shrinking cuts a wide character at the edge: its first half goes
	v = NewVT(10, 1)
	v.Write([]byte("abcdあ"))
	v.Resize(5, 1)
	if v.Lines[0][4].R != ' ' {
		t.Fatalf("cut wide char kept: %q", v.Lines[0][4].R)
	}
}
