package sense

// Programs as people write them for contests: reading input, collections, loops. Each case is an
// expression ending in "." and the members that must be offered there.

import "testing"

func TestTypicalJavaPython(t *testing.T) {
	smartLang{"Java", `import java.util.*;
import java.io.*;

public class Main {
	static int[] dp = new int[100];
	static List<int[]> edges = new ArrayList<>();
	public static void main(String[] args) throws IOException {
		BufferedReader br = new BufferedReader(new InputStreamReader(System.in));
		Scanner sc = new Scanner(System.in);
		StringBuilder sb = new StringBuilder();
		Map<String, List<Integer>> g = new HashMap<>();
		PriorityQueue<long[]> pq = new PriorityQueue<>();
		@PRE@
		@@
	}
}
`, []smartCase{
		{"", "br.", "readLine"},
		{"", "sc.", "nextInt"},
		{"", "sb.", "append"},
		{"", "sb.append(1).", "append"},
		{"", "g.", "computeIfAbsent"},
		{"", "g.get(\"a\").", "add"},
		{"", "g.keySet().", "size"},
		{"", "g.entrySet().", "size"},
		{"", "pq.", "poll"},
		{"", "pq.poll().", "clone"},
		{"", "edges.get(0).", "length"},
		{"", "dp.", "length"},
		{"", "br.readLine().", "split trim"},
		{"", "br.readLine().split(\" \").", "length"},
		{"\t\tString line = br.readLine();\n\t\t", "line.", "charAt split"},
		{"\t\tStringTokenizer st = new StringTokenizer(br.readLine());\n\t\t", "st.", "nextToken"},
		{"\t\tfor (Map.Entry<String, List<Integer>> e : g.entrySet()) {\n\t\t\t", "e.", "getKey getValue"},
		{"\t\tfor (Map.Entry<String, List<Integer>> e : g.entrySet()) {\n\t\t\t", "e.getValue().", "add size"},
		{"\t\tfor (int[] e : edges) {\n\t\t\t", "e.", "length"},
		{"\t\tvar list = new ArrayList<String>();\n\t\t", "list.get(0).", "length"},
		{"\t\tint[][] grid = new int[3][3];\n\t\t", "grid[0].", "length"},
		{"\t\tint n = Integer.parseInt(\"3\");\n\t\t", "Math.", "max min abs"},
		{"", "Arrays.", "sort fill"},
		{"", "Collections.", "sort reverse"},
		{"", "System.out.", "println printf"},
		{"", "String.", "valueOf join format"},
		{"", "Integer.", "parseInt MAX_VALUE"},
		{"\t\tlong x = 5;\n\t\t", "Long.", "parseLong"},
		{"\t\tDeque<Integer> dq = new ArrayDeque<>();\n\t\t", "dq.", "pollFirst peekLast"},
		{"\t\tDeque<Integer> dq = new ArrayDeque<>();\n\t\t", "dq.peekFirst().", "intValue"},
		{"\t\tTreeMap<Integer, String> tm = new TreeMap<>();\n\t\t", "tm.firstEntry().", "getKey getValue"},
		{"\t\tSet<String> s = new HashSet<>();\n\t\t", "s.", "contains add"},
		{"\t\tOptional<String> o = Optional.of(\"a\");\n\t\t", "o.get().", "length"},
		{"\t\tList<String> l = new ArrayList<>();\n\t\t", "l.stream().", "map filter collect"},
		{"\t\tList<String> l = new ArrayList<>();\n\t\t", "l.stream().filter(x -> true).", "map count"},
	}}.run(t)
	smartLang{"Python", `import sys
from collections import defaultdict, deque, Counter
import heapq

def main():
    input = sys.stdin.readline
    n = int(input())
    a = list(map(int, input().split()))
    d = defaultdict(list)
    q = deque()
    c = Counter(a)
    s = set()
    pairs = []
    @PRE@
    @@
`, []smartCase{
		{"", "a.", "append sort"},
		{"", "d.", "keys items"},
		{"", "d[1].", "append"},
		{"", "q.", "popleft appendleft"},
		{"", "c.", "most_common"},
		{"", "s.", "add discard"},
		{"", "input().", "split strip"},
		{"", "input().split().", "append"},
		{"", "sys.stdin.", "readline read"},
		{"", "sys.", "stdin stdout setrecursionlimit"},
		{"", "heapq.", "heappush heappop"},
		{"    for i, x in enumerate(a):\n        ", "x.", "bit_length"},
		{"    for i, x in enumerate(a):\n        ", "i.", "bit_length"},
		{"    for x, y in pairs:\n        ", "x.", ""},
		{"    for k, v in d.items():\n        ", "v.", "append"},
		{"    s2 = input().strip()\n    ", "s2.", "split upper"},
		{"    x = [int(v) for v in input().split()]\n    ", "x.", "append"},
		{"    x = sorted(a)\n    ", "x.", "append"},
		{"    x = a[1:3]\n    ", "x.", "append"},
		{"    x = \" \".join(map(str, a))\n    ", "x.", "split"},
		{"    x = max(a)\n    ", "x.", "bit_length"},
		{"    x = len(a)\n    ", "x.", "bit_length"},
		{"    x = dict()\n    ", "x.", "items"},
		{"    x = [[0]*3 for _ in range(3)]\n    ", "x[0].", "append"},
		{"    x = (1, 2)\n    ", "x.", "count"},
		{"    x = 1.5\n    ", "x.", "is_integer"},
	}}.run(t)
}

