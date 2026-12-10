package main

import (
	"fmt"
	"image"
	"testing"

	"gioui.org/layout"

	"radgin/core"
)

func TestLogChart(t *testing.T) {
	logM = &logMetrics{series: map[string]*logSeries{}}
	for i := 0; i < 5000; i++ {
		logM.feed([]byte(fmt.Sprintf("\x1b[32mEpoch %d\x1b[0m loss=%.4f val_acc: %.3f lr 3e-4\r\n", i, 2/float64(i+1)+0.1, 1-1/float64(i+2))))
	}
	if len(logM.series) != 3 || len(logM.series["loss"].v) >= logMaxPts || logM.series["val_acc"] == nil {
		t.Fatalf("%v", len(logM.series))
	}
	u := &UI{f: loadFonts("", ""), cfg: core.Settings{FontSize: 15}}
	shot(t, "logchart", image.Pt(700, 260), func(gtx layout.Context) { u.logChart(gtx) })
}
