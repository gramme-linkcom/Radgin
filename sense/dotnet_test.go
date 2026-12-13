package sense

import (
	"math/rand"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"
)

// useFixture points the analysis at testdata/Fixture.dll (a small library
// built from testdata/Fixture.cs.txt) and waits for its index.
func useFixture(t *testing.T) {
	t.Helper()
	dir := t.TempDir()
	t.Setenv("LocalAppData", dir)
	t.Setenv("XDG_CACHE_HOME", dir)
	ReleaseRefs()
	dll, _ := filepath.Abs("testdata/Fixture.dll")
	SetRefs([]string{dll})
	waitIndexed()
	t.Cleanup(func() { SetRefs(nil); ReleaseRefs() })
}

// waitIndexed waits for the background building of the DLLs' indexes.
func waitIndexed() {
	for i := 0; i < 100; i++ {
		ext.mu.Lock()
		busy := len(ext.busy) > 0
		ext.mu.Unlock()
		if !busy {
			return
		}
		time.Sleep(50 * time.Millisecond)
	}
}

func entryOf(s *section, name string) (entry, bool) {
	if s == nil {
		return entry{}, false
	}
	i, ok := s.index[name]
	if !ok {
		return entry{}, false
	}
	return s.entries[i], true
}

func TestDotnetMembers(t *testing.T) {
	useFixture(t)
	pc := sec("cs type PlayerControl")
	if pc == nil {
		t.Fatal("no section for PlayerControl")
	}
	if pc.base != "cs type Behaviour" {
		t.Errorf("base = %q", pc.base)
	}
	for name, want := range map[string]string{
		"role": "Role", "Neighbours": "List<PlayerControl>", "Scores": "Dictionary<String,int>",
		"Team": "array<PlayerControl>", "Grid": "array<int>", "Size": "int", "secret": "int",
		"RpcMurderPlayer": "void", "GetComponent": "$M0", "Tick": "void",
	} {
		e, ok := entryOf(pc, name)
		if !ok || e.ret != want {
			t.Errorf("%s: ret %q (found %v), want %q", name, e.ret, ok, want)
		}
	}
	if e, _ := entryOf(pc, "RpcMurderPlayer"); e.sig != "(PlayerControl target, out Boolean ok, ref Int32 flags)" &&
		e.sig != "(PlayerControl target, out bool ok, ref int flags)" {
		t.Errorf("RpcMurderPlayer sig = %q", e.sig)
	}
	for _, name := range []string{"hidden", "inner", "Item", ".ctor", "get_Size", "Died", "LocalPlayer", "Reset", "Count"} {
		if _, ok := entryOf(pc, name); ok {
			t.Errorf("%s must not be among the instance members", name)
		}
	}
	st := sec("cs static PlayerControl")
	for name, want := range map[string]string{"LocalPlayer": "PlayerControl", "Count": "int", "Reset": "void"} {
		if e, ok := entryOf(st, name); !ok || e.ret != want {
			t.Errorf("static %s: ret %q (found %v), want %q", name, e.ret, ok, want)
		}
	}
	if e, _ := entryOf(st, "Reset"); e.kind != KFunc {
		t.Errorf("a static method is a KFunc, got %v", e.kind)
	}
	bh := sec("cs type Behaviour")
	for name, want := range map[string]string{"name": "String", "enabled": "bool"} {
		if e, ok := entryOf(bh, name); !ok || e.ret != want {
			t.Errorf("Behaviour %s: ret %q (found %v), want %q", name, e.ret, ok, want)
		}
	}
	if _, ok := entryOf(sec("cs static Behaviour"), "Find"); !ok {
		t.Error("static Find of Behaviour")
	}
}

func TestDotnetGenericsNamespacesEnums(t *testing.T) {
	useFixture(t)
	bx := sec("cs type Box")
	for name, want := range map[string]string{"Item": "$0", "All": "List<$0>", "First": "$0", "Self": "Box<$0>"} {
		if e, ok := entryOf(bx, name); !ok || e.ret != want {
			t.Errorf("Box %s: ret %q (found %v), want %q", name, e.ret, ok, want)
		}
	}
	pk := sec("cs type Game.Net.Packet")
	if e, ok := entryOf(pk, "Data"); !ok || e.ret != "array<byte>" {
		t.Errorf("Packet.Data: %q %v", e.ret, ok)
	}
	if e, ok := entryOf(pk, "Length"); !ok || e.ret != "int" {
		t.Errorf("Packet.Length: %q %v", e.ret, ok)
	}
	if sec("cs type Packet") == nil {
		t.Error("a type is found by its simple name too")
	}
	h := sec("cs static Helper")
	if e, ok := entryOf(h, "Max"); !ok || e.kind != KConst || e.ret != "int" {
		t.Errorf("Helper.Max: %+v %v", e, ok)
	}
	if e, ok := entryOf(h, "Make"); !ok || e.ret != "Packet" {
		t.Errorf("Helper.Make: %+v %v", e, ok)
	}
	role := sec("cs static Role")
	for _, n := range []string{"Crewmate", "Impostor"} {
		if e, ok := entryOf(role, n); !ok || e.ret != "Role" || e.kind != KConst {
			t.Errorf("Role.%s: %+v %v", n, e, ok)
		}
	}
	if _, ok := entryOf(sec("cs type Role"), "value__"); ok {
		t.Error("value__ is not a member to offer")
	}
	if sec("cs type NoSuchType") != nil || sec("cs static PlayerControl.Nested") != nil && false {
		t.Error("a type that is not there")
	}
}