func TestTypicalGoRust(t *testing.T) {
	smartLang{"Go", `package main

import (
	"bufio"
	"fmt"
	"os"
	"sort"
	"strings"
)

type Edge struct {
	to, cost int
}

type Graph struct {
	adj [][]Edge
	n   int
}

func NewGraph(n int) *Graph { return &Graph{n: n} }
func (g *Graph) Add(a, b int) { }

func main() {
	reader := bufio.NewReader(os.Stdin)
	writer := bufio.NewWriter(os.Stdout)
	sc := bufio.NewScanner(os.Stdin)
	g := NewGraph(3)
	var sb strings.Builder
	a := make([]int, 5)
	m := make(map[string][]int)
	e := Edge{1, 2}
	@PRE@
	@@
}
`, []smartCase{
		{"", "reader.", "ReadString"},
		{"", "writer.", "Flush WriteString"},
		{"", "sc.", "Scan Text"},
		{"", "g.", "Add"},
		{"", "g.adj[0].", ""},
		{"", "g.adj[0][0].", ""},
		{"", "e.", "to cost"},
		{"", "sb.", "WriteString"},
		{"", "fmt.", "Println Fprintln Sscanf"},
		{"", "sort.", "Ints Slice"},
		{"", "strings.", "Split Join"},
		{"", "os.", "Stdin Exit"},
		{"", "m[\"a\"].", ""},
		{"\tfor k, v := range m {\n\t\t", "k.", ""},
		{"\tfor _, ed := range g.adj[0] {\n\t\t", "ed.", "to cost"},
		{"\tfor i := range a {\n\t\t", "i.", ""},
		{"\tx, err := reader.ReadString('\\n')\n\t", "x.", ""},
	}}.run(t)
	smartLang{"Rust", `use std::io::{self, Read, Write, BufRead};
use std::collections::{HashMap, HashSet, BTreeMap, VecDeque, BinaryHeap};

struct Graph { adj: Vec<Vec<usize>>, n: usize }
impl Graph {
    fn new(n: usize) -> Self { Graph { adj: vec![vec![]; n], n } }
    fn add(&mut self, a: usize, b: usize) { self.adj[a].push(b); }
    fn degree(&self, v: usize) -> usize { self.adj[v].len() }
}

fn main() {
    let stdin = io::stdin();
    let mut input = String::new();
    stdin.lock().read_line(&mut input).unwrap();
    let n: usize = input.trim().parse().unwrap();
    let mut g = Graph::new(n);
    let mut dq: VecDeque<usize> = VecDeque::new();
    let mut heap = BinaryHeap::new();
    let mut m: HashMap<String, Vec<i32>> = HashMap::new();
    let v: Vec<i64> = input.split_whitespace().map(|x| x.parse().unwrap()).collect();
    @PRE@
    @@
}
`, []smartCase{
		{"", "g.", "add degree adj n"},
		{"", "g.adj[0].", "push len"},
		{"", "g.adj.", "push len"},
		{"", "dq.", "push_back pop_front"},
		{"", "dq.pop_front().", "unwrap is_some"},
		{"", "dq.pop_front().unwrap().", "pow abs"},
		{"", "m.", "insert get entry"},
		{"", "m.entry(\"a\".to_string()).", "or_insert"},
		{"", "m.entry(\"a\".to_string()).or_insert(vec![]).", "push"},
		{"", "input.", "trim split_whitespace"},
		{"", "input.trim().", "parse split"},
		{"", "v.", "iter len push"},
		{"", "v.iter().", "map sum"},
		{"", "v.iter().map(|x| x * 2).", "collect sum"},
		{"", "stdin.", "lock read_line"},
		{"", "stdin.lock().", "read_line lines"},
		{"", "io::", "stdin stdout"},
		{"", "std::", "cmp collections"},
		{"    for x in &v {\n        ", "x.", "abs pow"},
		{"    for (i, x) in v.iter().enumerate() {\n        ", "x.", "abs"},
		{"    while let Some(x) = dq.pop_front() {\n        ", "x.", "pow"},
		{"    let s = String::new();\n    ", "s.", "push_str len"},
		{"    let x = 5i64;\n    ", "x.", "pow abs"},
		{"    let x = n.min(3);\n    ", "x.", "pow"},
	}}.run(t)
}

