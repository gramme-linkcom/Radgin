package core

import (
	"fmt"
	"os"
	"strings"
	"testing"
	"time"
)

const testSrc = `#include <bits/stdc++.h>
using namespace std;
int main() {
    int n;
    cin >> n;
    vector<int> v(n);
    string s = "hello";
    vector<vector<int>> g(2, vector<int>(2, 7));
    for (int i = 0; i < n; i++) v[i] = i * i;
    long long sum = 0;
    for (int x : v) sum += x;
    cout << sum << endl;
    return 0;
}
`

func TestMIParse(t *testing.T) {
	r, ok := parseMILine(`12^done,variables=[{name="n",type="int",value="3"},{name="s",type="std::string"}],x="a\"b\\c\101"`)
	if !ok || r.token != 12 || r.class != "done" {
		t.Fatalf("bad record %+v", r)
	}
	vs := r.results["variables"].([]any)
	if len(vs) != 2 || miStr(vs[0].(map[string]any), "value") != "3" {
		t.Fatalf("vars %+v", vs)
	}
	if miStr(r.results, "x") != `a"b\cA` {
		t.Fatalf("cstring %q", miStr(r.results, "x"))
	}
	r, _ = parseMILine(`^done,stack=[frame={level="0",func="main",line="5"},frame={level="1",func="f"}]`)
	if len(r.results["stack"].([]any)) != 2 {
		t.Fatal("stack")
	}
}

func TestJudge(t *testing.T) {
	a := New()
	res := a.RunTests(testSrc, []TestCase{{"3\n", "5\n"}, {"4\n", "13"}, {"2\n", ""}})
	if !res.Compile.OK {
		t.Fatal(res.Compile.Output)
	}
	got := []string{res.Results[0].Verdict, res.Results[1].Verdict, res.Results[2].Verdict}
	if strings.Join(got, ",") != "AC,WA,OK" {
		t.Fatalf("verdicts %v", got)
	}
	bad := a.Compile("int main(){ return x; }")
	if bad.OK || len(bad.Diagnostics) == 0 || bad.Diagnostics[0].Line != 1 {
		t.Fatalf("diag %+v", bad)
	}
	tle := a.Run("int main(){ volatile long long x=0; while(true) x++; }", "")
	if tle.Result.Status != "TLE" {
		t.Fatalf("tle %+v", tle.Result)
	}
	re := a.Run("#include <vector>\nint main(){ std::vector<int> v; return v.at(5); }", "")
	if re.Result.Status != "RE" {
		t.Fatalf("re %+v", re.Result)
	}
	if !outputsMatch("0.3333333", "0.333333333") || outputsMatch("1", "2") {
		t.Fatal("float compare")
	}
}

func TestDebugger(t *testing.T) {
	a := New()
	events := make(chan [2]any, 100)
	a.Emit = func(name string, d interface{}) {
		if name == "debug:log" || name == "debug:running" || name == "pch:status" {
			return
		}
		events <- [2]any{name, d}
	}
	wait := func(want string) any {
		select {
		case e := <-events:
			if e[0] != want {
				t.Fatalf("want %s got %v %+v", want, e[0], e[1])
			}
			return e[1]
		case <-time.After(30 * time.Second):
			t.Fatalf("timeout waiting %s", want)
		}
		return nil
	}
	c, err := a.DebugStart(testSrc, "3\n", []int{10}, nil)
	if err != nil || !c.OK {
		t.Fatal(err, c.Output)
	}
	st := wait("debug:stopped").(DebugState)
	t.Logf("stop: %+v", st)
	if st.Line != 10 || !st.InMain {
		t.Fatalf("expected line 10, got %+v", st)
	}
	vals := map[string]string{}
	for _, v := range st.Locals {
		vals[v.Name] = v.Value
	}
	if vals["n"] != "3" || !strings.Contains(vals["v"], "{0, 1, 4}") || vals["s"] != `"hello"` || !strings.Contains(vals["g"], "{7, 7}") {
		t.Fatalf("locals %+v", vals)
	}
	if w := a.DebugEval("v[2] + n"); w != "7" {
		t.Fatalf("eval %q", w)
	}
	if err := a.DebugCommand("next"); err != nil {
		t.Fatal(err)
	}
	st = wait("debug:stopped").(DebugState)
	if st.Line != 11 {
		t.Fatalf("after next: %+v", st)
	}
	a.DebugSetBreakpoint(10, false, BPSpec{})
	a.DebugCommand("continue")
	ex := wait("debug:exited").(DebugExit)
	t.Logf("exit: %+v", ex)
	if ex.ExitCode != 0 || strings.TrimSpace(ex.Output) != "5" {
		t.Fatalf("exit %+v", ex)
	}
}

