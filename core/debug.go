package core

import (
	"bufio"
	"bytes"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"radgin/i18n"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
)

type DebugVar struct {
	Name  string `json:"name"`
	Type  string `json:"type"`
	Value string `json:"value"`
	Arg   bool   `json:"arg"`
}

type DebugFrame struct {
	Level int    `json:"level"`
	Func  string `json:"func"`
	File  string `json:"file"`
	Line  int    `json:"line"`
}

type DebugState struct {
	Reason string       `json:"reason"`
	Signal string       `json:"signal"`
	Line   int          `json:"line"`
	Func   string       `json:"func"`
	File   string       `json:"file"`
	InMain bool         `json:"inMain"`
	Locals []DebugVar   `json:"locals"`
	Frames []DebugFrame `json:"frames"`
	Output string       `json:"output"`
}

type DebugExit struct {
	Reason   string `json:"reason"`
	ExitCode int    `json:"exitCode"`
	Output   string `json:"output"`
	Message  string `json:"message"`
}

type gdbSession struct {
	app     *Engine
	cmd     *exec.Cmd
	stdin   io.WriteCloser
	stderr  bytes.Buffer
	outPath string

	wmu     sync.Mutex
	pmu     sync.Mutex
	tok     int
	pending map[int]chan miRecord

	bmu  sync.Mutex
	bps  map[int]string    // source line -> gdb breakpoint number
	logs map[string]string // gdb breakpoint number -> log message (a logpoint)

	done     chan struct{}
	endOnce  sync.Once
	stopSeq  int
	stopSeqM sync.Mutex
}

var errNoSession = error(i18n.Err(i18n.N("デバッグセッションがありません")))

func (s *gdbSession) send(cmd string) (miRecord, error) {
	s.pmu.Lock()
	s.tok++
	t := s.tok
	ch := make(chan miRecord, 1)
	s.pending[t] = ch
	s.pmu.Unlock()

	s.wmu.Lock()
	_, err := fmt.Fprintf(s.stdin, "%d%s\n", t, cmd)
	s.wmu.Unlock()
	if err != nil {
		return miRecord{}, err
	}
	select {
	case r := <-ch:
		if r.class == "error" {
			return r, errors.New(miStr(r.results, "msg"))
		}
		return r, nil
	case <-s.done:
		return miRecord{}, errors.New(i18n.T("gdb が終了しました"))
	case <-time.After(20 * time.Second):
		return miRecord{}, i18n.Errorf("gdb 応答タイムアウト: %s", cmd)
	}
}

func (s *gdbSession) console(c string) error {
	_, err := s.send("-interpreter-exec console " + miQuote(c))
	return err
}

func (s *gdbSession) reader(r io.Reader) {
	sc := bufio.NewScanner(r)
	sc.Buffer(make([]byte, 1<<20), 64<<20)
	for sc.Scan() {
		rec, ok := parseMILine(sc.Text())
		if !ok {
			continue
		}
		switch rec.kind {
		case '^':
			if rec.hasTok {
				s.pmu.Lock()
				ch := s.pending[rec.token]
				delete(s.pending, rec.token)
				s.pmu.Unlock()
				if ch != nil {
					ch <- rec
				}
			}
		case '*':
			switch rec.class {
			case "stopped":
				s.stopSeqM.Lock()
				s.stopSeq++
				seq := s.stopSeq
				s.stopSeqM.Unlock()
				go s.onStopped(rec, seq)
			case "running":
				s.app.emit("debug:running")
			}
		case '~', '&', '@':
			if t := strings.TrimSpace(rec.text); t != "" {
				s.app.emit("debug:log", rec.text)
			}
		}
	}
	close(s.done)
	s.finish(DebugExit{Reason: "gdb-exited", ExitCode: -1, Output: s.readOutput(), Message: strings.TrimSpace(s.stderr.String())})
}

func (s *gdbSession) finish(ex DebugExit) {
	s.endOnce.Do(func() {
		s.app.emit("debug:exited", ex)
		go func() {
			s.wmu.Lock()
			fmt.Fprintln(s.stdin, "-gdb-exit")
			s.wmu.Unlock()
			select {
			case <-s.done:
			case <-time.After(1500 * time.Millisecond):
				s.cmd.Process.Kill()
			}
			s.cmd.Wait()
		}()
		s.app.dbgMu.Lock()
		if s.app.dbg == s {
			s.app.dbg = nil
		}
		s.app.dbgMu.Unlock()
	})
}