func TestTypicalJSTSCSharp(t *testing.T) {
	smartLang{"JavaScript", `const fs = require('fs');
const lines = fs.readFileSync('/dev/stdin', 'utf8').trim().split('\n');
const [n, m] = lines[0].split(' ').map(Number);
const a = lines[1].split(' ').map(Number);
const map = new Map();
const set = new Set();
const grid = Array.from({ length: n }, () => Array(m).fill(0));
let s = "";
@PRE@
@@
`, []smartCase{
		{"", "lines.", "map filter push"},
		{"", "lines[0].", "split trim"},
		{"", "a.", "sort push"},
		{"", "map.", "get set has"},
		{"", "set.", "add has"},
		{"", "grid.", "map push"},
		{"", "s.", "split trim"},
		{"", "fs.", "readFileSync"},
		{"", "Math.", "max min floor"},
		{"", "Number.", "isInteger parseInt"},
		{"", "console.", "log error"},
		{"", "JSON.", "parse stringify"},
		{"", "Object.", "keys entries"},
		{"", "Array.", "from isArray"},
		{"", "lines.join('').", "split"},
		{"", "a.slice(0).", "sort"},
		{"", "a.map(x => x).", "filter"},
		{"for (const x of a) {\n  ", "x.", "toFixed"},
		{"for (const [k, v] of map) {\n  ", "k.", ""},
		{"", "new Date().", "getTime"},
		{"", "Number(1).", "toFixed"},
		{"", "String(1).", "padStart"},
		{"", "a.length.", "toFixed"},
		{"", "a[0].", "toFixed"},
	}}.run(t)
	smartLang{"TypeScript", `import * as fs from 'fs';
interface Point { x: number; y: number; label?: string }
class Stack<T> {
  private items: T[] = [];
  push(item: T): void { this.items.push(item); }
  pop(): T | undefined { return this.items.pop(); }
  get size(): number { return this.items.length; }
}
function dist(p: Point, q: Point): number { return 0; }
const pts: Point[] = [];
const st = new Stack<Point>();
const names: string[] = [];
const scores: Record<string, number> = {};
const lookup = new Map<string, Point>();
@PRE@
@@
`, []smartCase{
		{"", "pts[0].", "x y label"},
		{"", "pts.", "push map"},
		{"", "st.", "push pop size"},
		{"", "st.pop()!.", "x"},
		{"", "names[0].", "toUpperCase"},
		{"", "lookup.get('a')!.", "x"},
		{"", "scores.", ""},
		{"for (const p of pts) {\n  ", "p.", "x y"},
		{"const p: Point = { x: 1, y: 2 };\n", "p.", "x y"},
		{"", "pts.find(p => p.x > 0)!.", "x"},
		{"", "pts.filter(p => p.x > 0).", "map length"},
		{"", "pts.map(p => p.x).", "sort"},
	}}.run(t)
	smartLang{"C#", `using System;
using System.Collections.Generic;
using System.Linq;

class Node { public int Val; public Node Next; public List<Node> Kids = new List<Node>(); }

class Program {
    static void Main() {
        var n = int.Parse(Console.ReadLine());
        var a = Console.ReadLine().Split(' ').Select(int.Parse).ToArray();
        var list = new List<int>();
        var dict = new Dictionary<string, List<int>>();
        var q = new Queue<Node>();
        var sb = new System.Text.StringBuilder();
        Node root = new Node();
        @PRE@
        @@
    }
}
`, []smartCase{
		{"", "list.", "Add Count Sort"},
		{"", "dict.", "ContainsKey TryGetValue"},
		{"", "dict[\"a\"].", "Add Count"},
		{"", "q.", "Enqueue Dequeue"},
		{"", "q.Dequeue().", "Val Next Kids"},
		{"", "sb.", "Append ToString"},
		{"", "root.", "Val Next Kids"},
		{"", "root.Next.", "Val"},
		{"", "root.Kids[0].", "Val"},
		{"", "root.Kids.", "Add Count"},
		{"", "Console.", "ReadLine WriteLine"},
		{"", "Math.", "Max Min Abs"},
		{"", "a.", "Length Sum Max"},
		{"", "a.Select(x => x).", "ToList Where"},
		{"", "Console.ReadLine().", "Split Trim"},
		{"        foreach (var kv in dict) {\n            ", "kv.", "Key Value"},
		{"        foreach (var kv in dict) {\n            ", "kv.Value.", "Add Count"},
		{"        foreach (var x in list) {\n            ", "x.", "ToString"},
		{"        foreach (var k in root.Kids) {\n            ", "k.", "Val"},
		{"        int[] arr = new int[5];\n        ", "arr.", "Length"},
		{"        string s = \"abc\";\n        ", "s.", "Length Substring"},
		{"        long big = 1;\n        ", "big.", "ToString"},
	}}.run(t)
}
func TestTypicalForms(t *testing.T) {
	smartLang{"Java", `import java.util.*;
enum Color { RED, GREEN; int code() { return 1; } }
record Point(int x, int y) { int sum() { return x + y; } }
interface Shape { double area(); default String name() { return "s"; } }
class Circle implements Shape {
	public double area() { return 1; }
	static class Inner { int z; }
}
public class Main {
	public static void main(String[] args) {
		Point p = new Point(1, 2);
		Shape s = new Circle();
		Circle.Inner inner = new Circle.Inner();
		@PRE@
		@@
	}
}
`, []smartCase{
		{"", "Color.", "RED GREEN valueOf values"},
		{"", "Color.RED.", "code name ordinal"},
		{"", "p.", "x y sum"},
		{"", "s.", "area name"},
		{"", "inner.", "z"},
		{"", "new Circle().", "area name"},
		{"", "Circle.Inner.", ""},
	}}.run(t)
	smartLang{"C#", `using System;
using System.Collections.Generic;
public enum Dir { Up, Down }
public interface IShape { double Area(); }
public class Person {
    public string Name { get; set; }
    public int Age { get; private set; }
    public List<Person> Friends { get; } = new List<Person>();
    public static Person Create() { return new Person(); }
    public Person Clone() { return this; }
}
public record Pt(int X, int Y);
class Program {
    static void Main() {
        var p = new Person();
        var pt = new Pt(1, 2);
        @PRE@
        @@
    }
}
`, []smartCase{
		{"", "p.", "Name Age Friends Clone"},
		{"", "p.Friends[0].", "Name"},
		{"", "p.Name.", "Length Substring"},
		{"", "Person.", "Create"},
		{"", "Person.Create().", "Name"},
		{"", "Dir.", "Up Down"},
		{"", "pt.", "X Y"},
	}}.run(t)
	smartLang{"Python", `from dataclasses import dataclass
from typing import List, Dict, Optional

@dataclass
class P:
    x: int
    y: int = 0
    tags: List[str] = None

class Q:
    def __init__(self, name: str, items: List[int]):
        self.name = name
        self.items = items
        self.m: Dict[str, P] = {}

    @property
    def size(self) -> int:
        return len(self.items)

    @staticmethod
    def make() -> "Q":
        return Q("a", [])

def f(p: P, q: Optional[Q] = None) -> List[P]:
    @PRE@
    @@
`, []smartCase{
		{"", "p.", "x y tags"},
		{"", "p.tags.", "append"},
		{"", "p.tags[0].", "upper"},
		{"", "q.", "name items size m"},
		{"", "q.name.", "upper"},
		{"", "q.items.", "append"},
		{"", "q.items[0].", "bit_length"},
		{"", "q.m.", "items"},
		{"", "q.m[\"a\"].", "x y"},
		{"", "Q.make().", "name size"},
		{"", "q.size.", "bit_length"},
	}}.run(t)
	smartLang{"Go", `package main

import "strconv"

type Animal interface { Speak() string }
type Dog struct { Name string; Tags []string; Owner *Person }
type Person struct { Pets []*Dog }
func (d Dog) Speak() string { return d.Name }
func parse(s string) (int, error) { return strconv.Atoi(s) }
func find(m map[string]*Dog, k string) (*Dog, bool) { v, ok := m[k]; return v, ok }

var global Dog
var dogs []*Dog

func main() {
	m := map[string]*Dog{}
	@PRE@
	@@
}
`, []smartCase{
		{"", "global.", "Name Tags Owner Speak"},
		{"", "dogs[0].", "Name"},
		{"", "global.Owner.", "Pets"},
		{"", "global.Owner.Pets[0].", "Name"},
		{"\tn, err := parse(\"1\")\n\t", "n.", ""},
		{"\td, ok := find(m, \"a\")\n\t", "d.", "Name Speak"},
		{"\tv, ok := m[\"a\"]\n\t", "v.", "Name"},
		{"\tvar a Animal\n\t", "a.", "Speak"},
		{"\tvar xs []*Dog\n\t", "xs[0].", "Name"},
		{"\tfor _, d := range dogs {\n\t\t", "d.", "Name"},
		{"", "strconv.", "Atoi Itoa"},
	}}.run(t)
	smartLang{"Rust", `use std::collections::HashMap;
use std::io;
#[derive(Debug)]
enum Op { Add, Sub(i32) }
struct Acc { total: i64, hist: Vec<i64> }
impl Acc {
    fn new() -> Self { Acc { total: 0, hist: Vec::new() } }
    fn last(&self) -> Option<&i64> { self.hist.last() }
}
fn read() -> io::Result<String> { Ok(String::new()) }
fn run() -> Result<(), Box<dyn std::error::Error>> {
    let mut acc = Acc::new();
    @PRE@
    @@
    Ok(())
}
`, []smartCase{
		{"", "Op::", "Add Sub"},
		{"", "acc.", "total hist last"},
		{"", "acc.hist.", "push len"},
		{"", "acc.last().", "unwrap is_some"},
		{"", "acc.last().unwrap().", "abs pow"},
		{"    let s = read()?;\n    ", "s.", "trim len"},
		{"    let n = \"5\".parse::<i64>().unwrap();\n    ", "n.", "abs pow"},
		{"    let v = vec![1, 2, 3];\n    ", "v.", "iter push"},
		{"    let v: Vec<i32> = \"1 2\".split(' ').map(|x| x.parse().unwrap()).collect();\n    ", "v.", "iter push"},
		{"    let t = (1, \"a\");\n    ", "t.", ""},
		{"    let s = String::from(\"a\");\n    ", "s.", "push_str len"},
		{"    let w: Vec<&str> = Vec::new();\n    ", "w[0].", "len trim"},
	}}.run(t)
}

