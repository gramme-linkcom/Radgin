package core

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"math"
	"os/exec"
	"radgin/i18n"
	"strconv"
	"strings"
	"sync"
	"time"
)

const outputLimit = 1 << 20

type RunResult struct {
	Stdout   string `json:"stdout"`
	Stderr   string `json:"stderr"`
	ExitCode int    `json:"exitCode"`
	TimeMs   int64  `json:"timeMs"`
	MemKB    int64  `json:"memKB"`  // peak working set; 0 when unknown
	Status   string `json:"status"` // OK, TLE, RE
	Message  string `json:"message"`
}

type RunResponse struct {
	Compile CompileResult `json:"compile"`
	Result  RunResult     `json:"result"`
}

type TestCase struct {
	Input    string `json:"input"`
	Expected string `json:"expected"`
}

type TestResult struct {
	RunResult
	Verdict string `json:"verdict"` // AC, WA, TLE, RE
}

type TestsResponse struct {
	Compile CompileResult `json:"compile"`
	Results []TestResult  `json:"results"`
}

type limitedBuffer struct {
	buf       bytes.Buffer
	truncated bool
}

func (l *limitedBuffer) Write(p []byte) (int, error) {
	if room := outputLimit - l.buf.Len(); room > 0 {
		if len(p) > room {
			l.buf.Write(p[:room])
			l.truncated = true
		} else {
			l.buf.Write(p)
		}
	} else if len(p) > 0 {
		l.truncated = true
	}
	return len(p), nil
}

func (l *limitedBuffer) String() string {
	if l.truncated {
		return l.buf.String() + i18n.T("\n…(出力が長すぎるため省略)")
	}
	return l.buf.String()
}

func describeExit(code int) string {
	u := uint32(code)
	switch u {
	case 0xC00000FD:
		return i18n.T("スタックオーバーフロー (0xC00000FD)")
	case 0xC0000005:
		return i18n.T("不正なメモリアクセス (0xC0000005) — 配列外参照など")
	case 0xC0000094:
		return i18n.T("ゼロ除算 (0xC0000094)")
	case 0xC0000409:
		return i18n.T("スタックバッファ破壊/abort (0xC0000409)")
	case 3:
		return i18n.T("abort() / assert 失敗 (exit 3)")
	}
	if u >= 0xC0000000 {
		return fmt.Sprintf(i18n.T("異常終了 (0x%08X)"), u)
	}
	return fmt.Sprintf(i18n.T("終了コード %d"), code)
}

func (a *Engine) execute(exe, input string, tl time.Duration, args ...string) RunResult {
	hard := tl*2 + 500*time.Millisecond
	ctx, cancel := context.WithTimeout(context.Background(), hard)
	defer cancel()
	cmd := exec.CommandContext(ctx, exe, args...)
	cmd.Dir = workDir()
	hideWindow(cmd)
	cmd.Stdin = strings.NewReader(input)
	var so, se limitedBuffer
	cmd.Stdout, cmd.Stderr = &so, &se
	start := time.Now()
	err := cmd.Start()
	var w procWatch
	if err == nil {
		w = watchProc(cmd.Process)
		err = cmd.Wait()
	}
	el := time.Since(start)
	r := RunResult{TimeMs: el.Milliseconds(), MemKB: w.peakKB(), Status: "OK"}
	r.Stdout, r.Stderr = so.String(), se.String()
	var ee *exec.ExitError
	switch {
	case ctx.Err() != nil || el > tl:
		r.Status = "TLE"
		r.Message = fmt.Sprintf(i18n.T("時間制限 %d ms 超過"), tl.Milliseconds())
		if ctx.Err() != nil {
			r.Message += i18n.T("（強制終了）")
		}
	case errors.As(err, &ee):
		r.ExitCode = ee.ExitCode()
		r.Status = "RE"
		r.Message = describeExit(r.ExitCode)
	case err != nil:
		r.Status = "RE"
		r.Message = err.Error()
	}
	return r
}

func (a *Engine) tl() time.Duration { return time.Duration(a.cfg().TimeLimitMs) * time.Millisecond }

// Run compiles and runs with custom input.
func (a *Engine) Run(src, input string) RunResponse {
	c := a.compile(src, false)
	if !c.OK {
		return RunResponse{Compile: c}
	}
	return RunResponse{Compile: c, Result: a.execute(c.exe, input, a.tl())}
}

// RunTests compiles once and judges every case in parallel.
func (a *Engine) RunTests(src string, tests []TestCase) TestsResponse {
	c := a.compile(src, false)
	resp := TestsResponse{Compile: c, Results: make([]TestResult, len(tests))}
	if !c.OK {
		return resp
	}
	var wg sync.WaitGroup
	sem := make(chan struct{}, 4)
	for i, t := range tests {
		wg.Add(1)
		go func(i int, t TestCase) {
			defer wg.Done()
			sem <- struct{}{}
			defer func() { <-sem }()
			r := a.execute(c.exe, t.Input, a.tl())
			v := r.Status
			if v == "OK" {
				if strings.TrimSpace(t.Expected) == "" {
					v = "OK" // nothing to compare against
				} else if outputsMatch(r.Stdout, t.Expected) {
					v = "AC"
				} else {
					v = "WA"
				}
			}
			resp.Results[i] = TestResult{RunResult: r, Verdict: v}
		}(i, t)
	}
	wg.Wait()
	return resp
}

// outputsMatch compares token by token; tokens that both parse as decimals with a '.'
// are accepted within 1e-6 absolute/relative error.
func outputsMatch(got, want string) bool {
	g, w := strings.Fields(got), strings.Fields(want)
	if len(g) != len(w) {
		return false
	}
	for i := range g {
		if g[i] == w[i] {
			continue
		}
		if !strings.Contains(g[i]+w[i], ".") {
			return false
		}
		x, e1 := strconv.ParseFloat(g[i], 64)
		y, e2 := strconv.ParseFloat(w[i], 64)
		if e1 != nil || e2 != nil {
			return false
		}
		if d := math.Abs(x - y); d > 1e-6 && d > 1e-6*math.Abs(y) {
			return false
		}
	}
	return true
}