func (s *gdbSession) readOutput() string {
	b, err := os.ReadFile(s.outPath)
	if err != nil {
		return ""
	}
	const max = 64 << 10
	if len(b) > max {
		return i18n.T("…(先頭省略)\n") + string(b[len(b)-max:])
	}
	return string(b)
}

func (s *gdbSession) onStopped(rec miRecord, seq int) {
	reason := miStr(rec.results, "reason")
	if strings.HasPrefix(reason, "exited") {
		code := 0
		if ec := miStr(rec.results, "exit-code"); ec != "" {
			v, _ := strconv.ParseInt(ec, 8, 64) // gdb prints exit codes in octal
			code = int(v)
		}
		msg := i18n.T("プログラムが正常終了しました")
		if code != 0 {
			msg = i18n.T("プログラムが終了しました: ") + describeExit(code)
		}
		if reason == "exited-signalled" {
			msg = i18n.T("シグナルで終了: ") + miStr(rec.results, "signal-meaning")
		}
		s.finish(DebugExit{Reason: reason, ExitCode: code, Output: s.readOutput(), Message: msg})
		return
	}
	if reason == "breakpoint-hit" {
		num := miStr(rec.results, "bkptno")
		s.bmu.Lock()
		msg, isLog := s.logs[num]
		s.bmu.Unlock()
		if isLog {
			s.logHit(msg)
			return
		}
	}
	st := DebugState{Reason: reason}
	if f, ok := rec.results["frame"].(map[string]any); ok {
		st.Func = miStr(f, "func")
		st.File = filepath.Base(miStr(f, "file"))
		st.Line, _ = strconv.Atoi(miStr(f, "line"))
	}
	if reason == "signal-received" {
		st.Signal = miStr(rec.results, "signal-name") + " (" + miStr(rec.results, "signal-meaning") + ")"
	}
	st.InMain = st.File == "main.cpp"
	st.Frames = s.frames()
	st.Locals = s.locals()
	st.Output = s.readOutput()

	// Drop stale snapshots if the user already stepped again.
	s.stopSeqM.Lock()
	stale := seq != s.stopSeq
	s.stopSeqM.Unlock()
	if !stale {
		s.app.emit("debug:stopped", st)
	}
}

func (s *gdbSession) frames() []DebugFrame {
	out := []DebugFrame{}
	r, err := s.send("-stack-list-frames 0 40")
	if err != nil {
		return out
	}
	list, _ := r.results["stack"].([]any)
	for _, it := range list {
		f, _ := it.(map[string]any)
		lv, _ := strconv.Atoi(miStr(f, "level"))
		ln, _ := strconv.Atoi(miStr(f, "line"))
		out = append(out, DebugFrame{Level: lv, Func: miStr(f, "func"), File: filepath.Base(miStr(f, "file")), Line: ln})
	}
	return out
}

func (s *gdbSession) locals() []DebugVar {
	out := []DebugVar{}
	r, err := s.send("-stack-list-variables --simple-values")
	if err != nil {
		return out
	}
	list, _ := r.results["variables"].([]any)
	for i, it := range list {
		if i >= 100 {
			break
		}
		v, _ := it.(map[string]any)
		dv := DebugVar{Name: miStr(v, "name"), Type: miStr(v, "type"), Arg: miStr(v, "arg") == "1"}
		if val, ok := v["value"].(string); ok && classify(dv.Type) == "other" {
			dv.Value = val
		} else {
			dv.Value = s.smartFormat(dv.Name, dv.Type, 0)
		}
		out = append(out, dv)
	}
	// Arguments first, then locals in declaration order as gdb gave them.
	sort.SliceStable(out, func(i, j int) bool { return out[i].Arg && !out[j].Arg })
	return out
}

func (s *gdbSession) eval(expr string) (string, error) {
	r, err := s.send("-data-evaluate-expression " + miQuote(expr))
	if err != nil {
		return "", err
	}
	return miStr(r.results, "value"), nil
}

func (s *gdbSession) typeOf(expr string) (string, error) {
	r, err := s.send("-var-create - * " + miQuote(expr))
	if err != nil {
		return "", err
	}
	if n := miStr(r.results, "name"); n != "" {
		s.send("-var-delete " + n)
	}
	return miStr(r.results, "type"), nil
}

func classify(t string) string {
	t = strings.TrimSpace(t)
	t = strings.TrimPrefix(t, "const ")
	t = strings.TrimSpace(strings.TrimSuffix(strings.TrimSuffix(t, "&"), "const"))
	switch {
	case t == "std::string" || strings.HasPrefix(t, "std::__cxx11::basic_string<char") || strings.HasPrefix(t, "std::basic_string<char"):
		return "string"
	case strings.HasPrefix(t, "std::vector<bool"):
		return "other"
	case strings.HasPrefix(t, "std::vector<") || strings.HasPrefix(t, "std::__debug::vector<"):
		return "vector"
	}
	return "other"
}

