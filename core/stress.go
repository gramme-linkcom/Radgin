package core

import (
	"context"
	"fmt"
	"radgin/i18n"
	"strconv"
	"sync"
	"sync/atomic"
	"time"
)

// Stress testing: a generator prints a random input for a seed (argv[1]),
// and the solution's output is compared with a brute-force solution's.

type StressFail struct {
	Seed    int    `json:"seed"`
	Kind    string `json:"kind"` // WA, TLE, RE (of the solution), or BRUTE / GEN when those failed
	Message string `json:"message"`
	Input   string `json:"input"`
	Got     string `json:"got"`  // solution's stdout
	Want    string `json:"want"` // brute force's stdout
	Stderr  string `json:"stderr"`
}

type StressResult struct {
	Compile    CompileResult `json:"compile"`    // the failing build, if any
	CompileOf  string        `json:"compileOf"`  // "main", "brute", "gen" or ""
	Iterations int           `json:"iterations"` // cases that passed
	Fail       *StressFail   `json:"fail"`
	Canceled   bool          `json:"canceled"`
}

const (
	stressBruteTL = 10 * time.Second
	stressGenTL   = 5 * time.Second
)

// Stress runs up to count cases (count <= 0: until ctx is cancelled), with
// seeds base, base+1, …. progress is called now and then with the number of
// passed cases.
func (a *Engine) Stress(ctx context.Context, main, brute, gen string, count, base int, progress func(int)) StressResult {
	var res StressResult
	flags := a.cfg().Flags
	builds := []struct {
		of, src, prefix, name string
		exe                   *string
	}{
		{"main", main, "prog_", "main.cpp", new(string)},
		{"brute", brute, "brute_", "brute.cpp", new(string)},
		{"gen", gen, "gen_", "gen.cpp", new(string)},
	}
	for _, b := range builds {
		var c CompileResult
		if b.of == "main" {
			c = a.compile(b.src, false)
		} else {
			c = a.compileFile(b.src, flags, b.prefix, b.name)
		}
		if !c.OK {
			res.Compile, res.CompileOf = c, b.of
			return res
		}
		*b.exe = c.exe
		if ctx.Err() != nil {
			res.Canceled = true
			return res
		}
	}
	mainExe, bruteExe, genExe := *builds[0].exe, *builds[1].exe, *builds[2].exe
	tl := a.tl()

	ctx, stop := context.WithCancel(ctx)
	defer stop()
	var (
		next   atomic.Int64 // next case index to hand out
		passed atomic.Int64
		mu     sync.Mutex
		fail   *StressFail
		wg     sync.WaitGroup
	)
	report := func(f *StressFail) {
		mu.Lock()
		if fail == nil || f.Seed < fail.Seed {
			fail = f
		}
		mu.Unlock()
		stop()
	}
	tick := time.NewTicker(100 * time.Millisecond)
	defer tick.Stop()
	done := make(chan struct{})
	go func() {
		for {
			select {
			case <-tick.C:
				if progress != nil {
					progress(int(passed.Load()))
				}
			case <-done:
				return
			}
		}
	}()
	for w := 0; w < 4; w++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for ctx.Err() == nil {
				i := int(next.Add(1) - 1)
				if count > 0 && i >= count {
					return
				}
				seed := base + i
				if f := a.stressCase(genExe, mainExe, bruteExe, seed, tl); f != nil {
					report(f)
					return
				}
				passed.Add(1)
			}
		}()
	}
	wg.Wait()
	close(done)
	res.Iterations = int(passed.Load())
	res.Fail = fail
	res.Canceled = fail == nil && ctx.Err() != nil && (count <= 0 || res.Iterations < count)
	return res
}

func (a *Engine) stressCase(genExe, mainExe, bruteExe string, seed int, tl time.Duration) *StressFail {
	g := a.execute(genExe, "", stressGenTL, strconv.Itoa(seed))
	if g.Status != "OK" {
		return &StressFail{Seed: seed, Kind: "GEN", Message: i18n.Tf("生成プログラムが失敗: %s", g.Message), Stderr: g.Stderr}
	}
	in := g.Stdout
	var m, b RunResult
	var wg sync.WaitGroup
	wg.Add(1)
	go func() { defer wg.Done(); b = a.execute(bruteExe, in, stressBruteTL) }()
	m = a.execute(mainExe, in, tl)
	wg.Wait()
	f := &StressFail{Seed: seed, Input: in, Got: m.Stdout, Want: b.Stdout, Stderr: m.Stderr}
	switch {
	case b.Status != "OK":
		f.Kind, f.Message = "BRUTE", i18n.Tf("愚直解が失敗: %s", b.Message)
		f.Stderr = b.Stderr
	case m.Status != "OK":
		f.Kind, f.Message = m.Status, m.Message
	case !outputsMatch(m.Stdout, b.Stdout):
		f.Kind, f.Message = "WA", i18n.T("出力が愚直解と一致しません")
	default:
		return nil
	}
	if f.Message == "" {
		f.Message = fmt.Sprint(f.Kind)
	}
	return f
}
