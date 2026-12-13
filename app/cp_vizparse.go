package main

import (
	"fmt"
	"math"
	"strconv"
	"strings"
)

// ---------------------------------------------------------------- input visualizer: parsing
//
// Reads a test input in the usual AtCoder shapes and decides what it is:
//   graph   "N M" + M lines "u v [w]"
//   tree    "N" + N-1 lines "u v [w]", or "N" + one line of parents p2..pN
//   grid    "H W" + H rows of W characters (or W numbers), or "N" + N rows of N
//   points  "N" + N lines "x y"

type vizKind int

const (
	vizAuto vizKind = iota
	vizGraph
	vizGrid
	vizPoints
)

type vEdge struct {
	a, b int // 0-based
	w    string
}

type vizData struct {
	kind vizKind
	note string // what was recognised, shown above the picture

	// graph
	n     int
	edges []vEdge
	base  int // 0 or 1: how vertices are numbered in the input
	tree  bool

	// grid
	cells   [][]string
	numeric bool

	// points
	xs, ys []float64
}

type vizLines [][]string

func splitVizLines(s string) vizLines {
	var out vizLines
	for _, l := range strings.Split(s, "\n") {
		if f := strings.Fields(l); len(f) > 0 {
			out = append(out, f)
		}
	}
	return out
}

func atoiOK(s string) (int, bool) {
	v, err := strconv.Atoi(s)
	return v, err == nil
}

func (ls vizLines) ints(i, n int) ([]int, bool) {
	if i >= len(ls) || len(ls[i]) != n {
		return nil, false
	}
	out := make([]int, n)
	for k, s := range ls[i] {
		v, ok := atoiOK(s)
		if !ok {
			return nil, false
		}
		out[k] = v
	}
	return out, true
}

// parseViz reads input as want, or guesses when want is vizAuto.
func parseViz(input string, want vizKind) (vizData, string) {
	ls := splitVizLines(input)
	if len(ls) == 0 {
		return vizData{}, tr("入力が空です")
	}
	type try func(vizLines) (vizData, bool)
	var order []try
	switch want {
	case vizGraph:
		order = []try{parseGraphNM, parseTree, parseParents}
	case vizGrid:
		order = []try{parseGrid}
	case vizPoints:
		order = []try{parsePoints}
	default:
		order = []try{parseGrid, parseGraphNM, parseTree, parseGeoPoints, parseParents, parsePoints}
	}
	for _, f := range order {
		if d, ok := f(ls); ok {
			return d, ""
		}
	}
	switch want {
	case vizGraph:
		return vizData{}, tr("グラフとして読めません（「N M」+ 辺の行、または「N」+ N-1 本の辺）")
	case vizGrid:
		return vizData{}, tr("グリッドとして読めません（「H W」+ H 行）")
	case vizPoints:
		return vizData{}, tr("点の集まりとして読めません（「N」+ N 行の「x y」）")
	}
	return vizData{}, tr("形式を判別できませんでした。上のボタンで種類を選んでください")
}

func parseGrid(ls vizLines) (vizData, bool) {
	var h, w int
	start := 1
	if hw, ok := ls.ints(0, 2); ok {
		h, w = hw[0], hw[1]
	} else if n, ok := ls.ints(0, 1); ok {
		h, w = n[0], n[0]
	} else {
		return vizData{}, false
	}
	if h <= 0 || w <= 0 || h > 2000 || w > 2000 || len(ls) < start+h {
		return vizData{}, false
	}
	d := vizData{kind: vizGrid}
	numeric := true
	for r := 0; r < h; r++ {
		f := ls[start+r]
		var row []string
		switch {
		case len(f) == 1 && len([]rune(f[0])) == w && (w > 1 || !isNumber(f[0])):
			for _, c := range f[0] {
				row = append(row, string(c))
			}
			numeric = false
		case len(f) == w:
			row = f
			for _, s := range f {
				if !isNumber(s) {
					numeric = false
				}
			}
		default:
			return vizData{}, false
		}
		d.cells = append(d.cells, row)
	}
	// a grid of plain numbers with W = 2 is far more likely an edge list
	if numeric && w <= 3 {
		return vizData{}, false
	}
	d.numeric = numeric
	d.note = fmt.Sprintf(tr("グリッド %d × %d"), h, w)
	return d, true
}

func isNumber(s string) bool {
	_, err := strconv.ParseFloat(s, 64)
	return err == nil
}