func TestFetchAtCoder(t *testing.T) {
	if os.Getenv("NET") == "" {
		t.Skip("set NET=1")
	}
	a := New()
	r, err := a.FetchSamples("abc300a")
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("%s TL=%d tests=%d first=%q/%q", r.Title, r.TimeLimitMs, len(r.Tests), r.Tests[0].Input, r.Tests[0].Expected)
}

func TestPCH(t *testing.T) {
	skipTimedOnCI(t)
	a := New()
	a.settings.UsePCH = false
	src := func(n int) string {
		return fmt.Sprintf("#include <bits/stdc++.h>\nusing namespace std;\nint main(){ vector<int> v(%d); cout << v.size() << endl; }\n", n)
	}
	t0 := time.Now()
	if r := a.Compile(src(time.Now().Nanosecond())); !r.OK {
		t.Fatal(r.Output)
	}
	without := time.Since(t0)

	a.settings.UsePCH = true
	for _, fl := range []string{a.settings.Flags, a.settings.DebugFlags} {
		t1 := time.Now()
		<-a.buildPCH(fl)
		_, _, gch := a.pchPaths(fl)
		if _, err := os.Stat(gch); err != nil {
			t.Fatal("gch not built for", fl)
		}
		t.Logf("PCH build for %q: %v", fl, time.Since(t1))
	}
	t2 := time.Now()
	r := a.Compile(src(time.Now().Nanosecond() + 1))
	with := time.Since(t2)
	if !r.OK {
		t.Fatal(r.Output)
	}
	// Debug build with PCH must still be debuggable and run correctly.
	if res := a.RunTests(src(7), []TestCase{{"", "7"}}); res.Results[0].Verdict != "AC" {
		t.Fatalf("%+v", res.Results[0])
	}
	t.Logf("compile without PCH: %v, with PCH: %v", without, with)
	if with >= without {
		t.Errorf("PCH did not speed up compile")
	}
}

const loopSrc = `#include <cstdio>
int main() {
    int s = 0;
    for (int i = 0; i < 5; i++) {
        s += i;
    }
    std::printf("%d\n", s);
    return 0;
}
`

// TestDebuggerConditions: a condition stops only when it is true; a logpoint
// prints its message and never stops.
func TestDebuggerConditions(t *testing.T) {
	a := New()
	events := make(chan [2]any, 200)
	a.Emit = func(name string, d interface{}) {
		if name == "debug:running" || name == "pch:status" {
			return
		}
		events <- [2]any{name, d}
	}
	collect := func() (stops []DebugState, log string, ex DebugExit) {
		for {
			select {
			case e := <-events:
				switch e[0] {
				case "debug:stopped":
					st := e[1].(DebugState)
					stops = append(stops, st)
					if len(stops) > 10 {
						t.Fatal("stopped too often")
					}
					a.DebugCommand("continue")
				case "debug:log":
					log += e[1].(string)
				case "debug:exited":
					return stops, log, e[1].(DebugExit)
				}
			case <-time.After(30 * time.Second):
				t.Fatalf("timeout; stops %d log %q", len(stops), log)
			}
		}
	}
	c, err := a.DebugStart(loopSrc, "", []int{5}, map[int]BPSpec{5: {Cond: "i == 3"}})
	if err != nil || !c.OK {
		t.Fatal(err, c.Output)
	}
	stops, _, ex := collect()
	if len(stops) != 1 || stops[0].Line != 5 || ex.ExitCode != 0 {
		t.Fatalf("condition: %d stops %+v, exit %+v", len(stops), stops, ex)
	}
	c, err = a.DebugStart(loopSrc, "", []int{5}, map[int]BPSpec{5: {Hit: "4"}})
	if err != nil || !c.OK {
		t.Fatal(err, c.Output)
	}
	if stops, _, _ = collect(); len(stops) != 1 { // hits 4 and 5 of 5: two stops
		if len(stops) != 2 {
			t.Fatalf("hit count: %d stops", len(stops))
		}
	}
	c, err = a.DebugStart(loopSrc, "", []int{5}, map[int]BPSpec{5: {Log: "i={i} s={s}"}})
	if err != nil || !c.OK {
		t.Fatal(err, c.Output)
	}
	stops, log, ex := collect()
	if len(stops) != 0 || !strings.Contains(log, "i=0 s=0") || !strings.Contains(log, "i=4 s=6") || strings.TrimSpace(ex.Output) != "10" {
		t.Fatalf("logpoint: %d stops, log %q, exit %+v", len(stops), log, ex)
	}
}
