package dap

import (
	"bufio"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"radgin/i18n"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"radgin/core"
)

// ---------------------------------------------------------------- debug sessions (general mode)
//
// Starts the right debug adapter for a file and walks it through the DAP
// start-up: initialize, launch, breakpoints, configurationDone.

type Session struct {
	c    *dapClient
	cmd  *exec.Cmd
	Lang string // python, go, cpp
	File string
	tmp  string // a built program to remove afterwards

	OnStopped func(threadID int, reason, text string)
	OnOutput  func(category, text string)
	OnExited  func(code int)
	OnEnd     func(err error) // the session is over
	OnCont    func()

	pendingBPs map[string][]int
	bpMu       sync.Mutex
	info       map[string]map[int]core.BPSpec // conditions, hit counts and log messages
	funcs      []string                       // function breakpoints
	exc        bool                           // stop on exceptions
	attached   bool                           // joined a running process (stopping lets it go on)
	endOnce    sync.Once
	started    chan error
}

type procRW struct {
	io.Reader
	io.WriteCloser
	cmd *exec.Cmd
}

func (p *procRW) Close() error {
	p.WriteCloser.Close()
	if p.cmd.Process != nil {
		core.KillTree(p.cmd.Process.Pid)
	}
	return nil
}

func Lang(path string) string {
	switch strings.ToLower(filepath.Ext(path)) {
	case ".py", ".pyw":
		return "python"
	case ".go":
		return "go"
	case ".c", ".cpp", ".cc", ".cxx", ".c++":
		return "cpp"
	case ".java":
		return "java"
	}
	return ""
}

// buildForDebug compiles a C or C++ file with debug information.
func buildForDebug(file string) (string, error) {
	dir := filepath.Join(os.TempDir(), "radgin-debug")
	os.MkdirAll(dir, 0o755)
	base := strings.TrimSuffix(filepath.Base(file), filepath.Ext(file))
	exe := filepath.Join(dir, fmt.Sprintf("%s-%d.exe", base, time.Now().UnixNano()%1000000))
	cc, std := "g++", "-std=c++20"
	if strings.EqualFold(filepath.Ext(file), ".c") {
		cc, std = "gcc", "-std=c17"
	}
	c := exec.Command(cc, "-g", "-O0", std, file, "-o", exe)
	c.Dir = filepath.Dir(file)
	core.HideWindow(c)
	out, err := c.CombinedOutput()
	if err != nil {
		msg := strings.TrimSpace(string(out))
		if msg == "" {
			msg = err.Error()
		}
		return "", errors.New(i18n.T("コンパイルエラー:\n") + msg)
	}
	return exe, nil
}

// Start launches file under its debugger. bps maps files to 1-based lines.
// Options are what a launch.json configuration adds to a debug run.
type Options struct {
	Args []string          // the program's arguments
	Cwd  string            // its working folder ("" = the file's folder)
	Env  map[string]string // variables set for it

	BP         map[string]map[int]core.BPSpec // what breakpoints carry (file -> 1-based line)
	Funcs      []string                       // function breakpoints
	Exceptions bool                           // stop when an exception is thrown
}

// withOptions adds the options to a launch request: args, cwd and env mean
// the same to debugpy, delve and the built-in gdb and jdb adapters.
func (o Options) apply(launch map[string]any) {
	if len(o.Args) > 0 {
		launch["args"] = o.Args
	}
	if o.Cwd != "" {
		launch["cwd"] = o.Cwd
	}
	if len(o.Env) > 0 {
		launch["env"] = o.Env
	}
}

func Start(file, python string, bps map[string][]int, setup func(*Session)) (*Session, error) {
	return StartWith(file, python, bps, Options{}, setup)
}

