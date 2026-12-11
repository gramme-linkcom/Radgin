package jupyter

import "testing"

func TestParseANSI(t *testing.T) {
	sp := ParseANSI("\x1b[1m\x1b[31merror\x1b[39m\x1b[0m: Failed\n\x1b[38;5;208mo\x1b[38;2;1;2;3mr\x1b[0m\x1b]8;;x\x07")
	want := []ANSISpan{{"error", 1, true}, {": Failed\n", -1, false}, {"o", ANSIRGB | 0xff8700, false}, {"r", ANSIRGB | 0x010203, false}}
	if len(sp) != len(want) {
		t.Fatalf("spans %+v", sp)
	}
	for i := range want {
		if sp[i] != want[i] {
			t.Errorf("span %d = %+v, want %+v", i, sp[i], want[i])
		}
	}
	o := DecodeOutput(map[string]any{"output_type": "stream", "name": "stderr", "text": "\x1b[31mx\x1b[0m y"})
	if o.Text != "x y" || len(o.Spans) != 2 {
		t.Fatalf("output %q %+v", o.Text, o.Spans)
	}
}