// firstTemplateArg("std::vector<std::vector<int>, alloc>") == "std::vector<int>"
func firstTemplateArg(t string) string {
	i := strings.IndexByte(t, '<')
	if i < 0 {
		return ""
	}
	depth := 0
	for j := i + 1; j < len(t); j++ {
		switch t[j] {
		case '<':
			depth++
		case '>':
			if depth == 0 {
				return strings.TrimSpace(t[i+1 : j])
			}
			depth--
		case ',':
			if depth == 0 {
				return strings.TrimSpace(t[i+1 : j])
			}
		}
	}
	return ""
}

var addrPrefixRe = regexp.MustCompile(`^0x[0-9a-fA-F]+ `)

// smartFormat renders std::vector / std::string readably (this gdb has no Python pretty printers).
func (s *gdbSession) smartFormat(expr, typ string, depth int) string {
	kind := classify(typ)
	if kind == "other" {
		raw, err := s.eval(expr)
		if err != nil {
			return "<" + err.Error() + ">"
		}
		switch {
		case strings.Contains(raw, "_M_dataplus"):
			kind = "string"
		case strings.Contains(raw, "_M_impl") && strings.Contains(raw, "_M_start = 0x"):
			kind, typ = "vector", ""
		default:
			return raw
		}
	}
	switch kind {
	case "string":
		v, err := s.eval("(" + expr + ")._M_dataplus._M_p")
		if err != nil {
			return "<" + err.Error() + ">"
		}
		return addrPrefixRe.ReplaceAllString(v, "")
	case "vector":
		nStr, err := s.eval("(" + expr + ")._M_impl._M_finish - (" + expr + ")._M_impl._M_start")
		if err != nil {
			return "<" + err.Error() + ">"
		}
		n, _ := strconv.Atoi(nStr)
		if n <= 0 {
			return "{} (size=0)"
		}
		elem := firstTemplateArg(typ)
		ek := classify(elem)
		if elem != "" && ek != "other" && depth < 2 {
			lim := min(n, 30)
			parts := make([]string, 0, lim)
			for i := 0; i < lim; i++ {
				parts = append(parts, s.smartFormat(fmt.Sprintf("(%s)._M_impl._M_start[%d]", expr, i), elem, depth+1))
			}
			tail := ""
			if n > lim {
				tail = ", …"
			}
			sep := ", "
			if ek == "vector" && depth == 0 {
				sep = ",\n "
			}
			return fmt.Sprintf("{%s%s} (size=%d)", strings.Join(parts, sep), tail, n)
		}
		lim := min(n, 200)
		v, err := s.eval(fmt.Sprintf("*(%s)._M_impl._M_start@%d", expr, lim))
		if err != nil {
			return "<" + err.Error() + ">"
		}
		if n > lim {
			v = strings.TrimSuffix(v, "}") + ", …}"
		}
		return fmt.Sprintf("%s (size=%d)", v, n)
	}
	return ""
}

func (a *Engine) session() *gdbSession {
	a.dbgMu.Lock()
	defer a.dbgMu.Unlock()
	return a.dbg
}

// DebugStart builds with debug flags, launches gdb and runs to the first breakpoint
// (or to main if there are none). info holds the conditions, hit counts and
// log messages of the breakpoints that have any (by line).
func (a *Engine) DebugStart(src, input string, breakpoints []int, info map[int]BPSpec) (CompileResult, error) {
	a.DebugStop()
	c := a.compile(src, true)
	if !c.OK {
		return c, nil
	}
	dir := workDir()
	if err := os.WriteFile(filepath.Join(dir, "in.txt"), []byte(input), 0o644); err != nil {
		return c, err
	}
	outPath := filepath.Join(dir, "out.txt")
	os.WriteFile(outPath, nil, 0o644)

	cmd := exec.Command(a.cfg().GDB, "--interpreter=mi2", "-q", "-nx", c.exe)
	cmd.Dir = dir
	hideWindow(cmd)
	stdin, err := cmd.StdinPipe()
	if err != nil {
		return c, err
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return c, err
	}
	s := &gdbSession{app: a, cmd: cmd, stdin: stdin, outPath: outPath,
		pending: map[int]chan miRecord{}, bps: map[int]string{}, logs: map[string]string{}, done: make(chan struct{})}
	cmd.Stderr = &s.stderr
	if err := cmd.Start(); err != nil {
		return c, i18n.Errorf("gdb を起動できません (%s): %v", a.cfg().GDB, err)
	}
	go s.reader(stdout)

	s.send("-gdb-set new-console off")
	s.send("-gdb-set mi-async on")
	s.send("-gdb-set print elements 200")
	s.send("-gdb-set print repeats 10")
	s.send("-gdb-set confirm off")
	// Don't step into the standard library.
	s.console("skip -rfu ^std::")
	s.console("skip -rfu ^__gnu_cxx::")

	for _, ln := range breakpoints {
		s.addBreakpoint(ln, info[ln])
	}
	if len(breakpoints) == 0 {
		s.send("-break-insert -t main")
	}
	if _, err := s.send("-exec-arguments < in.txt > out.txt"); err != nil {
		s.kill()
		return c, err
	}
	a.dbgMu.Lock()
	a.dbg = s
	a.dbgMu.Unlock()
	if _, err := s.send("-exec-run"); err != nil {
		s.kill()
		return c, i18n.Errorf("実行開始に失敗: %v", err)
	}
	return c, nil
}