// StartWith is Start with the options of a launch configuration.
func StartWith(file, python string, bps map[string][]int, opt Options, setup func(*Session)) (*Session, error) {
	s := &Session{Lang: Lang(file), File: file, started: make(chan error, 1), info: opt.BP, funcs: opt.Funcs, exc: opt.Exceptions}
	if setup != nil {
		setup(s)
	}
	dir := filepath.Dir(file)
	var launch map[string]any
	var rw io.ReadWriteCloser
	switch s.Lang {
	case "python":
		c := exec.Command(python, "-m", "debugpy.adapter")
		c.Dir = dir
		p, err := pipeProc(c)
		if err != nil {
			return nil, err
		}
		s.cmd, rw = c, p
		launch = map[string]any{"type": "python", "request": "launch", "name": "Radgin", "program": file, "cwd": dir,
			"console": "internalConsole", "justMyCode": true, "redirectOutput": true}
	case "go":
		out := filepath.Join(os.TempDir(), "radgin-debug", fmt.Sprintf("go-%d.exe", time.Now().UnixNano()%1000000))
		os.MkdirAll(filepath.Dir(out), 0o755)
		s.tmp = out
		c := exec.Command("dlv", "dap", "--listen=127.0.0.1:0")
		c.Dir = dir
		core.HideWindow(c)
		stdout, err := c.StdoutPipe()
		if err != nil {
			return nil, err
		}
		if err := c.Start(); err != nil {
			return nil, errors.New(i18n.T("dlv を起動できません（go install github.com/go-delve/delve/cmd/dlv@latest）: ") + err.Error())
		}
		s.cmd = c
		addr := make(chan string, 1)
		go func() {
			sc := bufio.NewScanner(stdout)
			for sc.Scan() {
				l := sc.Text()
				if i := strings.Index(l, "listening at:"); i >= 0 {
					select {
					case addr <- strings.TrimSpace(l[i+len("listening at:"):]):
					default:
					}
				}
			}
		}()
		var a string
		select {
		case a = <-addr:
		case <-time.After(15 * time.Second):
			core.KillTree(c.Process.Pid)
			return nil, errors.New(i18n.T("dlv が応答しません"))
		}
		conn, err := net.Dial("tcp", a)
		if err != nil {
			core.KillTree(c.Process.Pid)
			return nil, err
		}
		rw = conn
		program := file
		if isFile(filepath.Join(dir, "go.mod")) || hasOtherGoFiles(file) {
			program = dir // the whole package
		}
		launch = map[string]any{"request": "launch", "mode": "debug", "program": program, "cwd": dir, "output": out, "outputMode": "remote"}
	case "cpp":
		exe, err := buildForDebug(file)
		if err != nil {
			return nil, err
		}
		s.tmp = exe
		rw = newGDBAdapter()
		launch = map[string]any{"program": exe, "cwd": dir}
	case "java":
		rw = newJDBAdapter()
		launch = map[string]any{"program": file, "cwd": dir}
	default:
		return nil, errors.New(i18n.Tf("%s のデバッグには対応していません（Python, Go, C/C++, Java のみ）", filepath.Ext(file)))
	}
	opt.apply(launch)
	return s.run(rw, "launch", launch, bps)
}

// run walks the connection through the DAP start-up with the given launch or
// attach request.
func (s *Session) run(rw io.ReadWriteCloser, request string, launch map[string]any, bps map[string][]int) (*Session, error) {
	s.c = newDAP(rw)
	s.c.onEvent = s.event
	s.c.onClose = func(err error) { s.end(err) }
	s.c.onReq = func(m *Message) { s.c.respond(m, map[string]any{}) }
	s.c.start()
	s.c.Request("initialize", map[string]any{"clientID": "radgin", "clientName": "Radgin", "adapterID": s.Lang,
		"linesStartAt1": true, "columnsStartAt1": true, "pathFormat": "path", "locale": "ja",
		"supportsVariableType": true, "supportsRunInTerminalRequest": false}, func(m *Message) {
		if !m.Success {
			s.fail("initialize: " + m.Message)
			return
		}
		s.c.Request(request, launch, func(m *Message) {
			if !m.Success {
				s.fail(m.Message)
			}
		})
	})
	s.pendingBPs = bps
	select {
	case err := <-s.started:
		if err != nil {
			s.Stop()
			return nil, err
		}
	case <-time.After(60 * time.Second):
		s.Stop()
		return nil, errors.New(i18n.T("デバッガが応答しません"))
	}
	return s, nil
}

func hasOtherGoFiles(file string) bool {
	ents, _ := os.ReadDir(filepath.Dir(file))
	for _, e := range ents {
		if strings.HasSuffix(e.Name(), ".go") && !strings.HasSuffix(e.Name(), "_test.go") && !strings.EqualFold(e.Name(), filepath.Base(file)) {
			return true
		}
	}
	return false
}

func pipeProc(c *exec.Cmd) (*procRW, error) {
	core.HideWindow(c)
	in, err := c.StdinPipe()
	if err != nil {
		return nil, err
	}
	out, err := c.StdoutPipe()
	if err != nil {
		return nil, err
	}
	stderr := &core.LimitBuffer{Max: 8 << 10}
	c.Stderr = stderr
	if err := c.Start(); err != nil {
		return nil, err
	}
	return &procRW{Reader: out, WriteCloser: in, cmd: c}, nil
}

