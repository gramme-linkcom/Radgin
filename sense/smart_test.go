package sense

import (
	"strings"
	"testing"
)

// What completion follows after a dot in each language: the members of a
// class of the file and of the classes it inherits from, what a function or
// a method returns, and the types written inside <...> / [...] / Vec<...>.
type smartCase struct {
	pre  string // a line put before the expression (a loop head, a declaration)
	expr string // ends in "."
	want string // names that must be offered, space separated
}

type smartLang struct {
	lang, head string // head: where the expression goes is "@PRE@\n@@"
	cases      []smartCase
}

func (l smartLang) run(t *testing.T) {
	for _, c := range l.cases {
		src := strings.Replace(l.head, "@PRE@\n", c.pre, 1)
		at := strings.Index(src, "@@")
		src = strings.Replace(src, "@@", c.expr, 1)
		dot := len([]rune(src[:at+len(c.expr)-1]))
		if strings.HasSuffix(c.expr, "::") {
			dot-- // the editor passes the first ':'
		}
		r := Analyze(For(l.lang), []rune(src))
		items, ok := r.Members([]rune(src), dot, "")
		got := " " + labels(items)
		for _, w := range strings.Fields(c.want) {
			if !ok || !strings.Contains(got, " "+w+" ") {
				t.Errorf("%s %q%s: want %s, got ok=%v %.90s", l.lang, strings.TrimSpace(c.pre), c.expr, w, ok, got)
				break
			}
		}
	}
}

func TestSmartPython(t *testing.T) {
	smartLang{"Python", `class Animal:
    def __init__(self, name: str):
        self.name = name

    def get_name(self) -> str:
        return self.name

    def speak(self):
        pass


class Cat(Animal):
    def purr(self):
        pass

    def me(self) -> "Cat":
        return self

    def friends(self) -> list[Animal]:
        return []


def make() -> Cat:
    return Cat("x")


def main():
    c = Cat("tama")
    nums: list[int] = [1, 2]
    d: dict[str, Cat] = {}
    @PRE@
    @@
`, []smartCase{
		{"", "c.", "purr speak get_name"},
		{"", "c.get_name().", "upper split"},
		{"", "c.me().", "purr speak"},
		{"", "make().", "purr speak"},
		{"", "nums[0].", "bit_length"},
		{"", "d[\"a\"].", "purr"},
		{"", "c.friends()[0].", "speak"},
		{"    for k in nums:\n        ", "k.", "bit_length"},
		{"    for k in d.values():\n        ", "k.", "purr"},
	}}.run(t)
}

func TestSmartTypeScript(t *testing.T) {
	smartLang{"TypeScript", `class Animal {
  name: string;
  constructor(name: string) { this.name = name; }
  getName(): string { return this.name; }
  speak(): void {}
}
class Cat extends Animal {
  purr(): void {}
  me(): Cat { return this; }
  friends(): Animal[] { return []; }
}
function make(): Cat { return new Cat("x"); }
function main() {
  const c = new Cat("tama");
  const nums: number[] = [1, 2];
  const m: Map<string, Cat> = new Map();
  @PRE@
  @@
}
`, []smartCase{
		{"", "c.", "purr speak getName"},
		{"", "c.getName().", "toUpperCase split"},
		{"", "c.me().", "purr speak"},
		{"", "make().", "purr speak"},
		{"", "nums[0].", "toFixed"},
		{"", "m.get(\"a\").", "purr"},
		{"", "c.friends()[0].", "speak"},
		{"  for (const k of nums) {\n    ", "k.", "toFixed"},
	}}.run(t)
}

func TestSmartGo(t *testing.T) {
	smartLang{"Go", `package main

type Animal struct {
	Name string
}

func (a *Animal) GetName() string { return a.Name }
func (a *Animal) Speak()          {}

type Cat struct {
	Animal
	Age int
}

func (c *Cat) Purr()      {}
func (c *Cat) Me() *Cat   { return c }
func NewCat() *Cat        { return &Cat{} }

func main() {
	c := NewCat()
	var d Cat
	m := map[string]*Cat{}
	cats := []*Cat{}
	@PRE@
	@@
}
`, []smartCase{
		{"", "c.", "Purr Speak Name Age"},
		{"", "d.", "Purr Speak Name"},
		{"", "c.Me().", "Purr Speak"},
		{"", "NewCat().", "Purr Speak"},
		{"", "m[\"a\"].", "Purr"},
		{"", "cats[0].", "Purr"},
		{"", "c.Animal.", "Speak GetName"},
		{"\tfor _, k := range cats {\n\t\t", "k.", "Purr"},
	}}.run(t)
}

