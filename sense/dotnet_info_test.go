package sense

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func defAt(t *testing.T, lang, src, mark string) (Def, bool) {
	t.Helper()
	at := strings.Index(src, mark)
	if at < 0 {
		t.Fatalf("no %q in the source", mark)
	}
	r := Analyze(For(lang), []rune(src))
	return r.Definition([]rune(src), len([]rune(src[:at]))+1)
}

func TestDotnetDefinition(t *testing.T) {
	useFixture(t)
	src := "class M : Behaviour {\n  void F() {\n    PlayerControl p = PlayerControl.LocalPlayer;\n    p.RpcMurderPlayer(null, out ok, ref f);\n    PlayerControl.Reset();\n    var n = p.Neighbours;\n    Tick(1f);\n  }\n}\n"
	read := func(def Def) string {
		b, err := os.ReadFile(def.Path)
		if err != nil {
			t.Fatalf("the written-out file: %v", err)
		}
		return string(b)
	}
	lineOf := func(text string, n int) string { return strings.TrimSpace(strings.Split(text, "\n")[n]) }

	d, ok := defAt(t, "C#", src, "PlayerControl p")
	if !ok || d.Path == "" {
		t.Fatalf("PlayerControl: %+v %v", d, ok)
	}
	if !IsStubPath(d.Path) {
		t.Errorf("not in the stub folder: %s", d.Path)
	}
	text := read(d)
	if got := lineOf(text, d.Line); got != "public class PlayerControl : Behaviour, IShip" {
		t.Errorf("the type's line is %q", got)
	}
	for _, w := range []string{"public static PlayerControl LocalPlayer;", "public static int Count { get; }", "public int Size { get; }", "public Role role;", "public List<PlayerControl> Neighbours;",
		"public PlayerControl[] Team;", "public PlayerControl(int id, String tag);", "public void RpcMurderPlayer(PlayerControl target, out bool ok, ref int flags);",
		"public static void Reset();", "protected int secret;", "public T GetComponent<T>"} {
		if !strings.Contains(text, w) {
			t.Errorf("the written-out type lacks %q", w)
		}
	}
	if strings.Contains(text, "hidden") || strings.Contains(text, "inner;") {
		t.Error("private members are written out")
	}
	// members: the line of the member
	for _, c := range []struct{ mark, want string }{
		{"RpcMurderPlayer(null", "public void RpcMurderPlayer(PlayerControl target, out bool ok, ref int flags);"},
		{"Reset()", "public static void Reset();"},
		{"Neighbours;", "public List<PlayerControl> Neighbours;"},
		{"Tick(1f)", "public abstract void Tick(float dt);"}, // a bare call of what a library base declares
	} {
		d, ok := defAt(t, "C#", src, c.mark)
		if !ok || d.Path == "" {
			t.Errorf("%s: %+v %v", c.mark, d, ok)
			continue
		}
		if got := lineOf(read(d), d.Line); got != c.want {
			t.Errorf("%s: line %q, want %q", c.mark, got, c.want)
		}
	}
	// an inherited member is found in the type that declares it
	d, ok = defAt(t, "C#", "class M { void F(PlayerControl p) { p.enabled = true; } }\n", "enabled")
	if !ok || !strings.HasSuffix(d.Path, "Behaviour.cs") {
		t.Errorf("enabled: %+v %v", d, ok)
	}
	// a type in a namespace, and a generic one
	d, ok = defAt(t, "C#", "using Game.Net;\nclass M { Packet k; Box<int> b; }\n", "Packet k")
	if !ok || !strings.HasSuffix(d.Path, "Game.Net.Packet.cs") || !strings.Contains(read(d), "namespace Game.Net") {
		t.Errorf("Packet: %+v %v", d, ok)
	}
	d, ok = defAt(t, "C#", "class M { Box<int> b; }\n", "Box<int>")
	if !ok || !strings.Contains(read(d), "public class Box<T>") || !strings.Contains(read(d), "public T Item;") {
		t.Errorf("Box: %+v %v", d, ok)
	}
	d, ok = defAt(t, "C#", "class M { Role r; }\n", "Role r")
	if !ok || !strings.Contains(read(d), "public enum Role") || !strings.Contains(read(d), "Impostor,") {
		t.Errorf("Role: %+v %v", d, ok)
	}
	d, ok = defAt(t, "C#", "class M { IShip s; }\n", "IShip s")
	if !ok || !strings.Contains(read(d), "public interface IShip") {
		t.Errorf("IShip: %+v %v", d, ok)
	}
	// a name that is none of the DLLs' goes nowhere
	if _, ok := defAt(t, "C#", "class M { Nothing x; }\n", "Nothing"); ok {
		t.Error("Nothing has a definition")
	}
}

