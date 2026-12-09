//go:build memlog

package main

import (
	"fmt"
	"os"
	"runtime"
	"runtime/pprof"
	"time"
)

// Development only (go build -tags memlog): writes Go memory figures and a
// heap profile next to RADGIN_MEMLOG every 3 seconds.
func init() {
	p := os.Getenv("RADGIN_MEMLOG")
	if p == "" {
		return
	}
	go func() {
		for {
			time.Sleep(3 * time.Second)
			var m runtime.MemStats
			runtime.ReadMemStats(&m)
			s := fmt.Sprintf("heapInuse=%.1fMB heapIdle=%.1fMB released=%.1fMB stack=%.1fMB sys=%.1fMB other=%.1fMB gcsys=%.1fMB mspan=%.1fMB\n",
				mb(m.HeapInuse), mb(m.HeapIdle), mb(m.HeapReleased), mb(m.StackInuse), mb(m.Sys), mb(m.OtherSys), mb(m.GCSys), mb(m.MSpanSys))
			os.WriteFile(p, []byte(s), 0o644)
			if f, err := os.Create(p + ".heap"); err == nil {
				pprof.Lookup("heap").WriteTo(f, 0)
				f.Close()
			}
		}
	}()
}

// sample every allocation of 512 bytes or more on average, from the start
var _ = func() int { runtime.MemProfileRate = 512; return 0 }()

func mb(n uint64) float64 { return float64(n) / (1 << 20) }
