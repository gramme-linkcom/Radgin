package dap

import (
	"bufio"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"radgin/i18n"
	"strconv"
	"strings"
	"sync"
	"time"

	"radgin/core"
)

// ---------------------------------------------------------------- gdb behind DAP
//
// The gdb in most Windows toolchains is built without Python, so it has no
// DAP interpreter. This small in-process adapter speaks DAP on one side and
// GDB/MI on the other, so C and C++ use the same debugger UI as the rest.

type gdbAdapter struct {
	dap      *dapClient // the adapter's end of the DAP connection
	cmd      *exec.Cmd
	stdin    io.WriteCloser
	mu       sync.Mutex
	tok      int
	pending  map[int]chan core.MIRecord
	bps      map[string][]string // file -> gdb breakpoint numbers
	logs     map[string]string   // gdb breakpoint number -> log message (a logpoint)
	fbps     []string            // function breakpoint numbers
	catch    string              // the number of the exception catchpoint
	outPath  string
	outOff   int64
	running  bool
	attached bool // joined a running process (there is no program to run)
	skipStop bool // the stop that comes with attaching is not for the user
	done     chan struct{}
	queue    chan func() // requests are handled one at a time, in order
	ended    sync.Once
}

// pipeEnd joins two io.Pipes into one connection end.
type pipeEnd struct {
	io.Reader
	io.Writer
	closers []io.Closer
}

func (p *pipeEnd) Close() error {
	for _, c := range p.closers {
		c.Close()
	}
	return nil
}

// newGDBAdapter returns the client's end of a DAP connection to gdb.
func newGDBAdapter() io.ReadWriteCloser {
	c2aR, c2aW := io.Pipe()
	a2cR, a2cW := io.Pipe()
	client := &pipeEnd{Reader: a2cR, Writer: c2aW, closers: []io.Closer{c2aW, a2cR}}
	adapter := &pipeEnd{Reader: c2aR, Writer: a2cW, closers: []io.Closer{c2aR, a2cW}}
	g := &gdbAdapter{pending: map[int]chan core.MIRecord{}, bps: map[string][]string{}, logs: map[string]string{}, done: make(chan struct{}), queue: make(chan func(), 64)}
	go func() {
		for {
			select {
			case f := <-g.queue:
				f()
			case <-g.done:
				return
			}
		}
	}()
	g.dap = newDAP(adapter)
	g.dap.onReq = g.request
	g.dap.onClose = func(error) { g.kill() }
	g.dap.start()
	return client
}

func (g *gdbAdapter) event(name string, body any) {
	g.dap.send(map[string]any{"seq": 0, "type": "event", "event": name, "body": body})
}

func (g *gdbAdapter) fail(req *Message, msg string) {
	g.dap.send(map[string]any{"seq": 0, "type": "response", "request_seq": req.Seq, "command": req.Command,
		"success": false, "message": msg})
}

// mi sends a command and waits for its result record.
func (g *gdbAdapter) mi(cmd string) (core.MIRecord, error) {
	g.mu.Lock()
	if g.stdin == nil {
		g.mu.Unlock()
		return core.MIRecord{}, i18n.Errorf("gdb が動いていません")
	}
	g.tok++
	t := g.tok
	ch := make(chan core.MIRecord, 1)
	g.pending[t] = ch
	_, err := fmt.Fprintf(g.stdin, "%d%s\n", t, cmd)
	g.mu.Unlock()
	if err != nil {
		return core.MIRecord{}, err
	}
	select {
	case r := <-ch:
		if r.Class == "error" {
			return r, fmt.Errorf("%s", core.MIStr(r.Results, "msg"))
		}
		return r, nil
	case <-g.done:
		return core.MIRecord{}, i18n.Errorf("gdb が終了しました")
	case <-time.After(20 * time.Second):
		return core.MIRecord{}, i18n.Errorf("gdb が応答しません")
	}
}

