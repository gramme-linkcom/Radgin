package main

import (
	"fmt"
	"image"
	"math"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"gioui.org/layout"

	"radgin/core"
)

func TestShotStats(t *testing.T) {
	var b strings.Builder
	b.WriteString("step,loss,val_loss,lr,note\n")
	for i := 0; i < 3000; i++ {
		f := float64(i)
		fmt.Fprintf(&b, "%d,%.4f,%.4f,%.6f,%s\n", i, 2.5*math.Exp(-f/600)+0.1*math.Sin(f/7), 2.6*math.Exp(-f/700)+0.2, 1e-3*math.Exp(-f/1500), []string{"a", "b", ""}[i%3])
	}
	p := filepath.Join(t.TempDir(), "log.csv")
	os.WriteFile(p, []byte(b.String()), 0o644)
	d, err := openData(p, dataCSV)
	if err != nil {
		t.Fatal(err)
	}
	defer d.close()
	for !d.done.Load() {
	}
	st := d.computeStats()
	if st.rows != 3000 || st.byKey["note"].missing != 1000 || st.byKey["loss"].nums != 3000 {
		t.Fatalf("stats: %d %d %d", st.rows, st.byKey["note"].missing, st.byKey["loss"].nums)
	}
	u := &UI{f: loadFonts("", ""), cfg: core.Settings{FontSize: 15}}
	tab := &genTab{data: d}
	d.stats.on, d.stats.st = true, st
	shot(t, "stats", image.Pt(1000, 560), func(gtx layout.Context) { u.dataView(gtx, tab) })
}