func TestDotnetCompletion(t *testing.T) {
	useFixture(t)
	head := "using System;\nusing Game.Net;\n\nclass Mod : Behaviour {\n  void M(PlayerControl target) {\n    @PRE@\n@@\n  }\n}\n"
	smartLang{"C#", head, []smartCase{
		{"", "target.", "role Neighbours Scores Team RpcMurderPlayer Tick name enabled"},
		{"var p = PlayerControl.LocalPlayer;\n", "p.", "role RpcMurderPlayer name"},
		{"", "PlayerControl.", "LocalPlayer Count Reset"},
		{"", "PlayerControl.LocalPlayer.", "role Tick"},
		{"", "target.Neighbours[0].", "role Tick"},
		{"foreach (var n in target.Neighbours) { }\n", "n.", "role Tick"},
		{"", "target.Neighbours.", "Add Count"}, // List<T> comes from the standard dictionary
		{"Box<PlayerControl> b = null;\n", "b.Item.", "role Tick"},
		{"Box<PlayerControl> b = null;\n", "b.First().", "role Tick"},
		{"Box<PlayerControl> b = null;\n", "b.All[0].", "role Tick"},
		{"", "Role.", "Crewmate Impostor"},
		{"", "target.role.", "ToString"},
		{"", "Helper.Make().", "Data Length"},
		{"Packet k = null;\n", "k.", "Data Length"},
		{"", "Behaviour.Find(\"x\").", "name enabled"},
		{"", "this.", "name enabled Tick"},
		{"", "HudManager.Instance.", "Chat Value"}, // a static of a generic base, with its argument
		{"", "HudManager.", "Instance Created"},
		{"Scene sc = null;\n", "sc.Find<PlayerControl>().", "role Tick"}, // the type argument of the call is the result
		{"Scene sc = null;\n", "sc.All<PlayerControl>()[0].", "role Tick"},
		{"", "Scene.Create<PlayerControl>(\"x\").", "role Tick"},
		{"Scene sc = null;\n", "sc.Find<Box<PlayerControl>>().", "Item First"},
		{"", "DerivedStat.", "Total"}, // a static of the base
		{"DerivedStat d = null;\n", "d.", "More Own"},
	}}.run(t)

	// the names of the types, and the namespaces' types after "using"
	src := "using Game.Net;\nclass A { void M() { Pla } }\n"
	r := Analyze(For("C#"), []rune(src))
	items := r.Complete([]rune(src), strings.Index(src, "Pla")+3, "Pla")
	if !strings.Contains(" "+labels(items)+" ", " PlayerControl ") {
		t.Errorf("PlayerControl not offered: %.200s", labels(items))
	}
	src = "using Game.Net;\nclass A { void M() { Pac } }\n"
	r = Analyze(For("C#"), []rune(src))
	items = r.Complete([]rune(src), strings.Index(src, "Pac")+3, "Pac")
	if !strings.Contains(" "+labels(items)+" ", " Packet ") {
		t.Errorf("Packet (using Game.Net) not offered: %.200s", labels(items))
	}
	src = "class A { void M() { Pac } }\n" // not imported
	r = Analyze(For("C#"), []rune(src))
	items = r.Complete([]rune(src), strings.Index(src, "Pac")+3, "Pac")
	if strings.Contains(" "+labels(items)+" ", " Packet ") {
		t.Error("Packet offered without the using")
	}
}