func (g *gdbAdapter) reader(r io.Reader) {
	sc := bufio.NewScanner(r)
	sc.Buffer(make([]byte, 1<<20), 16<<20)
	for sc.Scan() {
		rec, ok := core.ParseMI(sc.Text())
		if !ok {
			continue
		}
		switch rec.Kind {
		case '^':
			g.mu.Lock()
			ch := g.pending[rec.Token]
			delete(g.pending, rec.Token)
			g.mu.Unlock()
			if ch != nil {
				ch <- rec
			}
		case '*':
			g.async(rec)
		}
	}
	g.kill()
}

func (g *gdbAdapter) async(r core.MIRecord) {
	switch r.Class {
	case "running":
		g.mu.Lock()
		g.running = true
		g.mu.Unlock()
		g.event("continued", map[string]any{"threadId": 1, "allThreadsContinued": true})
	case "stopped":
		g.mu.Lock()
		g.running = false
		g.mu.Unlock()
		g.flushOutput()
		reason := core.MIStr(r.Results, "reason")
		g.mu.Lock()
		skip := g.skipStop && reason != "breakpoint-hit" && !strings.HasPrefix(reason, "exited")
		if skip {
			g.skipStop = false
		}
		g.mu.Unlock()
		if skip {
			return
		}
		switch reason {
		case "exited-normally", "exited", "exited-signalled":
			code := 0
			if s := core.MIStr(r.Results, "exit-code"); s != "" {
				if v, err := strconv.ParseInt(s, 8, 32); err == nil {
					code = int(v)
				}
			}
			g.event("exited", map[string]any{"exitCode": code})
			g.event("terminated", map[string]any{})
			return
		}
		if reason == "breakpoint-hit" {
			num := core.MIStr(r.Results, "bkptno")
			g.mu.Lock()
			msg, isLog := g.logs[num]
			g.mu.Unlock()
			if isLog { // a logpoint: print the message and go on
				go g.logHit(msg)
				return
			}
		}
		why := map[string]string{"breakpoint-hit": "breakpoint", "end-stepping-range": "step",
			"function-finished": "step", "signal-received": "pause"}[reason]
		if why == "" {
			why = "pause"
		}
		text := ""
		if reason == "breakpoint-hit" {
			g.mu.Lock()
			isCatch := g.catch != "" && core.MIStr(r.Results, "bkptno") == g.catch
			g.mu.Unlock()
			if isCatch { // the catchpoint of "stop on exceptions"
				why, text = "exception", i18n.T("C++ の例外が投げられました")
			}
		}
		if reason == "signal-received" {
			text = core.MIStr(r.Results, "signal-name")
			if text != "SIGINT" && text != "SIGTRAP" {
				why = "exception"
			}
		}
		g.event("stopped", map[string]any{"reason": why, "threadId": 1, "allThreadsStopped": true, "text": text})
	}
}

// afterInsert gives a new breakpoint its hit count, or marks it as a logpoint.
func (g *gdbAdapter) afterInsert(num string, spec core.BPSpec) {
	if strings.TrimSpace(spec.Log) != "" {
		g.mu.Lock()
		g.logs[num] = spec.Log
		g.mu.Unlock()
		return
	}
	if c := spec.MIAfter(num); c != "" {
		g.mi(c)
	}
}

// logHit prints a logpoint's message (its {expr} holes filled in) as program
// output and lets the program go on.
func (g *gdbAdapter) logHit(msg string) {
	text := core.RenderLog(msg, func(expr string) string {
		r, err := g.mi("-data-evaluate-expression " + core.MIQuote(expr))
		if err != nil {
			return "<" + err.Error() + ">"
		}
		return core.MIStr(r.Results, "value")
	})
	g.event("output", map[string]any{"category": "console", "output": text + "\n"})
	g.mi("-exec-continue")
}

// flushOutput sends what the program wrote since the last look.
func (g *gdbAdapter) flushOutput() {
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.outPath == "" {
		return
	}
	f, err := os.Open(g.outPath)
	if err != nil {
		return
	}
	defer f.Close()
	f.Seek(g.outOff, io.SeekStart)
	b, _ := io.ReadAll(io.LimitReader(f, 1<<20))
	if len(b) > 0 {
		g.outOff += int64(len(b))
		go g.event("output", map[string]any{"category": "stdout", "output": strings.ReplaceAll(string(b), "\r\n", "\n")})
	}
}