func TestSmartRust(t *testing.T) {
	smartLang{"Rust", `use std::collections::HashMap;

struct Animal { name: String }
impl Animal {
    fn get_name(&self) -> String { self.name.clone() }
    fn speak(&self) {}
}

struct Cat { age: i32 }
impl Cat {
    fn new() -> Cat { Cat { age: 1 } }
    fn purr(&self) {}
    fn me(&self) -> &Cat { self }
}

fn make() -> Cat { Cat::new() }

fn main() {
    let c = Cat::new();
    let v: Vec<Cat> = Vec::new();
    let m: HashMap<String, Cat> = HashMap::new();
    @PRE@
    @@
}
`, []smartCase{
		{"", "c.", "purr me age"},
		{"", "Cat::", "new purr"},
		{"", "c.me().", "purr"},
		{"", "make().", "purr"},
		{"", "v[0].", "purr"},
		{"", "v.get(0).unwrap().", "purr"},
		{"", "m.get(\"a\").unwrap().", "purr"},
		{"", "v.first().unwrap().", "purr"},
		{"    for k in &v {\n        ", "k.", "purr"},
	}}.run(t)
}

func TestSmartJava(t *testing.T) {
	smartLang{"Java", `import java.util.*;
class Animal {
	protected String name;
	String getName() { return name; }
	void speak() {}
}
class Cat extends Animal {
	void purr() {}
	Cat self() { return this; }
	List<Animal> friends() { return null; }
}
class Main {
	static Cat make() { return new Cat(); }
	public static void main(String[] args) {
		Cat c = new Cat();
		Animal a = c;
		List<Cat> list = new ArrayList<>();
		Map<String, List<Cat>> m = new HashMap<>();
		Optional<Cat> o = Optional.empty();
		@PRE@
		@@
	}
}
`, []smartCase{
		{"", "c.", "purr self speak getName name"},
		{"", "a.", "speak getName"},
		{"", "c.getName().", "trim length"},
		{"", "c.self().", "purr speak"},
		{"", "make().", "purr speak"},
		{"", "list.get(0).", "purr speak"},
		{"", "m.get(\"a\").", "add get"},
		{"", "m.get(\"a\").get(0).", "purr"},
		{"", "c.friends().get(0).", "speak"},
		{"", "o.get().", "purr"},
		{"", "m.values().", "size"},
		{"\t\tfor (Cat k : list) {\n\t\t\t", "k.", "purr"},
		{"\t\tfor (var k : list) {\n\t\t\t", "k.", "purr"},
	}}.run(t)
}

func TestSmartCSharp(t *testing.T) {
	smartLang{"C#", `using System.Collections.Generic;
using System.Linq;
class Animal {
    public string Name;
    public string GetName() { return Name; }
    public void Speak() {}
}
class Cat : Animal {
    public void Purr() {}
    public Cat Me() { return this; }
    public List<Animal> Friends() { return null; }
}
class Program {
    static Cat Make() { return new Cat(); }
    static void Main() {
        Cat c = new Cat();
        List<Cat> list = new List<Cat>();
        Dictionary<string, Cat> d = new Dictionary<string, Cat>();
        @PRE@
        @@
    }
}
`, []smartCase{
		{"", "c.", "Purr Speak GetName Name"},
		{"", "c.GetName().", "Trim Length"},
		{"", "c.Me().", "Purr Speak"},
		{"", "Make().", "Purr Speak"},
		{"", "list[0].", "Purr Speak"},
		{"", "d[\"a\"].", "Purr Speak"},
		{"", "list.First().", "Purr"},
		{"", "c.Friends()[0].", "Speak"},
		{"        foreach (var k in list) {\n            ", "k.", "Purr"},
	}}.run(t)
}
