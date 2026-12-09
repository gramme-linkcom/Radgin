package core

import "testing"

func TestComplexityHint(t *testing.T) {
	got := ComplexityHint(`1 \leq N \leq 2 \times 10^5`+"\n"+`1 ≤ M ≤ 3000`+"\n"+"1 ≤ K ≤ 18", 2000)
	want := "N ≤ 2×10^5 → O(N√N) まで　M ≤ 3000 → O(M² log M) まで　K ≤ 18 → O(2^K) まで"
	if got != want {
		t.Errorf("got  %s\nwant %s", got, want)
	}
}