func (g *gdbAdapter) kill() {
	g.ended.Do(func() {
		close(g.done)
		g.mu.Lock()
		if g.stdin != nil {
			g.stdin.Close()
		}
		g.mu.Unlock()
		if g.cmd != nil && g.cmd.Process != nil {
			core.KillTree(g.cmd.Process.Pid)
		}
		if g.outPath != "" {
			os.RemoveAll(filepath.Dir(g.outPath))
		}
		g.dap.close()
	})
}

func miPath(p string) string { return core.MIQuote(filepath.ToSlash(p)) }

func (g *gdbAdapter) request(m *Message) {
	var args map[string]any
	json.Unmarshal(m.Arguments, &args)
	ok := func(body any) {
		if body == nil {
			body = map[string]any{}
		}
		g.dap.respond(m, body)
	}
	g.queue <- func() {
		switch m.Command {
		case "initialize":
			ok(map[string]any{"supportsConfigurationDoneRequest": true, "supportsEvaluateForHovers": true})
		case "attach":
			pid, _ := args["processId"].(float64)
			prog, _ := args["program"].(string)
			if err := g.attach(int(pid), prog); err != nil {
				g.fail(m, err.Error())
				return
			}
			ok(nil)
			g.event("initialized", map[string]any{})
		case "launch":
			prog, _ := args["program"].(string)
			cwd, _ := args["cwd"].(string)
			if err := g.launch(prog, cwd, argStrings(args["args"]), envPairs(args["env"])); err != nil {
				g.fail(m, err.Error())
				return
			}
			ok(nil)
			g.event("initialized", map[string]any{})
		case "setBreakpoints":
			src, _ := args["source"].(map[string]any)
			path, _ := src["path"].(string)
			type want struct {
				line int
				spec core.BPSpec
			}
			var lines []want
			if bs, ok := args["breakpoints"].([]any); ok {
				for _, b := range bs {
					if bm, ok := b.(map[string]any); ok {
						if l, ok := bm["line"].(float64); ok {
							w := want{line: int(l)}
							w.spec.Cond, _ = bm["condition"].(string)
							w.spec.Hit, _ = bm["hitCondition"].(string)
							w.spec.Log, _ = bm["logMessage"].(string)
							lines = append(lines, w)
						}
					}
				}
			}
			g.mu.Lock()
			old := g.bps[path]
			g.bps[path] = nil
			for _, n := range old {
				delete(g.logs, n)
			}
			g.mu.Unlock()
			for _, n := range old {
				g.mi("-break-delete " + n)
			}
			var res []map[string]any
			var nums []string
			for _, w := range lines {
				r, err := g.mi(w.spec.MIInsert(miPath(fmt.Sprintf("%s:%d", path, w.line))))
				v := err == nil
				if b, ok := r.Results["bkpt"].(map[string]any); ok {
					num := core.MIStr(b, "number")
					nums = append(nums, num)
					g.afterInsert(num, w.spec)
				}
				res = append(res, map[string]any{"verified": v, "line": w.line})
			}
			g.mu.Lock()
			g.bps[path] = nums
			g.mu.Unlock()
			if res == nil {
				res = []map[string]any{}
			}
			ok(map[string]any{"breakpoints": res})
		case "setFunctionBreakpoints":
			g.mu.Lock()
			old := g.fbps
			g.fbps = nil
			g.mu.Unlock()
			for _, n := range old {
				g.mi("-break-delete " + n)
			}
			res := []map[string]any{}
			var nums []string
			if bs, isList := args["breakpoints"].([]any); isList {
				for _, b := range bs {
					bm, _ := b.(map[string]any)
					name, _ := bm["name"].(string)
					if strings.TrimSpace(name) == "" {
						continue
					}
					r, err := g.mi(core.BPSpec{}.MIInsert(strings.TrimSpace(name)))
					if bk, isBk := r.Results["bkpt"].(map[string]any); isBk {
						nums = append(nums, core.MIStr(bk, "number"))
					}
					res = append(res, map[string]any{"verified": err == nil})
				}
			}
			g.mu.Lock()
			g.fbps = nums
			g.mu.Unlock()
			ok(map[string]any{"breakpoints": res})
		case "setExceptionBreakpoints":
			want := false
			if fs, isList := args["filters"].([]any); isList {
				for _, f := range fs {
					if f == "throw" {
						want = true
					}
				}
			}
			g.mu.Lock()
			have := g.catch
			g.catch = ""
			g.mu.Unlock()
			if have != "" {
				g.mi("-break-delete " + have)
			}
			if want {
				if r, err := g.mi("-catch-throw"); err == nil {
					if b, isBk := r.Results["bkpt"].(map[string]any); isBk {
						g.mu.Lock()
						g.catch = core.MIStr(b, "number")
						g.mu.Unlock()
					}
				}
			}
			ok(map[string]any{})
		case "configurationDone":
			cmd := "-exec-run"
			if g.attached {
				cmd = "-exec-continue" // the program is already there, stopped by gdb
			}
			if _, err := g.mi(cmd); err != nil {
				g.fail(m, i18n.T("実行開始に失敗: ")+err.Error())
				return
			}
			ok(nil)
			go g.pollOutput()
		case "threads":
			ok(map[string]any{"threads": []map[string]any{{"id": 1, "name": "main"}}})
		case "stackTrace":
			r, err := g.mi("-stack-list-frames --thread 1")
			if err != nil {
				g.fail(m, err.Error())
				return
			}
			var frames []map[string]any
			if st, ok := r.Results["stack"].([]any); ok {
				for _, x := range st {
					f := frameOf(x)
					if f == nil {
						continue
					}
					lv, _ := strconv.Atoi(core.MIStr(f, "level"))
					ln, _ := strconv.Atoi(core.MIStr(f, "line"))
					path := core.MIStr(f, "fullname")
					fr := map[string]any{"id": lv + 1, "name": core.MIStr(f, "func"), "line": ln, "column": 1}
					if path != "" {
						fr["source"] = map[string]any{"path": filepath.FromSlash(path), "name": filepath.Base(path)}
					}
					frames = append(frames, fr)
				}
			}
			if frames == nil {
				frames = []map[string]any{}
			}
			ok(map[string]any{"stackFrames": frames, "totalFrames": len(frames)})
		case "scopes":
			id, _ := args["frameId"].(float64)
			ok(map[string]any{"scopes": []map[string]any{{"name": i18n.T("ローカル"), "variablesReference": int(id), "expensive": false}}})
		case "variables":
			ref, _ := args["variablesReference"].(float64)
			r, err := g.mi(fmt.Sprintf("-stack-list-variables --thread 1 --frame %d --all-values", int(ref)-1))
			if err != nil {
				g.fail(m, err.Error())
				return
			}
			vars := []map[string]any{}
			if vs, ok := r.Results["variables"].([]any); ok {
				for _, x := range vs {
					if v, ok := x.(map[string]any); ok {
						vars = append(vars, map[string]any{"name": core.MIStr(v, "name"), "value": core.MIStr(v, "value"),
							"type": core.MIStr(v, "type"), "variablesReference": 0})
					}
				}
			}
			ok(map[string]any{"variables": vars})
		case "evaluate":
			expr, _ := args["expression"].(string)
			fr, _ := args["frameId"].(float64)
			frame := max(int(fr)-1, 0)
			r, err := g.mi(fmt.Sprintf("-data-evaluate-expression --thread 1 --frame %d %s", frame, core.MIQuote(expr)))
			if err != nil {
				g.fail(m, err.Error())
				return
			}
			ok(map[string]any{"result": core.MIStr(r.Results, "value"), "variablesReference": 0})
		case "continue", "next", "stepIn", "stepOut", "pause":
			c := map[string]string{"continue": "-exec-continue", "next": "-exec-next", "stepIn": "-exec-step",
				"stepOut": "-exec-finish", "pause": "-exec-interrupt"}[m.Command]
			if _, err := g.mi(c); err != nil {
				msg := err.Error()
				if m.Command == "stepOut" && strings.Contains(msg, "outermost") {
					msg = i18n.T("main 関数からはステップアウトできません")
				}
				g.fail(m, msg)
				return
			}
			ok(map[string]any{"allThreadsContinued": true})
		case "disconnect", "terminate":
			if keep, has := args["terminateDebuggee"].(bool); g.attached && has && !keep {
				g.detach()
			}
			g.mi("-gdb-exit")
			ok(nil)
			g.kill()
		default:
			ok(nil)
		}
	}
}