func TestTypicalLambdas(t *testing.T) {
	smartLang{"Java", `import java.util.*;
class Cat { String name; int age() { return 1; } }
public class Main {
	public static void main(String[] args) {
		List<Cat> cats = new ArrayList<>();
		List<String> names = new ArrayList<>();
		@PRE@
		@@
	}
}
`, []smartCase{
		{"", "cats.forEach(c -> c.", "name age"},
		{"", "cats.stream().filter(c -> c.", "name age"},
		{"", "cats.stream().map(c -> c.name).filter(n -> n.", ""},
		{"", "names.removeIf(s -> s.", "length trim"},
		{"", "names.forEach((s) -> s.", "length"},
	}}.run(t)
	smartLang{"TypeScript", `interface P { x: number; label: string }
const pts: P[] = [];
const names: string[] = [];
@PRE@
@@
`, []smartCase{
		{"", "pts.map(p => p.", "x label"},
		{"", "pts.filter((p) => p.", "x label"},
		{"", "names.forEach(n => n.", "toUpperCase"},
		{"", "pts.find(p => p.", "x"},
	}}.run(t)
	smartLang{"C#", `using System.Collections.Generic;
using System.Linq;
class Cat { public string Name; public int Age() { return 1; } }
class Program {
    static void Main() {
        var cats = new List<Cat>();
        @PRE@
        @@
    }
}
`, []smartCase{
		{"", "cats.Where(c => c.", "Name Age"},
		{"", "cats.Select(c => c.", "Name"},
		{"", "cats.First(c => c.", "Name"},
	}}.run(t)
	smartLang{"Rust", `struct Cat { name: String, age: u32 }
fn main() {
    let cats: Vec<Cat> = Vec::new();
    let nums: Vec<i64> = Vec::new();
    @PRE@
    @@
}
`, []smartCase{
		{"", "cats.iter().map(|c| c.", "name age"},
		{"", "cats.iter().filter(|c| c.", "name age"},
		{"", "nums.iter().any(|n| n.", "abs pow"},
	}}.run(t)
}
