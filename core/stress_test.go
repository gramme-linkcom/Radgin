package core

import (
	"context"
	"strings"
	"testing"
)

const stressGen = `#include <bits/stdc++.h>
int main(int argc, char** argv) {
    std::mt19937 rng(atoi(argv[1]));
    std::cout << rng() % 10 << " " << rng() % 10 << "\n";
}
`

const stressBrute = `#include <bits/stdc++.h>
int main() { int a, b; std::cin >> a >> b; std::cout << a + b << "\n"; }
`

func TestStress(t *testing.T) {
	a := New()
	// wrong when a == 7
	bad := `#include <bits/stdc++.h>
int main() { int a, b; std::cin >> a >> b; std::cout << (a == 7 ? 0 : a + b) << "\n"; }
`
	r := a.Stress(context.Background(), bad, stressBrute, stressGen, 2000, 1, nil)
	if r.CompileOf != "" {
		t.Fatalf("compile %s: %s", r.CompileOf, r.Compile.Output)
	}
	if r.Fail == nil || r.Fail.Kind != "WA" || !strings.HasPrefix(r.Fail.Input, "7 ") {
		t.Fatalf("expected WA on a=7, got %+v", r)
	}

	r = a.Stress(context.Background(), stressBrute, stressBrute, stressGen, 50, 1, nil)
	if r.Fail != nil || r.Iterations != 50 || r.Canceled {
		t.Fatalf("expected 50 passes, got %+v", r)
	}

	r = a.Stress(context.Background(), stressBrute, stressBrute, "int main( {", 50, 1, nil)
	if r.CompileOf != "gen" {
		t.Fatalf("expected gen compile error, got %+v", r)
	}
}
