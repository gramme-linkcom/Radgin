package main

import (
	"image"
	"os"
	"path/filepath"
	"testing"

	"gioui.org/layout"

	"radgin/core"
)

// a small residual block: x → Conv → Relu → Conv → Add(x) → Relu → Gemm → y
func fakeONNX(t *testing.T) string {
	node := func(op, name string, in, out []string) []byte {
		var b []byte
		for _, s := range in {
			b = pbBytes(b, 1, []byte(s))
		}
		for _, s := range out {
			b = pbBytes(b, 2, []byte(s))
		}
		if op == "Conv" {
			var a []byte
			a = pbBytes(a, 1, []byte("kernel_shape"))
			a = pbBytes(a, 8, []byte{3, 3})
			b = pbBytes(b, 5, a)
		}
		b = pbBytes(b, 3, []byte(name))
		return pbBytes(b, 4, []byte(op))
	}
	value := func(name string) []byte {
		var tt []byte
		tt = pbVarint(tt, 1, 1)
		var typ []byte
		typ = pbBytes(typ, 1, tt)
		var vi []byte
		vi = pbBytes(vi, 1, []byte(name))
		return pbBytes(vi, 2, typ)
	}
	var g []byte
	for _, n := range [][]byte{
		node("Conv", "conv1", []string{"x", "w1"}, []string{"a"}),
		node("Relu", "relu1", []string{"a"}, []string{"b"}),
		node("Conv", "conv2", []string{"b", "w2"}, []string{"c"}),
		node("Add", "add", []string{"c", "x"}, []string{"d"}),
		node("Relu", "relu2", []string{"d"}, []string{"e"}),
		node("GlobalAveragePool", "pool", []string{"e"}, []string{"f"}),
		node("Gemm", "fc", []string{"f", "wf"}, []string{"y"}),
	} {
		g = pbBytes(g, 1, n)
	}
	g = pbBytes(g, 11, value("x"))
	g = pbBytes(g, 12, value("y"))
	var m []byte
	m = pbBytes(m, 7, g)
	p := filepath.Join(t.TempDir(), "res.onnx")
	os.WriteFile(p, m, 0o644)
	return p
}

func TestShotModelChart(t *testing.T) {
	p := fakeONNX(t)
	g, err := onnxGraph(p)
	if err != nil || len(g.nodes) != 9 || len(g.rows) != 9 {
		t.Fatalf("%v nodes=%d rows=%d", err, len(g.nodes), len(g.rows))
	}
	u := &UI{f: loadFonts("", ""), cfg: core.Settings{FontSize: 15}}
	d := &dataView{path: p, kind: dataST}
	d.graph.g, d.graph.hx = g, -1
	d.graph.pick = 2
	shot(t, "onnxchart", image.Pt(520, 520), func(gtx layout.Context) { u.modelChart(gtx, d, 0) })

	var tens []stTensor
	add := func(name string, shape ...int64) { tens = append(tens, tensorOf(name, "float32", shape)) }
	add("conv1.weight", 64, 3, 7, 7)
	add("bn1.weight", 64)
	add("bn1.running_mean", 64)
	add("layer1.0.conv1.weight", 64, 64, 3, 3)
	add("layer1.0.bn1.running_mean", 64)
	add("layer1.1.conv1.weight", 64, 64, 3, 3)
	add("fc.weight", 1000, 512)
	add("fc.bias", 1000)
	pg := ptGraph(tens)
	d2 := &dataView{path: "m.pt", kind: dataST}
	d2.graph.g, d2.graph.hx = pg, -1
	shot(t, "ptchart", image.Pt(520, 420), func(gtx layout.Context) { u.modelChart(gtx, d2, 0) })
}
