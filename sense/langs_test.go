package sense

import (
	"strings"
	"testing"
)

// memberCase: the members offered after the n-th "expr" in src include want.
type memberCase struct {
	expr string
	n    int
	want string
}

func checkMembers(t *testing.T, lang, src string, cases []memberCase) {
	t.Helper()
	r := Analyze(For(lang), []rune(src))
	for _, c := range cases {
		dot := at(src, c.expr, c.n) - 1
		if strings.HasSuffix(c.expr, "::") {
			dot--
		}
		items, ok := r.Members([]rune(src), dot, "")
		if got := labels(items); !ok || !strings.Contains(" "+got, " "+c.want+" ") {
			t.Errorf("%s %q: %v %s", lang, c.expr, ok, got)
		}
	}
}

func TestJavaMembers(t *testing.T) {
	src := `import java.util.*;

public class Main {
	static class Point {
		int x, y;
		int dist() { return x + y; }
	}

	public static void main(String[] args) {
		Scanner sc = new Scanner(System.in);
		int n = sc.nextInt();
		List<Integer> list = new ArrayList<>();
		Map<String, Integer> cnt = new HashMap<>();
		String[] parts = sc.nextLine().split(" ");
		StringBuilder sb = new StringBuilder();
		Point p = new Point();
		var q = new ArrayDeque<Integer>();
		System.out.println(n);
		System.out.
		sc.
		list.
		cnt.
		parts.
		sb.append(1).
		p.
		q.
		Math.
		sc.nextLine().
		args.
	}
}
`
	checkMembers(t, "Java", src, []memberCase{
		{"System.", 1, "out"},
		{"System.out.", 2, "println"},
		{"System.out.", 2, "printf"},
		{"\t\tsc.", 1, "nextInt"},
		{"\t\tlist.", 1, "add"},  // List < Collection
		{"\t\tlist.", 1, "size"}, // from Collection
		{"\t\tcnt.", 1, "getOrDefault"},
		{"\t\tparts.", 1, "length"},
		{"sb.append(1).", 1, "reverse"},
		{"\t\tp.", 1, "dist"}, // the file's own class
		{"\t\tq.", 1, "pollFirst"},
		{"Math.", 1, "max"},
		{"sc.nextLine().", 2, "split"},
		{"args.", 1, "length"},
	})
}

func TestCSharpMembers(t *testing.T) {
	src := `using System;
using System.Collections.Generic;

class Program {
	static void Main() {
		var list = new List<int>();
		string s = Console.ReadLine();
		Dictionary<string, int> d = new Dictionary<string, int>();
		Console.
		list.
		s.
		d.
		string.
		Console.ReadLine().Split(' ').
	}
}
`
	checkMembers(t, "C#", src, []memberCase{
		{"\t\tConsole.", 1, "WriteLine"},
		{"\t\tlist.", 1, "Add"},
		{"\t\tlist.", 1, "Select"}, // LINQ
		{"\t\ts.", 1, "Substring"},
		{"\t\td.", 1, "ContainsKey"},
		{"\t\tstring.", 1, "Join"},
		{"Split(' ').", 1, "Length"},
	})
}

func TestGoMembers(t *testing.T) {
	src := `package main

import (
	"bufio"
	"fmt"
	"os"
	"strings"
)

func main() {
	sc := bufio.NewScanner(os.Stdin)
	w := bufio.NewWriter(os.Stdout)
	var sb strings.Builder
	fmt.
	sc.
	w.
	sb.
	strings.
}
`
	checkMembers(t, "Go", src, []memberCase{
		{"\tfmt.", 1, "Println"},
		{"\tsc.", 1, "Scan"},
		{"\tw.", 1, "Flush"},
		{"\tsb.", 1, "WriteString"},
		{"\tstrings.", 1, "Split"},
	})
}

func TestRustMembers(t *testing.T) {
	src := `use std::io;
use std::collections::HashMap;

fn main() {
    let mut v = Vec::new();
    let mut s = String::new();
    let mut m: HashMap<i32, i32> = HashMap::new();
    let it = v.iter();
    Vec::
    v.
    s.
    m.
    it.
    io::stdin().
    s.trim().split_whitespace().
}
`
	checkMembers(t, "Rust", src, []memberCase{
		{"    Vec::", 1, "with_capacity"},
		{"    v.", 1, "push"},
		{"    s.", 1, "push_str"},
		{"    m.", 1, "entry"},
		{"    it.", 1, "collect"},
		{"io::stdin().", 1, "read_line"},
		{"split_whitespace().", 1, "map"},
	})
}

// The dictionaries are read a section at a time: using Java reads none of
// Rust's, and asking for System reads System, not every Java section.
func TestDictReadOnDemand(t *testing.T) {
	if sec("java static System") == nil || sec("java type PrintStream") == nil {
		t.Fatal("java sections")
	}
	dictMu.Lock()
	defer dictMu.Unlock()
	n := 0
	for name := range dictCache {
		if strings.HasPrefix(name, "java ") {
			n++
		}
	}
	spans := len(dictIdx[&dictJava].spans)
	if n >= spans {
		t.Errorf("read %d of %d java sections", n, spans)
	}
}

// A constructor's parameters are not members of the class (they were listed
// after "c."), and a method shows what it returns, not just "()".
func TestJavaConstructor(t *testing.T) {
	src := `class Animal {
	String name;
	Animal(String name) { this.name = name; }
}

class Cat extends Animal {
	public Cat(String n) {
		super(n);
	}
	public void speak() {}
	int count(int a, int b) { return a + b; }
}

class Main {
	public static void main(String[] args) {
		Cat c = new Cat("Tama");
		c.
	}
}
`
	r := Analyze(For("Java"), []rune(src))
	items, ok := r.Members([]rune(src), at(src, "c.", 1)-1, "")
	if !ok {
		t.Fatal("no members")
	}
	got := map[string]string{}
	for _, it := range items {
		got[it.Label] = it.Detail
	}
	if _, bad := got["n"]; bad {
		t.Errorf("the constructor's parameter n is a member: %v", got)
	}
	if got["speak"] != "() -> void" || got["count"] != "(int a, int b) -> int" {
		t.Errorf("details: %q %q", got["speak"], got["count"])
	}
	if _, ok := got["Cat"]; ok {
		t.Errorf("the constructor is a member: %v", got)
	}
}