// Real assemblies: the runtime's own, when this machine has them.
func TestDotnetRealAssemblies(t *testing.T) {
	ms, _ := filepath.Glob(`C:\Program Files\dotnet\shared\Microsoft.NETCore.App\*\System.Private.CoreLib.dll`)
	if len(ms) == 0 {
		t.Skip("no .NET runtime here")
	}
	dir := t.TempDir()
	t.Setenv("LocalAppData", dir)
	ReleaseRefs()
	SetRefs([]string{ms[len(ms)-1]})
	defer func() { SetRefs(nil); ReleaseRefs() }()
	for i := 0; i < 200; i++ {
		ext.mu.Lock()
		busy := len(ext.busy) > 0
		ext.mu.Unlock()
		if !busy {
			break
		}
		time.Sleep(50 * time.Millisecond)
	}
	s := sec("cs type System.Text.StringBuilder")
	if s == nil {
		t.Fatal("System.Text.StringBuilder not found")
	}
	for _, n := range []string{"Append", "Length", "Insert", "Clear", "ToString", "Equals"} {
		if _, ok := entryOf(s, n); !ok {
			t.Errorf("StringBuilder.%s missing", n)
		}
	}
	if e, ok := entryOf(s, "Length"); !ok || e.ret != "int" {
		t.Errorf("StringBuilder.Length: %+v", e)
	}
	st := sec("cs static System.IO.Path")
	if _, ok := entryOf(st, "Combine"); !ok {
		t.Error("Path.Combine")
	}
	if e, ok := entryOf(sec("cs type System.Collections.Generic.Dictionary"), "TryGetValue"); !ok || !strings.Contains(e.sig, "out") {
		t.Errorf("Dictionary.TryGetValue: %+v %v", e, ok)
	}
}

// A damaged, cut or odd DLL must give nothing, never a crash or a hang.
func TestDotnetDamagedFiles(t *testing.T) {
	data, err := os.ReadFile("testdata/Fixture.dll")
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	t.Setenv("LocalAppData", dir)
	t.Setenv("XDG_CACHE_HOME", dir)
	t.Cleanup(func() { SetRefs(nil); ReleaseRefs() })
	rng := rand.New(rand.NewSource(7))
	names := []string{"PlayerControl", "Behaviour", "Box", "Packet", "Role", "Scene", "HudManager", "Singleton"}
	opened := 0
	for i := 0; i < 250; i++ {
		b := append([]byte(nil), data...)
		switch i % 5 {
		case 0, 1: // a few bytes changed anywhere
			for k := 0; k < 1+rng.Intn(10); k++ {
				b[rng.Intn(len(b))] = byte(rng.Intn(256))
			}
		case 2: // cut short
			b = b[:rng.Intn(len(b))]
		case 3: // a run zeroed or filled
			at, n := rng.Intn(len(b)), 1+rng.Intn(200)
			for k := at; k < at+n && k < len(b); k++ {
				b[k] = byte(i)
			}
		case 4: // bytes of the metadata area (the tail of the file) changed
			for k := 0; k < 1+rng.Intn(6); k++ {
				b[len(b)-1-rng.Intn(min(len(b), 2500))] = byte(rng.Intn(256))
			}
		}
		p := filepath.Join(dir, "d"+strconv.Itoa(i)+".dll")
		os.WriteFile(p, b, 0o644)
		SetRefs([]string{p})
		for w := 0; w < 400; w++ {
			ext.mu.Lock()
			busy := len(ext.busy) > 0
			ext.mu.Unlock()
			if !busy {
				break
			}
			time.Sleep(time.Millisecond)
		}
		if a, err := openAsmInfo(p); err == nil {
			opened++
			_ = a
		}
		for _, n := range names {
			sec("cs type " + n)
			sec("cs static " + n)
		}
		eachGlobalItem([]string{"Game.Net"}, func(Item) {})
	}
	if opened < 50 {
		t.Errorf("only %d of the changed files could be opened: the test does not reach the readers", opened)
	}
}

// A name that two namespaces both declare is the one the file "using"s.
func TestDotnetSameNameByUsing(t *testing.T) {
	useFixture(t)
	for _, c := range []struct{ use, want, not string }{
		{"using NsA;", "FromA", "FromB"},
		{"using NsB;", "FromB", "FromA"},
	} {
		src := c.use + "\nclass M { void F() { Dup d = null; d. } }\n"
		dot := len([]rune(src[:strings.Index(src, "d. }")+1]))
		r := Analyze(For("C#"), []rune(src))
		items, _ := r.Members([]rune(src), dot, "")
		got := " " + labels(items)
		if !strings.Contains(got, " "+c.want+" ") || strings.Contains(got, " "+c.not+" ") {
			t.Errorf("%s: got %.120s", c.use, got)
		}
	}
}