func (s *Session) fail(msg string) {
	select {
	case s.started <- errors.New(msg):
	default:
		if s.OnOutput != nil {
			s.OnOutput("stderr", msg+"\n")
		}
	}
}

func (s *Session) event(m *Message) {
	switch m.Event {
	case "initialized":
		for f, lines := range s.pendingBPs {
			s.SetBreakpoints(f, lines)
		}
		s.setFunctionBreakpoints(s.funcs)
		s.setExceptionFilters(s.exc)
		s.c.Request("configurationDone", nil, func(m *Message) {
			if !m.Success {
				s.fail(m.Message)
				return
			}
			select {
			case s.started <- nil:
			default:
			}
		})
	case "stopped":
		var b struct {
			Reason      string `json:"reason"`
			ThreadID    int    `json:"threadId"`
			Description string `json:"description"`
			Text        string `json:"text"`
		}
		jsonUnmarshal(m.Body, &b)
		if s.OnStopped != nil {
			t := b.Text
			if t == "" {
				t = b.Description
			}
			s.OnStopped(b.ThreadID, b.Reason, t)
		}
	case "continued":
		if s.OnCont != nil {
			s.OnCont()
		}
	case "output":
		var b struct {
			Category string `json:"category"`
			Output   string `json:"output"`
		}
		jsonUnmarshal(m.Body, &b)
		if b.Category == "telemetry" {
			return
		}
		if s.OnOutput != nil {
			s.OnOutput(b.Category, b.Output)
		}
	case "exited":
		var b struct {
			ExitCode int `json:"exitCode"`
		}
		jsonUnmarshal(m.Body, &b)
		if s.OnExited != nil {
			s.OnExited(b.ExitCode)
		}
	case "terminated":
		s.Stop()
	}
}

// SetBPInfo tells the session what the breakpoints of a file carry (by
// 1-based line). Call SetBreakpoints afterwards to send them.
func (s *Session) SetBPInfo(file string, m map[int]core.BPSpec) {
	s.bpMu.Lock()
	if s.info == nil {
		s.info = map[string]map[int]core.BPSpec{}
	}
	s.info[file] = m
	s.bpMu.Unlock()
}

func (s *Session) specAt(file string, line int) core.BPSpec {
	s.bpMu.Lock()
	defer s.bpMu.Unlock()
	return s.info[file][line]
}

// SetFunctionBreakpoints sets the breakpoints on functions, by name.
func (s *Session) SetFunctionBreakpoints(names []string) {
	s.bpMu.Lock()
	s.funcs = names
	s.bpMu.Unlock()
	s.setFunctionBreakpoints(names)
}

func (s *Session) setFunctionBreakpoints(names []string) {
	if len(names) == 0 && s.Lang == "java" {
		return
	}
	bs := []map[string]any{}
	for _, n := range names {
		bs = append(bs, map[string]any{"name": n})
	}
	s.c.Request("setFunctionBreakpoints", map[string]any{"breakpoints": bs}, nil)
}

// SetExceptionBreakpoints turns stopping on exceptions on or off.
func (s *Session) SetExceptionBreakpoints(on bool) {
	s.bpMu.Lock()
	s.exc = on
	s.bpMu.Unlock()
	s.setExceptionFilters(on)
}

// exceptionFilters are the adapter's names for "stop when thrown".
func exceptionFilters(lang string) []string {
	switch lang {
	case "python":
		return []string{"raised", "uncaught"}
	case "cpp":
		return []string{"throw"}
	}
	return []string{}
}

func (s *Session) setExceptionFilters(on bool) {
	f := []string{}
	if on {
		f = exceptionFilters(s.Lang)
	}
	s.c.Request("setExceptionBreakpoints", map[string]any{"filters": f}, nil)
}

// dapHit words a hit count for debugpy and Delve. A bare "5" means "from the
// 5th hit on" in Radgin (and in gdb); those two read it as "the 5th hit only".
func dapHit(h string) string {
	if _, err := strconv.Atoi(h); err == nil {
		return ">=" + h
	}
	return h
}

