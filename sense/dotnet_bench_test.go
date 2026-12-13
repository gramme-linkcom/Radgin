package sense

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// Steady-state cost of what the editor asks on each hover and keystroke in a
// C# project with DLLs (the fixture is small; a real game's are ~150 DLLs,
// and these numbers stay the same order: the answers are looked up by hash).
//
//	go test -run XXX -bench Dotnet -benchmem ./sense

const benchSrc = "using Game.Net;\nclass M : Behaviour {\n  void F() {\n    PlayerControl p = PlayerControl.LocalPlayer;\n    p.RpcMurderPlayer(null, out ok, ref f);\n    Pla\n  }\n}\n"

func benchFixture(b *testing.B) {
	b.Helper()
	dir := b.TempDir()
	b.Setenv("LocalAppData", dir)
	b.Cleanup(func() { SetRefs(nil); ReleaseRefs() })
	dll, _ := filepath.Abs("testdata/Fixture.dll")
	if _, err := os.Stat(dll); err != nil {
		b.Skip("no fixture")
	}
	SetRefs([]string{dll})
	waitIndexed()
}

func BenchmarkDotnetCompleteName(b *testing.B) {
	benchFixture(b)
	src := []rune(benchSrc)
	r := Analyze(For("C#"), src)
	at := len([]rune(benchSrc[:strings.Index(benchSrc, "Pla\n")])) + 3
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		r.Complete(src, at, "Pla")
	}
}

func BenchmarkDotnetMembers(b *testing.B) {
	benchFixture(b)
	src := []rune(strings.Replace(benchSrc, "Pla\n", "p.\n", 1))
	r := Analyze(For("C#"), src)
	at := len([]rune(benchSrc[:strings.Index(benchSrc, "Pla\n")])) + 1
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		r.Members(src, at, "")
	}
}

func BenchmarkDotnetHover(b *testing.B) {
	benchFixture(b)
	src := []rune(benchSrc)
	r := Analyze(For("C#"), src)
	at := len([]rune(benchSrc[:strings.Index(benchSrc, "RpcMurderPlayer")])) + 2
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		r.Hover(src, at)
	}
}

func BenchmarkDotnetDefinition(b *testing.B) {
	benchFixture(b)
	src := []rune(benchSrc)
	r := Analyze(For("C#"), src)
	at := len([]rune(benchSrc[:strings.Index(benchSrc, "RpcMurderPlayer")])) + 2
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		r.Definition(src, at)
	}
}