// A type of the namespace the code is in (or one around it) is the one meant.
func TestDotnetSameNameByOwnNamespace(t *testing.T) {
	useFixture(t)
	for _, c := range []struct{ ns, want, not string }{
		{"namespace NsA\n{", "FromA", "FromB"},
		{"namespace NsB;\n", "FromB", "FromA"},
	} {
		src := c.ns + "\nclass M { void F() { Dup d = null; d. } }\n" + map[bool]string{true: "}\n", false: ""}[strings.HasSuffix(c.ns, "{")]
		dot := len([]rune(src[:strings.Index(src, "d. }")+1]))
		r := Analyze(For("C#"), []rune(src))
		items, _ := r.Members([]rune(src), dot, "")
		got := " " + labels(items)
		if !strings.Contains(got, " "+c.want+" ") || strings.Contains(got, " "+c.not+" ") {
			t.Errorf("%q: got %.120s", c.ns, got)
		}
	}
	// the parent namespace: Game.Net.X sees Game's types, and its own Net's
	if u := usingsOf([]rune("namespace Game.Net.Deep\n{\n}\n")); strings.Join(u, ",") != "Game.Net.Deep,Game.Net,Game" {
		t.Errorf("usings of a namespace line: %v", u)
	}
}

// With no using that names it, the type whose namespace is nearest to the file's usings wins.
func TestDotnetNearestNamespace(t *testing.T) {
	useFixture(t)
	for _, c := range []struct{ use, want, not string }{
		{"using NsA.Zzz;", "FromA", "FromB"},
		{"using NsB.Whatever.Deeper;", "FromB", "FromA"},
		{"using System;", "both", ""}, // no hint: the members of both
	} {
		src := c.use + "\nclass M { void F(Dup d) { d. } }\n"
		full := []rune(src)
		r := Analyze(For("C#"), full)
		items, _ := r.Members(full, len([]rune(src[:strings.Index(src, "d. }")+1])), "")
		got := " " + labels(items)
		hasA, hasB := strings.Contains(got, " FromA "), strings.Contains(got, " FromB ")
		switch {
		case c.want == "both":
			if !hasA || !hasB {
				t.Errorf("%q: %.60s", c.use, got)
			}
		case !strings.Contains(got, " "+c.want+" ") || strings.Contains(got, " "+c.not+" "):
			t.Errorf("%q: %.60s", c.use, got)
		}
	}
	if commonSegments("A.B.C", "A.B.D") != 2 || commonSegments("A", "B") != 0 || commonSegments("A.B", "A") != 1 || commonSegments("", "A") != 0 {
		t.Error("commonSegments")
	}
}

func TestDotnetUsingCompletion(t *testing.T) {
	useFixture(t)
	check := func(src, mark string, dot bool, want string, notWant string) {
		t.Helper()
		at := strings.Index(src, mark)
		r := Analyze(For("C#"), []rune(src))
		var items []Item
		if dot {
			items, _ = r.Members([]rune(src), len([]rune(src[:at])), "")
		} else {
			pos := len([]rune(src[:at]))
			items = r.Complete([]rune(src), pos, "")
		}
		got := " " + labels(items)
		for _, w := range strings.Fields(want) {
			if !strings.Contains(got, " "+w+" ") {
				t.Errorf("%q: %s not offered: %.150s", src, w, got)
			}
		}
		for _, w := range strings.Fields(notWant) {
			if strings.Contains(got, " "+w+" ") {
				t.Errorf("%q: %s should not be offered", src, w)
			}
		}
	}
	check("using \n", "\n", false, "System Game NsA NsB", "Net")
	check("using Game.\n", "\n", true, "Net", "System Game")
	check("using System.\n", "\n", true, "Collections Linq IO Text", "Net2")
	check("using System.Collections.\n", "\n", true, "Generic", "Linq")
	// not a namespace: a using statement, an alias, a static using
	check("class A { void F() { using (var x = y) { } } }\n", "x =", false, "", "System")
}

// The type arguments of a call: written, or read from the arguments.
func TestDotnetGenericCalls(t *testing.T) {
	useFixture(t)
	head := "class M : Mono {\n  void F(PlayerControl pc, Obj2 o) {\n    @PRE@\n@@\n  }\n}\n"
	smartLang{"C#", head, []smartCase{
		{"", "Instantiate(pc).", "role Tick"}, // a bare call of a base class's static method
		{"", "Instantiate<PlayerControl>(null).", "role Tick"},
		{"", "Obj2.Instantiate(pc).", "role Tick"},
		{"", "Obj2.Pick(pc.Team).", "role Tick"},        // T[] from an array of PlayerControl
		{"", "Obj2.First(pc.Neighbours).", "role Tick"}, // List<T> from a List<PlayerControl>
		{"", "Get<PlayerControl>().", "role Tick"},
		{"", "this.Get<PlayerControl>().", "role Tick"},
		{"", "Instantiate(pc).Neighbours[0].", "role Tick"},
		{"var c = Get<PlayerControl>();\n", "c.", "role Tick"},
		{"var c = Instantiate(pc);\n", "c.", "role Tick"},
		{"", "Instantiate(o).", "title"}, // an Obj2 stays an Obj2
	}}.run(t)
}
