package main

import (
	"strings"
	"testing"
)

func TestModFractions(t *testing.T) {
	const both = "const int MOD = 998244353; // or 1e9+7"
	got := fracSummary("748683265\n499122177 3\n", both)
	if !strings.Contains(got, "748683265 = 1/4") || !strings.Contains(got, "499122177 = 1/2") || !strings.Contains(got, "998244353") {
		t.Fatalf("got %q", got)
	}
	if got := fracSummary("500000004", both); !strings.Contains(got, "1000000007") || !strings.Contains(got, "1/2") {
		t.Fatalf("1e9+7: %q", got)
	}
	if got := fracSummary("748683265", "int main() {}"); got != "" {
		t.Fatalf("no modulus in the code: %q", got)
	}
	if got := fracSummary("314159265 271828182 42", both); got != "" {
		t.Fatalf("false match: %q", got)
	}
	if got := fracSummary("665496235", both); !strings.Contains(got, "= -1/3") && !strings.Contains(got, "= 2/3") {
		t.Fatalf("thirds: %q", got)
	}
}
