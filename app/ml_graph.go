package main

import (
	"encoding/binary"
	"fmt"
	"math"
	"sort"
	"strconv"
	"strings"

	"radgin/core"
)

// ---------------------------------------------------------------- model structure as a graph (for the flowchart)
//
// ONNX: the computation graph itself (nodes joined by the tensors between
// them). PyTorch: the layers, worked out from the weights' names and
// shapes, one after another.

type gNode struct {
	label string // Conv, Linear(512→10), 入力 x …
	sub   string // the node's name, or sizes
	kind  int    // gOp, gIO, gGroup
	layer int    // the row it is drawn in
	depth int    // .pt: how deeply nested the module is
	x     float32
	info  []string // ONNX: inputs, outputs and attributes, shown when picked
}

const (
	gOp = iota
	gIO
	gGroup
)

type gEdge struct{ from, to int }

type modelGraph struct {
	nodes []gNode
	edges []gEdge
	rows  [][]int // node indexes per layer, in drawing order
	byRow [][]int // edges touching each row
	width float32 // in box units
	note  string
}

// layout orders each row by where its parents are and spreads it out;
// x is in box units (one box is 1 wide, with a gap).
func (g *modelGraph) layout() {
	n := 0
	for _, x := range g.nodes {
		n = max(n, x.layer+1)
	}
	g.rows = make([][]int, n)
	for i, x := range g.nodes {
		g.rows[x.layer] = append(g.rows[x.layer], i)
	}
	parents := make([][]int, len(g.nodes))
	for _, e := range g.edges {
		parents[e.to] = append(parents[e.to], e.from)
	}
	for r, row := range g.rows {
		if r > 0 {
			bary := map[int]float32{}
			for _, i := range row {
				s, k := float32(0), 0
				for _, p := range parents[i] {
					s += g.nodes[p].x
					k++
				}
				if k > 0 {
					bary[i] = s / float32(k)
				} else {
					bary[i] = 1e9
				}
			}
			sort.SliceStable(row, func(a, b int) bool { return bary[row[a]] < bary[row[b]] })
		}
		for k, i := range row {
			g.nodes[i].x = float32(k) * 1.15
		}
		// centre the row under its parents' middle
		if r > 0 && len(row) > 0 {
			lo, hi := float32(1e9), float32(-1e9)
			for _, i := range row {
				for _, p := range parents[i] {
					lo, hi = min(lo, g.nodes[p].x), max(hi, g.nodes[p].x)
				}
			}
			if lo <= hi {
				shift := (lo+hi)/2 - g.nodes[row[len(row)-1]].x/2
				for _, i := range row {
					g.nodes[i].x += max(shift, -g.nodes[row[0]].x)
				}
			}
		}
		for _, i := range row {
			g.width = max(g.width, g.nodes[i].x+1)
		}
	}
	for i := range g.nodes {
		g.nodes[i].x += float32(g.nodes[i].depth) * 0.12
	}
	g.byRow = make([][]int, n)
	for k, e := range g.edges {
		a, b := g.nodes[e.from].layer, g.nodes[e.to].layer
		for r := a; r <= b && r < n; r++ {
			g.byRow[r] = append(g.byRow[r], k)
		}
	}
}

// ---------------------------------------------------------------- ONNX