func edgeLines(ls vizLines, from, count, n int) ([]vEdge, int, bool) {
	if len(ls) < from+count {
		return nil, 0, false
	}
	var es []vEdge
	minV, maxV := math.MaxInt, math.MinInt
	for i := 0; i < count; i++ {
		f := ls[from+i]
		if len(f) < 2 || len(f) > 3 {
			return nil, 0, false
		}
		a, ok1 := atoiOK(f[0])
		b, ok2 := atoiOK(f[1])
		if !ok1 || !ok2 {
			return nil, 0, false
		}
		e := vEdge{a: a, b: b}
		if len(f) == 3 {
			if !isNumber(f[2]) {
				return nil, 0, false
			}
			e.w = f[2]
		}
		minV, maxV = min(minV, a, b), max(maxV, a, b)
		es = append(es, e)
	}
	base := 1
	if minV == 0 || count == 0 {
		base = 0
	}
	if minV < 0 || maxV-base >= n {
		return nil, 0, false
	}
	for i := range es {
		es[i].a -= base
		es[i].b -= base
	}
	return es, base, true
}

const maxVizN = 2000

func parseGraphNM(ls vizLines) (vizData, bool) {
	nm, ok := ls.ints(0, 2)
	if !ok || nm[0] <= 0 || nm[0] > maxVizN || nm[1] < 0 || nm[1] > 20000 {
		return vizData{}, false
	}
	es, base, ok := edgeLines(ls, 1, nm[1], nm[0])
	if !ok {
		return vizData{}, false
	}
	d := vizData{kind: vizGraph, n: nm[0], edges: es, base: base}
	d.tree = isTree(d.n, es)
	d.note = graphNote(d)
	return d, true
}

func parseTree(ls vizLines) (vizData, bool) {
	n1, ok := ls.ints(0, 1)
	if !ok || n1[0] <= 1 || n1[0] > maxVizN {
		return vizData{}, false
	}
	n := n1[0]
	es, base, ok := edgeLines(ls, 1, n-1, n)
	if !ok || !isTree(n, es) {
		return vizData{}, false
	}
	d := vizData{kind: vizGraph, n: n, edges: es, base: base, tree: true}
	d.note = graphNote(d)
	return d, true
}

// parseParents reads "N" + "p2 p3 ... pN" (the parent of each vertex).
func parseParents(ls vizLines) (vizData, bool) {
	n1, ok := ls.ints(0, 1)
	if !ok || n1[0] <= 1 || n1[0] > maxVizN || len(ls) < 2 {
		return vizData{}, false
	}
	n := n1[0]
	ps, ok := ls.ints(1, n-1)
	if !ok {
		return vizData{}, false
	}
	base := 1
	for _, p := range ps {
		if p == 0 {
			base = 0
		}
	}
	var es []vEdge
	for i, p := range ps {
		if p-base < 0 || p-base >= n {
			return vizData{}, false
		}
		es = append(es, vEdge{a: p - base, b: i + 1})
	}
	if !isTree(n, es) {
		return vizData{}, false
	}
	d := vizData{kind: vizGraph, n: n, edges: es, base: base, tree: true}
	d.note = graphNote(d) + tr("（親の列）")
	return d, true
}

func parsePoints(ls vizLines) (vizData, bool) {
	n1, ok := ls.ints(0, 1)
	if !ok || n1[0] <= 0 || n1[0] > 100000 || len(ls) < 1+n1[0] {
		return vizData{}, false
	}
	d := vizData{kind: vizPoints}
	for i := 0; i < n1[0]; i++ {
		f := ls[1+i]
		if len(f) != 2 {
			return vizData{}, false
		}
		x, err1 := strconv.ParseFloat(f[0], 64)
		y, err2 := strconv.ParseFloat(f[1], 64)
		if err1 != nil || err2 != nil {
			return vizData{}, false
		}
		d.xs, d.ys = append(d.xs, x), append(d.ys, y)
	}
	d.note = fmt.Sprintf(tr("点 %d 個"), n1[0])
	return d, true
}

// parseGeoPoints accepts points only when they cannot be vertex numbers
// (negative, fractional or larger than N), so "N" + pairs stays a tree.
func parseGeoPoints(ls vizLines) (vizData, bool) {
	d, ok := parsePoints(ls)
	if !ok {
		return d, false
	}
	n := float64(len(d.xs))
	for i := range d.xs {
		for _, v := range []float64{d.xs[i], d.ys[i]} {
			if v < 0 || v != math.Trunc(v) || v > n {
				return d, true
			}
		}
	}
	return vizData{}, false
}

func isTree(n int, es []vEdge) bool {
	if len(es) != n-1 {
		return false
	}
	p := make([]int, n)
	for i := range p {
		p[i] = i
	}
	var find func(int) int
	find = func(x int) int {
		for p[x] != x {
			p[x] = p[p[x]]
			x = p[x]
		}
		return x
	}
	for _, e := range es {
		a, b := find(e.a), find(e.b)
		if a == b {
			return false
		}
		p[a] = b
	}
	return true
}

func graphNote(d vizData) string {
	s := fmt.Sprintf(tr("グラフ: 頂点 %d, 辺 %d, %d-indexed"), d.n, len(d.edges), d.base)
	if d.tree {
		s += tr(", 木")
	}
	return s
}