func (s *gdbSession) addBreakpoint(line int, spec BPSpec) error {
	r, err := s.send(spec.MIInsert(fmt.Sprintf("main.cpp:%d", line)))
	if err != nil {
		return err
	}
	if b, ok := r.results["bkpt"].(map[string]any); ok {
		num := miStr(b, "number")
		s.bmu.Lock()
		s.bps[line] = num
		if strings.TrimSpace(spec.Log) != "" {
			s.logs[num] = spec.Log
		}
		s.bmu.Unlock()
		if c := spec.MIAfter(num); c != "" && strings.TrimSpace(spec.Log) == "" {
			s.send(c)
		}
	}
	return nil
}

// logHit prints the message of a logpoint that gdb stopped at, and goes on.
func (s *gdbSession) logHit(msg string) {
	text := RenderLog(msg, func(expr string) string {
		t, err := s.typeOf(expr)
		if err != nil {
			return "<" + err.Error() + ">"
		}
		return s.smartFormat(expr, t, 0)
	})
	s.app.emit("debug:log", text+"\n")
	s.send("-exec-continue")
}

func (s *gdbSession) kill() {
	s.finish(DebugExit{Reason: "stopped", ExitCode: -1, Output: s.readOutput(), Message: i18n.T("デバッグを停止しました")})
}

func (a *Engine) DebugStop() {
	if s := a.session(); s != nil {
		s.kill()
	}
}

// DebugCommand: continue | next | step | finish | pause
func (a *Engine) DebugCommand(action string) error {
	s := a.session()
	if s == nil {
		return errNoSession
	}
	m := map[string]string{
		"continue": "-exec-continue",
		"next":     "-exec-next",
		"step":     "-exec-step",
		"finish":   "-exec-finish",
		"pause":    "-exec-interrupt",
	}
	c, ok := m[action]
	if !ok {
		return fmt.Errorf("unknown action %q", action)
	}
	_, err := s.send(c)
	if err != nil && action == "finish" && strings.Contains(err.Error(), "outermost") {
		return errors.New(i18n.T("main 関数からはステップアウトできません"))
	}
	return err
}

// DebugSetBreakpoint sets or removes the breakpoint on a line; spec is what
// it carries (a breakpoint that is already there is replaced).
func (a *Engine) DebugSetBreakpoint(line int, on bool, spec BPSpec) error {
	s := a.session()
	if s == nil {
		return nil // stored in the UI; applied at next start
	}
	s.bmu.Lock()
	n, ok := s.bps[line]
	delete(s.bps, line)
	delete(s.logs, n)
	s.bmu.Unlock()
	var err error
	if ok {
		_, err = s.send("-break-delete " + n)
	}
	if on {
		return s.addBreakpoint(line, spec)
	}
	return err
}

// DebugEval evaluates a watch expression in the current frame.
func (a *Engine) DebugEval(expr string) string {
	s := a.session()
	if s == nil {
		return i18n.T("<未実行>")
	}
	t, err := s.typeOf(expr)
	if err != nil {
		return "<" + err.Error() + ">"
	}
	return s.smartFormat(expr, t, 0)
}

// DebugSelectFrame switches the frame used for locals/watches and returns its locals.
func (a *Engine) DebugSelectFrame(level int) ([]DebugVar, error) {
	s := a.session()
	if s == nil {
		return nil, errNoSession
	}
	if _, err := s.send(fmt.Sprintf("-stack-select-frame %d", level)); err != nil {
		return nil, err
	}
	return s.locals(), nil
}
