package main

import (
	"encoding/binary"
	"fmt"
	"image"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"gioui.org/layout"

	"radgin/core"
)

func waitIndexed(t *testing.T, d *dataView) {
	for i := 0; !d.done.Load(); i++ {
		if i > 500 {
			t.Fatal("indexing never finished")
		}
		time.Sleep(10 * time.Millisecond)
	}
}

func TestDataJSONLAndCSV(t *testing.T) {
	dir := t.TempDir()
	var b strings.Builder
	for i := 0; i < 1000; i++ {
		fmt.Fprintf(&b, "{\"id\": %d, \"text\": \"row %d\"}\n", i, i)
	}
	p := filepath.Join(dir, "a.jsonl")
	os.WriteFile(p, []byte(b.String()), 0o644)
	d, err := openData(p, dataJSONL)
	if err != nil {
		t.Fatal(err)
	}
	defer d.close()
	waitIndexed(t, d)
	if d.count() != 1000 || d.cells(700)[0] != `{"id": 700, "text": "row 700"}` {
		t.Fatalf("count %d, row 700 %q", d.count(), d.cells(700))
	}
	if det := d.details(5); len(det) != 4 || strings.TrimSpace(det[1]) != `"id": 5,` {
		t.Fatalf("details %q", det)
	}
	c := filepath.Join(dir, "a.csv")
	os.WriteFile(c, []byte("name,score\r\n\"Smith, J\",10\r\nLee,20\r\n"), 0o644)
	d2, err := openData(c, dataCSV)
	if err != nil {
		t.Fatal(err)
	}
	defer d2.close()
	waitIndexed(t, d2)
	if d2.count() != 2 || d2.cells(0)[0] != "Smith, J" || d2.details(1)[1] != "score: 20" {
		t.Fatalf("csv %d %q %q", d2.count(), d2.cells(0), d2.details(1))
	}
}

func writeST(t *testing.T, path string) {
	h := `{"__metadata__":{"format":"pt"},"model.layers.10.w":{"dtype":"BF16","shape":[4096,4096],"data_offsets":[0,33554432]},` +
		`"model.layers.2.w":{"dtype":"BF16","shape":[4096,4096],"data_offsets":[33554432,67108864]},"model.embed":{"dtype":"F32","shape":[32000,4096],"data_offsets":[67108864,591396864]}}`
	var hl [8]byte
	binary.LittleEndian.PutUint64(hl[:], uint64(len(h)))
	os.WriteFile(path, append(append(hl[:], h...), make([]byte, 64)...), 0o644)
}

func TestDataSafetensors(t *testing.T) {
	p := filepath.Join(t.TempDir(), "m.safetensors")
	writeST(t, p)
	d, err := openData(p, dataST)
	if err != nil || d.err != "" {
		t.Fatal(err, d.err)
	}
	if d.count() != 3 || d.tens[1].name != "model.layers.2.w" || d.tens[2].name != "model.layers.10.w" {
		t.Fatalf("%+v", d.tens)
	}
	if !strings.Contains(d.sum[0], "パラメータ 164.63M") {
		t.Fatalf("%q", d.sum)
	}
}

func TestParseGPU(t *testing.T) {
	s := parseGPU("NVIDIA GeForce RTX 4060 Laptop GPU, 37, 2048, 8188, 52\n")
	if !s.ok || s.util != 37 || s.temp != 52 || s.memAll != 8188 {
		t.Fatalf("%+v", s)
	}
	u := &UI{mode: modeGen}
	gpuNow = s
	if txt, full := u.gpuText(); txt != "GPU 37%  2.0/8 GB  52°C" || full {
		t.Fatalf("%q %v", txt, full)
	}
}

func TestShotData(t *testing.T) {
	dir := t.TempDir()
	var b strings.Builder
	for i := 0; i < 60; i++ {
		fmt.Fprintf(&b, "{\"instruction\": \"Translate sentence %d into Japanese.\", \"input\": \"Hello world %d\", \"output\": \"こんにちは世界 %d\"}\n", i, i, i)
	}
	p := filepath.Join(dir, "train.jsonl")
	os.WriteFile(p, []byte(b.String()), 0o644)
	u := &UI{f: loadFonts("", ""), cfg: core.Settings{FontSize: 15}}
	tab, _ := u.openDataTab(p, dataJSONL)
	defer tab.data.close()
	waitIndexed(t, tab.data)
	tab.data.moveTo(2)
	shot(t, "data_jsonl", image.Pt(900, 420), func(gtx layout.Context) { u.dataView(gtx, tab) })
	st := filepath.Join(dir, "m.safetensors")
	writeST(t, st)
	tab2, _ := u.openDataTab(st, dataST)
	shot(t, "data_st", image.Pt(900, 330), func(gtx layout.Context) { u.dataView(gtx, tab2) })
}