// onnxGraph reads the nodes and how tensors flow between them.
func onnxGraph(path string) (*modelGraph, error) {
	data, err := core.MapFileRO(path)
	if err != nil {
		return nil, err
	}
	defer core.UnmapFile(data)
	type node struct {
		op, name string
		in, out  []string
		attrs    []string
	}
	var nodes []node
	var ins, outs []string
	init := map[string]bool{}
	shapes := map[string]string{}
	err = pbFields(data, func(f pbField) bool {
		if f.num != 7 {
			return true
		}
		pbFields(f.b, func(g pbField) bool {
			switch g.num {
			case 1:
				var nd node
				pbFields(g.b, func(x pbField) bool {
					switch x.num {
					case 1:
						nd.in = append(nd.in, string(x.b))
					case 2:
						nd.out = append(nd.out, string(x.b))
					case 3:
						nd.name = string(x.b)
					case 4:
						nd.op = string(x.b)
					case 5:
						nd.attrs = append(nd.attrs, onnxAttr(x.b))
					}
					return true
				})
				nodes = append(nodes, nd)
			case 5:
				name, sh := onnxInit(g.b)
				init[name] = true
				shapes[name] = sh + tr("（重み）")
			case 11:
				ins = append(ins, onnxValue(g.b))
				noteShape(shapes, onnxValue(g.b))
			case 12:
				outs = append(outs, onnxValue(g.b))
				noteShape(shapes, onnxValue(g.b))
			case 13:
				noteShape(shapes, onnxValue(g.b))
			}
			return true
		})
		return true
	})
	if err != nil {
		return nil, err
	}
	g := &modelGraph{}
	producer := map[string]int{}
	add := func(n gNode) int {
		g.nodes = append(g.nodes, n)
		return len(g.nodes) - 1
	}
	for _, s := range ins {
		name, typ, _ := strings.Cut(s, ": ")
		if init[name] {
			continue
		}
		producer[name] = add(gNode{label: tr("入力 ") + name, sub: typ, kind: gIO})
	}
	const maxNodes = 20000
	for _, nd := range nodes {
		if nd.op == "Constant" {
			for _, o := range nd.out {
				init[o] = true
			}
			continue
		}
		if len(g.nodes) >= maxNodes {
			g.note = fmt.Sprintf(tr("ノードが多いので、最初の %d 個だけ描いています"), maxNodes)
			break
		}
		layer := 0
		var from []int
		for _, in := range nd.in {
			if p, ok := producer[in]; ok {
				from = append(from, p)
				layer = max(layer, g.nodes[p].layer+1)
			}
		}
		var info []string
		for _, in := range nd.in {
			if in != "" {
				info = append(info, tr("入力  ")+in+"  "+shapes[in])
			}
		}
		for _, o := range nd.out {
			info = append(info, tr("出力  ")+o+"  "+shapes[o])
		}
		for _, a := range nd.attrs {
			info = append(info, tr("属性  ")+a)
		}
		i := add(gNode{label: nd.op, sub: nd.name, layer: layer, info: info})
		for _, p := range from {
			g.edges = append(g.edges, gEdge{p, i})
		}
		for _, o := range nd.out {
			producer[o] = i
		}
	}
	for _, s := range outs {
		name, typ, _ := strings.Cut(s, ": ")
		if p, ok := producer[name]; ok {
			i := add(gNode{label: tr("出力 ") + name, sub: typ, kind: gIO, layer: g.nodes[p].layer + 1})
			g.edges = append(g.edges, gEdge{p, i})
		}
	}
	g.layout()
	return g, nil
}

// ---------------------------------------------------------------- PyTorch: layers from the weights

// layerKind guesses a layer from its weights: "Conv2d(3→64, 7×7)".
func layerKind(prefix string, ps map[string]stTensor) string {
	w, hasW := ps["weight"]
	_, hasMean := ps["running_mean"]
	low := strings.ToLower(prefix)
	switch {
	case hasMean:
		return fmt.Sprintf("BatchNorm(%d)", firstDim(ps["running_mean"]))
	case !hasW:
		names := make([]string, 0, len(ps))
		for k := range ps {
			names = append(names, k)
		}
		sort.Strings(names)
		return strings.Join(names, ", ")
	case len(w.shape) == 4:
		return fmt.Sprintf("Conv2d(%d→%d, %d×%d)", w.shape[1], w.shape[0], w.shape[2], w.shape[3])
	case len(w.shape) == 3:
		return fmt.Sprintf("Conv1d(%d→%d, %d)", w.shape[1], w.shape[0], w.shape[2])
	case len(w.shape) == 5:
		return fmt.Sprintf("Conv3d(%d→%d)", w.shape[1], w.shape[0])
	case len(w.shape) == 2 && (strings.Contains(low, "emb") || strings.Contains(low, "wte") || strings.Contains(low, "wpe")):
		return fmt.Sprintf("Embedding(%d, %d)", w.shape[0], w.shape[1])
	case len(w.shape) == 2:
		return fmt.Sprintf("Linear(%d→%d)", w.shape[1], w.shape[0])
	case len(w.shape) == 1:
		return fmt.Sprintf("Norm(%d)", w.shape[0])
	}
	return "weight " + shapeText(w.shape)
}

func firstDim(t stTensor) int64 {
	if len(t.shape) > 0 {
		return t.shape[0]
	}
	return 0
}