// In-file definitions, in the languages sense knows.
func TestDefinitionInFile(t *testing.T) {
	for _, c := range []struct {
		lang, src, mark string
		line            int
	}{
		{"Python", "def helper(a):\n    return a\n\nx = helper(1)\n", "helper(1)", 0},
		{"Java", "class A {\n  int f() { return 1; }\n  int g() { return f(); }\n}\n", "f(); }", 1},
		{"C#", "class A {\n  int count;\n  void g() { count = 2; }\n}\n", "count = 2", 1},
		{"Go", "package main\nfunc add(a, b int) int { return a + b }\nfunc main() { add(1, 2) }\n", "add(1, 2)", 1},
		{"Rust", "struct P { x: i32 }\nimpl P { fn len(&self) -> i32 { 1 } }\nfn main() { let p = P { x: 1 }; p.len(); }\n", "len();", 1},
	} {
		d, ok := defAt(t, c.lang, c.src, c.mark)
		if !ok || d.Path != "" || d.Line != c.line {
			t.Errorf("%s %q: %+v %v, want line %d", c.lang, c.mark, d, ok, c.line)
		}
	}
	// a keyword or a name with no definition
	if _, ok := defAt(t, "Python", "x = 1\nprint(x)\n", "print"); ok {
		t.Error("print has no definition in the file")
	}
	if _, ok := defAt(t, "Java", "class A { void f() { return; } }\n", "return"); ok {
		t.Error("a keyword has no definition")
	}
}

// The hover of a name a DLL declares: its declaration, where it comes from,
// and the summary of the DLL's XML documentation.
func TestDotnetHover(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("LocalAppData", dir)
	t.Cleanup(func() { SetRefs(nil); ReleaseRefs() })
	data, _ := os.ReadFile("testdata/Fixture.dll")
	dll := filepath.Join(dir, "Fixture.dll")
	os.WriteFile(dll, data, 0o644)
	os.WriteFile(filepath.Join(dir, "Fixture.xml"), []byte(`<?xml version="1.0"?>
<doc><assembly><name>Fixture</name></assembly><members>
<member name="T:PlayerControl"><summary>A player in the match. See <see cref="T:Role"/> and <paramref name="x"/>.</summary></member>
<member name="M:PlayerControl.RpcMurderPlayer(PlayerControl,System.Boolean@,System.Int32@)">
  <summary>
    Kills   <paramref name="target"/>.
  </summary><param name="target">who</param></member>
<member name="F:PlayerControl.Neighbours"><summary>The others near.</summary></member>
<member name="P:PlayerControl.Size"><summary>How big.</summary></member>
</members></doc>`), 0o644)
	ReleaseRefs()
	SetRefs([]string{dll})
	waitIndexed()
	src := "class M : Behaviour {\n  void F(PlayerControl p) {\n    p.RpcMurderPlayer(null, out ok, ref f);\n    var n = p.Neighbours;\n    int s = p.Size;\n    Tick(1f);\n  }\n  PlayerControl q;\n}\n"
	r := Analyze(For("C#"), []rune(src))
	hover := func(mark string) HoverInfo {
		h, ok := r.Hover([]rune(src), len([]rune(src[:strings.Index(src, mark)]))+1)
		if !ok {
			t.Fatalf("%s: no hover", mark)
		}
		return h
	}
	h := hover("RpcMurderPlayer")
	if h.Kind != "メソッド" || h.Title != "void RpcMurderPlayer(PlayerControl target, out bool ok, ref int flags)" || h.Doc != "Kills target." {
		t.Errorf("method: %+v", h)
	}
	if len(h.Lines) != 1 || h.Lines[0] != "宣言: PlayerControl（Fixture.dll）" {
		t.Errorf("lines: %q", h.Lines)
	}
	if h := hover("Neighbours;"); h.Kind != "フィールド" || h.Doc != "The others near." || h.Title != "List<PlayerControl> Neighbours" {
		t.Errorf("field: %+v", h)
	}
	if h := hover("Size;"); h.Kind != "プロパティ" || h.Doc != "How big." || h.Title != "int Size { get; }" {
		t.Errorf("property: %+v", h)
	}
	if h := hover("PlayerControl q"); h.Kind != "クラス" || h.Title != "class PlayerControl : Behaviour, IShip" || h.Doc != "A player in the match. See Role and x." {
		t.Errorf("type: %+v", h)
	}
	// a member with no documentation has no prose; a base class's member is the base's
	if h := hover("Tick(1f)"); h.Kind != "メソッド" || h.Doc != "" || !strings.Contains(h.Title, "Tick(float dt)") {
		t.Errorf("Tick: %+v", h)
	}
	// a name of the file itself still shows the file's
	if h := hover("F(PlayerControl"); h.Kind != "メソッド" {
		t.Errorf("F: %+v", h)
	}
}