func frameOf(x any) map[string]any {
	if f, ok := x.(map[string]any); ok {
		if fr, ok := f["frame"].(map[string]any); ok {
			return fr
		}
		return f
	}
	return nil
}

// startGDB starts gdb (on prog, when there is one) and sets it up.
func (g *gdbAdapter) startGDB(prog, cwd, out string) error {
	cmdline := []string{"--interpreter=mi2", "-q", "-nx"}
	if prog != "" {
		cmdline = append(cmdline, prog)
	}
	c := exec.Command("gdb", cmdline...)
	c.Dir = cwd
	core.HideWindow(c)
	stdin, err := c.StdinPipe()
	if err != nil {
		return err
	}
	stdout, err := c.StdoutPipe()
	if err != nil {
		return err
	}
	if err := c.Start(); err != nil {
		return i18n.Errorf("gdb を起動できません: %v", err)
	}
	g.mu.Lock()
	g.cmd, g.stdin, g.outPath = c, stdin, out
	g.mu.Unlock()
	go g.reader(stdout)
	for _, s := range []string{"-gdb-set new-console off", "-gdb-set mi-async on", "-gdb-set print elements 200",
		"-gdb-set print repeats 10", "-gdb-set confirm off",
		`-interpreter-exec console "skip -rfu ^std::"`, `-interpreter-exec console "skip -rfu ^__gnu_cxx::"`} {
		g.mi(s)
	}
	return nil
}

