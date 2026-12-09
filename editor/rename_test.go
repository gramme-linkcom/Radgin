package editor

import "testing"

func TestIdentUses(t *testing.T) {
	src := []rune("int n = 3; // n\nprintf(\"n\", n + nn);")
	if got := identUses(LangCpp, src, "n"); len(got) != 2 {
		t.Errorf("uses: %v", got)
	}
}