func (s *Session) SetBreakpoints(file string, lines []int) {
	var bs []map[string]any
	for _, l := range lines {
		b := map[string]any{"line": l}
		if sp := s.specAt(file, l); !sp.Plain() {
			if c := strings.TrimSpace(sp.Cond); c != "" {
				b["condition"] = c
			}
			if h := strings.TrimSpace(sp.Hit); h != "" {
				b["hitCondition"] = dapHit(h)
			}
			if m := strings.TrimSpace(sp.Log); m != "" {
				b["logMessage"] = m
			}
		}
		bs = append(bs, b)
	}
	if bs == nil {
		bs = []map[string]any{}
	}
	s.c.Request("setBreakpoints", map[string]any{"source": map[string]any{"path": file, "name": filepath.Base(file)},
		"breakpoints": bs, "lines": lines}, nil)
}

func (s *Session) end(err error) {
	s.endOnce.Do(func() {
		select {
		case s.started <- errors.New(i18n.T("デバッガが終了しました")):
		default:
		}
		if s.cmd != nil && s.cmd.Process != nil {
			core.KillTree(s.cmd.Process.Pid)
		}
		if s.tmp != "" {
			go func(p string) {
				time.Sleep(time.Second)
				os.Remove(p)
			}(s.tmp)
		}
		if s.OnEnd != nil {
			s.OnEnd(err)
		}
	})
}

// Stop ends the program and the debugger.
func (s *Session) Stop() {
	done := make(chan struct{})
	var once sync.Once // the answer can come twice: from the adapter and from a closing connection
	s.c.Request("disconnect", map[string]any{"terminateDebuggee": !s.attached}, func(*Message) { once.Do(func() { close(done) }) })
	go func() {
		select {
		case <-done:
		case <-time.After(2 * time.Second):
		}
		s.c.close()
		s.end(nil)
	}()
}

func (s *Session) Step(cmd string, thread int) {
	s.c.Request(cmd, map[string]any{"threadId": thread}, nil)
}

func (s *Session) Stack(thread int, fn func([]Frame)) {
	s.c.Request("stackTrace", map[string]any{"threadId": thread, "startFrame": 0, "levels": 50}, func(m *Message) {
		var b struct {
			StackFrames []Frame `json:"stackFrames"`
		}
		jsonUnmarshal(m.Body, &b)
		fn(b.StackFrames)
	})
}

func (s *Session) Scopes(frame int, fn func([]Scope)) {
	s.c.Request("scopes", map[string]any{"frameId": frame}, func(m *Message) {
		var b struct {
			Scopes []Scope `json:"scopes"`
		}
		jsonUnmarshal(m.Body, &b)
		fn(b.Scopes)
	})
}

func (s *Session) Variables(ref int, fn func([]Var)) {
	s.c.Request("variables", map[string]any{"variablesReference": ref}, func(m *Message) {
		var b struct {
			Variables []Var `json:"variables"`
		}
		jsonUnmarshal(m.Body, &b)
		fn(b.Variables)
	})
}

func (s *Session) Evaluate(expr string, frame int, ctx string, fn func(result string, ref int, err string)) {
	args := map[string]any{"expression": expr, "context": ctx}
	if frame > 0 || s.Lang != "" {
		args["frameId"] = frame
	}
	s.c.Request("evaluate", args, func(m *Message) {
		var b struct {
			Result             string `json:"result"`
			VariablesReference int    `json:"variablesReference"`
		}
		jsonUnmarshal(m.Body, &b)
		if !m.Success {
			fn("", 0, m.Message)
			return
		}
		fn(b.Result, b.VariablesReference, "")
	})
}

// Request sends any DAP request; fn (optional) gets the response.
func (s *Session) Request(cmd string, args any, fn func(*Message)) { s.c.Request(cmd, args, fn) }

// isFile reports whether path is a non-empty regular file.
func isFile(path string) bool {
	fi, err := os.Stat(path)
	return err == nil && !fi.IsDir() && fi.Size() > 0
}

// argStrings reads a launch request's "args": the strings in the array.
func argStrings(v any) []string {
	var out []string
	switch a := v.(type) {
	case []string:
		return a
	case []any:
		for _, x := range a {
			if s, ok := x.(string); ok {
				out = append(out, s)
			}
		}
	}
	return out
}

// envPairs reads a launch request's "env" as NAME=value strings.
func envPairs(v any) []string {
	var out []string
	switch m := v.(type) {
	case map[string]string:
		for k, val := range m {
			out = append(out, k+"="+val)
		}
	case map[string]any:
		for k, val := range m {
			if s, ok := val.(string); ok {
				out = append(out, k+"="+s)
			}
		}
	}
	sort.Strings(out)
	return out
}