// attach joins the running process pid. gdb reads the program's symbols
// from the process itself unless prog says where they are.
func (g *gdbAdapter) attach(pid int, prog string) error {
	if pid <= 0 {
		return i18n.Errorf("プロセス ID がありません")
	}
	if err := g.startGDB(prog, "", ""); err != nil {
		return err
	}
	g.mu.Lock()
	g.attached, g.skipStop = true, true
	g.mu.Unlock()
	if _, err := g.mi(fmt.Sprintf("-target-attach %d", pid)); err != nil {
		g.mu.Lock()
		g.skipStop = false
		g.mu.Unlock()
		return i18n.Errorf("プロセス %d にアタッチできません: %v", pid, err)
	}
	return nil
}

// detach lets the program go on without gdb: it has to be stopped first.
func (g *gdbAdapter) detach() {
	g.mu.Lock()
	running := g.running
	g.mu.Unlock()
	if running {
		g.mi("-exec-interrupt")
		for i := 0; i < 40; i++ {
			g.mu.Lock()
			running = g.running
			g.mu.Unlock()
			if !running {
				break
			}
			time.Sleep(50 * time.Millisecond)
		}
	}
	g.mi("-target-detach")
}

func (g *gdbAdapter) launch(prog, cwd string, progArgs, env []string) error {
	dir, err := os.MkdirTemp("", "radgin-gdb")
	if err != nil {
		return err
	}
	in := filepath.Join(dir, "in.txt")
	out := filepath.Join(dir, "out.txt")
	os.WriteFile(in, nil, 0o644)
	os.WriteFile(out, nil, 0o644)
	if err := g.startGDB(prog, cwd, out); err != nil {
		return err
	}
	for _, kv := range env {
		g.mi("-gdb-set environment " + kv)
	}
	line := ""
	for _, a := range progArgs {
		line += quoteArg(a) + " "
	}
	_, err = g.mi(fmt.Sprintf("-exec-arguments %s< %s > %s", line, quoteArg(in), quoteArg(out)))
	return err
}

func quoteArg(p string) string { return `"` + filepath.ToSlash(p) + `"` }

func (g *gdbAdapter) pollOutput() {
	t := time.NewTicker(200 * time.Millisecond)
	defer t.Stop()
	for {
		select {
		case <-g.done:
			return
		case <-t.C:
			g.mu.Lock()
			r := g.running
			g.mu.Unlock()
			if r {
				g.flushOutput()
			}
		}
	}
}