// The written-out type carries the DLL's XML documentation as /// lines.
func TestDotnetStubDocs(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("LocalAppData", dir)
	t.Cleanup(func() { SetRefs(nil); ReleaseRefs() })
	data, _ := os.ReadFile("testdata/Fixture.dll")
	dll := filepath.Join(dir, "Fixture.dll")
	os.WriteFile(dll, data, 0o644)
	os.WriteFile(filepath.Join(dir, "Fixture.xml"), []byte(`<doc><members>
<member name="T:PlayerControl"><summary>A player.</summary></member>
<member name="M:PlayerControl.#ctor(System.Int32,System.String)"><summary>Makes one.</summary></member>
<member name="M:PlayerControl.RpcMurderPlayer(PlayerControl,System.Boolean@,System.Int32@)"><summary>Kills <paramref name="target"/>.</summary></member>
<member name="F:PlayerControl.Neighbours"><summary>The others.</summary></member>
<member name="P:PlayerControl.Size"><summary>How big.</summary></member>
<member name="M:PlayerControl.Hidden"><summary>No such member in the stub.</summary></member>
<member name="T:Box`+"`1"+`"><summary>A box of <typeparamref name="T"/>.</summary></member>
<member name="F:Box`+"`1"+`.Item"><summary>What is in it.</summary></member>
<member name="F:Role.Impostor"><summary>Kills.</summary></member>
<member name="T:Role"><summary>A role.</summary></member>
</members></doc>`), 0o644)
	SetRefs([]string{dll})
	waitIndexed()
	path, line, ok := ExtStub("PlayerControl", "RpcMurderPlayer")
	if !ok {
		t.Fatal("no stub")
	}
	b, _ := os.ReadFile(path)
	text := string(b)
	for _, w := range []string{"/// A player.\n", "    /// Makes one.\n", "    /// Kills target.\n", "    /// The others.\n", "    /// How big.\n"} {
		if !strings.Contains(text, w) {
			t.Errorf("the stub lacks %q", strings.TrimSpace(w))
		}
	}
	if strings.Contains(text, "No such member") {
		t.Error("the doc of a member the stub lacks is shown")
	}
	// the member's line is the declaration, below its doc
	if got := strings.TrimSpace(strings.Split(text, "\n")[line]); got != "public void RpcMurderPlayer(PlayerControl target, out bool ok, ref int flags);" {
		t.Errorf("line %d is %q", line, got)
	}
	if _, l, _ := ExtStub("PlayerControl", ""); !strings.HasPrefix(strings.TrimSpace(strings.Split(text, "\n")[l]), "public class PlayerControl") {
		t.Errorf("the type's line is %q", strings.Split(text, "\n")[l])
	}
	p2, _, _ := ExtStub("Box", "Item")
	b2, _ := os.ReadFile(p2)
	if !strings.Contains(string(b2), "/// A box of T.") || !strings.Contains(string(b2), "/// What is in it.") {
		t.Errorf("a generic type's docs: %s", b2)
	}
	p3, _, _ := ExtStub("Role", "Impostor")
	b3, _ := os.ReadFile(p3)
	if !strings.Contains(string(b3), "/// A role.") || !strings.Contains(string(b3), "    /// Kills.\n    Impostor,") {
		t.Errorf("an enum's docs: %s", b3)
	}
}

func TestExtBrowse(t *testing.T) {
	useFixture(t)
	if !ExtActive() {
		t.Fatal("the fixture is not loaded")
	}
	nss := ExtNamespaces()
	if len(nss) == 0 {
		t.Fatal("no namespaces")
	}
	found := false
	for _, ns := range nss {
		for _, ty := range ExtTypes(ns) {
			if ty == "PlayerControl" {
				found = true
				if p, _, ok := ExtStub(qual(ns, ty), ""); !ok || p == "" {
					t.Errorf("no stub for %s.%s", ns, ty)
				}
			}
		}
	}
	if !found {
		t.Errorf("PlayerControl is in none of %v", nss)
	}
	if ExtTypes("No.Such.Namespace") != nil {
		t.Error("types of a missing namespace")
	}
}