// ptGraph lines the layers up in the order their weights were saved,
// with a header where a group of layers (layer1, encoder.0 …) starts.
func ptGraph(tens []stTensor) *modelGraph {
	g := &modelGraph{}
	type layer struct {
		prefix string
		ps     map[string]stTensor
		params int64
	}
	var layers []*layer
	byPrefix := map[string]*layer{}
	for _, t := range tens {
		prefix, leaf := "", t.name
		if i := strings.LastIndexByte(t.name, '.'); i >= 0 {
			prefix, leaf = t.name[:i], t.name[i+1:]
		}
		l := byPrefix[prefix]
		if l == nil {
			l = &layer{prefix: prefix, ps: map[string]stTensor{}}
			byPrefix[prefix] = l
			layers = append(layers, l)
		}
		l.ps[leaf] = t
		l.params += t.params
	}
	const maxRows = 20000
	prev := -1
	var open []string // the groups whose header is drawn
	for _, l := range layers {
		if len(g.nodes) >= maxRows {
			g.note = fmt.Sprintf(tr("層が多いので、最初の %d 行だけ描いています"), maxRows)
			break
		}
		parts := strings.Split(l.prefix, ".")
		if l.prefix == "" {
			parts = nil
		}
		// headers for groups that start here
		k := 0
		for k < len(open) && k < len(parts)-1 && open[k] == parts[k] {
			k++
		}
		open = open[:k]
		for ; k < len(parts)-1; k++ {
			open = append(open, parts[k])
			g.nodes = append(g.nodes, gNode{label: strings.Join(parts[:k+1], "."), kind: gGroup, layer: len(g.nodes), depth: k})
		}
		name := l.prefix
		if len(parts) > 0 {
			name = parts[len(parts)-1]
		}
		if name == "" {
			name = tr("（最上位）")
		}
		i := len(g.nodes)
		g.nodes = append(g.nodes, gNode{label: layerKind(l.prefix, l.ps), sub: name + " ・ " + humanCount(l.params), layer: i, depth: len(parts) - 1})
		if prev >= 0 && prev == i-1 { // no group header in between
			g.edges = append(g.edges, gEdge{prev, i})
		}
		prev = i
	}
	g.layout()
	return g
}

// noteShape keeps "name: float32[1, 3]" as name → "float32[1, 3]".
func noteShape(shapes map[string]string, v string) {
	if name, typ, ok := strings.Cut(v, ": "); ok {
		shapes[name] = typ
	}
}

// onnxInit reads an initializer's name and "float32[64, 3, 7, 7]".
func onnxInit(b []byte) (string, string) {
	var dims []string
	name, dt := "", ""
	pbFields(b, func(t pbField) bool {
		switch t.num {
		case 1:
			if t.wire == 2 {
				for p := t.b; len(p) > 0; {
					v, n := binary.Uvarint(p)
					if n <= 0 {
						break
					}
					dims, p = append(dims, strconv.FormatUint(v, 10)), p[n:]
				}
			} else {
				dims = append(dims, strconv.FormatUint(t.v, 10))
			}
		case 2:
			dt = onnxTypes[t.v]
		case 8:
			name = string(t.b)
		}
		return true
	})
	return name, dt + "[" + strings.Join(dims, ", ") + "]"
}

// onnxAttr reads an AttributeProto as "kernel_shape = [3, 3]".
func onnxAttr(b []byte) string {
	name := ""
	var val []string
	list := false
	pbFields(b, func(a pbField) bool {
		switch a.num {
		case 1:
			name = string(a.b)
		case 2: // f
			val = append(val, strconv.FormatFloat(float64(math.Float32frombits(uint32(a.v))), 'g', 6, 32))
		case 3: // i
			val = append(val, strconv.FormatInt(int64(a.v), 10))
		case 4: // s
			val = append(val, strconv.Quote(string(a.b)))
		case 7: // floats
			list = true
			if a.wire == 2 {
				for p := a.b; len(p) >= 4; p = p[4:] {
					val = append(val, strconv.FormatFloat(float64(math.Float32frombits(binary.LittleEndian.Uint32(p))), 'g', 6, 32))
				}
			} else {
				val = append(val, strconv.FormatFloat(float64(math.Float32frombits(uint32(a.v))), 'g', 6, 32))
			}
		case 8: // ints
			list = true
			if a.wire == 2 {
				for p := a.b; len(p) > 0; {
					v, n := binary.Uvarint(p)
					if n <= 0 {
						break
					}
					val, p = append(val, strconv.FormatInt(int64(v), 10)), p[n:]
				}
			} else {
				val = append(val, strconv.FormatInt(int64(a.v), 10))
			}
		case 9: // strings
			list = true
			val = append(val, strconv.Quote(string(a.b)))
		case 5:
			val = append(val, tr("（テンソル）"))
		case 6:
			val = append(val, tr("（サブグラフ）"))
		}
		return true
	})
	v := strings.Join(val, ", ")
	if list {
		v = "[" + v + "]"
	}
	if len(v) > 120 {
		v = v[:120] + "…"
	}
	return name + " = " + v
}
