package dap

import (
	"bufio"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"radgin/i18n"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"

	"radgin/core"
)

// ---------------------------------------------------------------- jdb behind DAP
//
// Java is debugged with jdb, which comes with every JDK. Like gdb it does not
// speak DAP, so this in-process adapter turns DAP requests into jdb commands
// and reads jdb's text answers back. The program is compiled with javac -g
// and started by us with a JDWP agent; jdb attaches to it. The program's own
// output never mixes with jdb's that way.

type jdbAdapter struct {
	dap   *dapClient
	java  *exec.Cmd // the program
	jdb   *exec.Cmd
	stdin io.WriteCloser // jdb's
	dir   string         // the source folder
	tmp   string         // javac's output
	file  string         // the file being debugged

	mu      sync.Mutex
	wait    chan []string // the command waiting for its prompt
	lines   []string      // what it has answered so far
	stop    string        // a stop seen; reported at the next thread prompt
	stopTxt string
	ready   chan struct{}          // jdb has attached
	started bool                   // "VM Started" seen
	frame   int                    // jdb's current frame (1 = the top)
	refs    []jdbRef               // variablesReference-1 -> what it shows
	bps     map[string][]string    // file -> "Cls:line" set in jdb
	specs   map[string]core.BPSpec // "Cls:line" -> condition, hit count, log message
	hits    map[string]int         // "Cls:line" -> how often it was reached with the condition true
	hitText string                 // the "Breakpoint hit:" line of the stop being reported

	done   chan struct{}
	queue  chan func()
	ended  sync.Once
	exited sync.Once
}

type jdbRef struct {
	frame int
	expr  string // "" = the frame's locals
}

// newJDBAdapter returns the client's end of a DAP connection to jdb.
func newJDBAdapter() io.ReadWriteCloser {
	c2aR, c2aW := io.Pipe()
	a2cR, a2cW := io.Pipe()
	client := &pipeEnd{Reader: a2cR, Writer: c2aW, closers: []io.Closer{c2aW, a2cR}}
	adapter := &pipeEnd{Reader: c2aR, Writer: a2cW, closers: []io.Closer{c2aR, a2cW}}
	j := &jdbAdapter{bps: map[string][]string{}, specs: map[string]core.BPSpec{}, hits: map[string]int{}, ready: make(chan struct{}), done: make(chan struct{}),
		queue: make(chan func(), 64), frame: 1}
	go func() {
		for {
			select {
			case f := <-j.queue:
				f()
			case <-j.done:
				return
			}
		}
	}()
	j.dap = newDAP(adapter)
	j.dap.onReq = j.request
	j.dap.onClose = func(error) { j.kill() }
	j.dap.start()
	return client
}

func (j *jdbAdapter) event(name string, body any) {
	j.dap.send(map[string]any{"seq": 0, "type": "event", "event": name, "body": body})
}

func (j *jdbAdapter) fail(req *Message, msg string) {
	j.dap.send(map[string]any{"seq": 0, "type": "response", "request_seq": req.Seq, "command": req.Command,
		"success": false, "message": msg})
}

// javaTool finds a JDK program: JAVA_HOME's first, then the one on PATH.
func javaTool(name string) string {
	if h := os.Getenv("JAVA_HOME"); h != "" {
		for _, ext := range []string{".exe", ""} {
			p := filepath.Join(h, "bin", name+ext)
			if st, err := os.Stat(p); err == nil && !st.IsDir() {
				return p
			}
		}
	}
	if p, err := exec.LookPath(name); err == nil {
		return p
	}
	return ""
}

// HasJDB reports whether a JDK with jdb is installed.
func HasJDB() bool { return javaTool("jdb") != "" && javaTool("javac") != "" }

var javaPkgRe = regexp.MustCompile(`(?m)^\s*package\s+([\w.]+)\s*;`)

// JavaClass is the class to run for a .java file (its package + its name).
func JavaClass(file string) string { return javaClass(file) }

// javaClass is the class jdb knows the file's top class by.
func javaClass(file string) string {
	cls := strings.TrimSuffix(filepath.Base(file), filepath.Ext(file))
	if b, err := os.ReadFile(file); err == nil {
		if m := javaPkgRe.FindSubmatch(b); m != nil {
			return string(m[1]) + "." + cls
		}
	}
	return cls
}

// ---------------------------------------------------------------- reading jdb

// jdbPromptRe is one prompt at the start of what jdb wrote: "> " when no
// thread is stopped, "main[1] " (thread[frame]) when one is.
var jdbPromptRe = regexp.MustCompile(`^(> |[\w$.\-]+\[\d+\] )`)

func (j *jdbAdapter) reader(r io.Reader) {
	br := bufio.NewReaderSize(r, 64<<10)
	var buf []byte
	chunk := make([]byte, 32<<10)
	for {
		n, err := br.Read(chunk)
		buf = append(buf, chunk[:n]...)
		for {
			if m := jdbPromptRe.Find(buf); m != nil {
				buf = buf[len(m):]
				j.prompt(string(m) != "> ")
				continue
			}
			i := strings.IndexByte(string(buf), '\n')
			if i < 0 {
				break
			}
			line := strings.TrimRight(string(buf[:i]), "\r")
			buf = buf[i+1:]
			j.line(line)
		}
		if err != nil {
			break
		}
	}
	j.kill()
}

// line handles one line jdb wrote.
func (j *jdbAdapter) line(s string) {
	j.mu.Lock()
	defer j.mu.Unlock()
	switch {
	case strings.HasPrefix(s, "VM Started"):
		j.started = true
	case strings.HasPrefix(s, "Breakpoint hit:"):
		j.stop, j.stopTxt, j.hitText = "breakpoint", "", s
	case strings.HasPrefix(s, "Step completed:"):
		j.stop, j.stopTxt = "step", ""
	case strings.HasPrefix(s, "Exception occurred:"):
		j.stop, j.stopTxt = "exception", strings.TrimSpace(strings.TrimPrefix(s, "Exception occurred:"))
	case strings.HasPrefix(s, "Stopping due to deferred breakpoint errors"):
		if j.stop == "" {
			j.stop = "pause"
		}
	case strings.HasPrefix(s, "Unable to set"):
		go j.event("output", map[string]any{"category": "console", "output": "jdb: " + s + "\n"})
	}
	if j.wait != nil {
		j.lines = append(j.lines, s)
	}
}

// prompt handles a prompt: it ends the waiting command's answer, and a
// thread prompt after a stop reports the stop.
func (j *jdbAdapter) prompt(thread bool) {
	j.mu.Lock()
	defer j.mu.Unlock()
	if !j.started {
		return
	}
	select {
	case <-j.ready:
	default:
		close(j.ready)
		return
	}
	if thread && j.stop != "" {
		why, txt := j.stop, j.stopTxt
		j.stop, j.stopTxt = "", ""
		j.frame = 1
		j.refs = nil
		if why == "breakpoint" {
			if key, spec, has := j.specOfHit(j.hitText); has {
				// a breakpoint with a condition, a hit count or a log message:
				// jdb cannot have them, so look here and go on if it is not for us
				go j.conditional(key, spec)
				if j.wait != nil {
					j.wait <- j.lines
					j.wait, j.lines = nil, nil
				}
				return
			}
		}
		go j.event("stopped", map[string]any{"reason": why, "threadId": 1, "allThreadsStopped": true, "text": txt})
	}
	if j.wait != nil {
		j.wait <- j.lines
		j.wait, j.lines = nil, nil
	}
}

// cmd sends a command and returns the lines jdb answered before its prompt.
func (j *jdbAdapter) cmd(c string) ([]string, error) {
	ch := make(chan []string, 1)
	j.mu.Lock()
	if j.stdin == nil {
		j.mu.Unlock()
		return nil, errors.New(i18n.T("jdb が動いていません"))
	}
	j.wait, j.lines = ch, nil
	_, err := io.WriteString(j.stdin, c+"\n")
	j.mu.Unlock()
	if err != nil {
		return nil, err
	}
	select {
	case ls := <-ch:
		return ls, nil
	case <-j.done:
		return nil, errors.New(i18n.T("jdb が終了しました"))
	case <-time.After(20 * time.Second):
		j.mu.Lock()
		j.wait, j.lines = nil, nil
		j.mu.Unlock()
		return nil, errors.New(i18n.T("jdb が応答しません"))
	}
}

// at makes frame f (1 = the top) jdb's current frame.
func (j *jdbAdapter) at(f int) error {
	if f < 1 || f == j.frame {
		return nil
	}
	c := fmt.Sprintf("up %d", f-j.frame)
	if f < j.frame {
		c = fmt.Sprintf("down %d", j.frame-f)
	}
	ls, err := j.cmd(c)
	if err != nil {
		return err
	}
	if e := jdbError(ls); e != "" {
		return errors.New(e)
	}
	j.frame = f
	return nil
}

// jdbError picks the error out of an answer ("" when there is none).
func jdbError(ls []string) string {
	for _, l := range ls {
		t := strings.TrimSpace(l)
		if i := strings.Index(t, "Exception: "); i >= 0 && !strings.Contains(t, " = ") {
			return t[i+len("Exception: "):]
		}
		for _, p := range []string{"No frames", "No default thread", "Current thread isnt suspended", "Thread is not running",
			"No local variables", "Local variable information not available", "Unable to set", "Invalid"} {
			if strings.HasPrefix(t, p) {
				return t
			}
		}
	}
	return ""
}

func (j *jdbAdapter) ref(f int, expr string) int {
	j.refs = append(j.refs, jdbRef{f, expr})
	return len(j.refs)
}

// value is a variable as DAP shows it; objects and arrays can be opened.
func (j *jdbAdapter) value(name, val string, f int, expr string) map[string]any {
	v := map[string]any{"name": name, "value": val, "variablesReference": 0}
	if strings.HasPrefix(val, "instance of ") {
		t := strings.TrimPrefix(val, "instance of ")
		if i := strings.IndexAny(t, "( "); i > 0 {
			t = t[:i]
		}
		v["type"] = t
		v["variablesReference"] = j.ref(f, expr)
	}
	return v
}

// splitTop splits "a, b, "c, d"" at the commas outside quotes.
func splitTop(s string) []string {
	var out []string
	q := false
	start := 0
	for i := 0; i < len(s); i++ {
		switch s[i] {
		case '\\':
			if q {
				i++
			}
		case '"', '\'':
			q = !q
		case ',':
			if !q {
				out = append(out, strings.TrimSpace(s[start:i]))
				start = i + 1
			}
		}
	}
	if t := strings.TrimSpace(s[start:]); t != "" || len(out) > 0 {
		out = append(out, t)
	}
	return out
}

var jdbFieldRe = regexp.MustCompile(`^\s*([\w$]+): (.*)$`)

// children opens an object or array: "dump expr".
func (j *jdbAdapter) children(f int, expr string) ([]map[string]any, error) {
	if err := j.at(f); err != nil {
		return nil, err
	}
	ls, err := j.cmd("dump " + expr)
	if err != nil {
		return nil, err
	}
	if e := jdbError(ls); e != "" {
		return nil, errors.New(e)
	}
	var body []string
	in := false
	for _, l := range ls {
		t := strings.TrimSpace(l)
		if !in {
			if strings.HasSuffix(t, "= {") {
				in = true
			}
			continue
		}
		if t == "}" {
			break
		}
		body = append(body, l)
	}
	out := []map[string]any{}
	fields := false
	for _, l := range body {
		if jdbFieldRe.MatchString(l) {
			fields = true
			break
		}
	}
	if fields {
		for _, l := range body {
			if m := jdbFieldRe.FindStringSubmatch(l); m != nil {
				out = append(out, j.value(m[1], m[2], f, expr+"."+m[1]))
			}
		}
		return out, nil
	}
	for i, v := range splitTop(strings.Join(body, " ")) {
		if i >= 1000 {
			out = append(out, map[string]any{"name": "…", "value": i18n.T("（1000 個まで表示）"), "variablesReference": 0})
			break
		}
		out = append(out, j.value(fmt.Sprintf("[%d]", i), v, f, fmt.Sprintf("%s[%d]", expr, i)))
	}
	return out, nil
}

// locals lists a frame's arguments and local variables.
func (j *jdbAdapter) locals(f int) ([]map[string]any, error) {
	if err := j.at(f); err != nil {
		return nil, err
	}
	ls, err := j.cmd("locals")
	if err != nil {
		return nil, err
	}
	if e := jdbError(ls); e != "" {
		return nil, errors.New(e)
	}
	out := []map[string]any{}
	for _, l := range ls {
		name, val, ok := strings.Cut(l, " = ")
		name = strings.TrimSpace(name)
		if !ok || name == "" || strings.ContainsAny(name, " :") {
			continue
		}
		out = append(out, j.value(name, val, f, name))
	}
	return out, nil
}

var jdbFrameRe = regexp.MustCompile(`^\s*\[(\d+)\] (\S+) \((.*)\)$`)

// frames lists the call stack: "where".
func (j *jdbAdapter) frames() []map[string]any {
	ls, _ := j.cmd("where")
	out := []map[string]any{}
	for _, l := range ls {
		m := jdbFrameRe.FindStringSubmatch(l)
		if m == nil {
			continue
		}
		n, _ := strconv.Atoi(m[1])
		fr := map[string]any{"id": n, "name": m[2], "line": 0, "column": 1}
		if file, ln, ok := strings.Cut(m[3], ":"); ok {
			l, _ := strconv.Atoi(ln)
			fr["line"] = l
			if p := j.source(m[2], file); p != "" {
				fr["source"] = map[string]any{"path": p, "name": filepath.Base(p)}
			}
		}
		out = append(out, fr)
	}
	return out
}

// source finds the file of a frame's method ("pkg.Cls.method", "Cls.java").
func (j *jdbAdapter) source(method, file string) string {
	parts := strings.Split(method, ".")
	var cands []string
	if len(parts) > 2 {
		cands = append(cands, filepath.Join(append([]string{j.dir}, append(parts[:len(parts)-2], file)...)...))
	}
	cands = append(cands, filepath.Join(j.dir, file))
	for _, c := range cands {
		if st, err := os.Stat(c); err == nil && !st.IsDir() {
			return c
		}
	}
	return ""
}

// ---------------------------------------------------------------- DAP requests

func (j *jdbAdapter) request(m *Message) {
	var args map[string]any
	json.Unmarshal(m.Arguments, &args)
	ok := func(body any) {
		if body == nil {
			body = map[string]any{}
		}
		j.dap.respond(m, body)
	}
	j.queue <- func() {
		switch m.Command {
		case "initialize":
			ok(map[string]any{"supportsConfigurationDoneRequest": true, "supportsEvaluateForHovers": true})
		case "launch":
			prog, _ := args["program"].(string)
			cwd, _ := args["cwd"].(string)
			if err := j.launch(prog, cwd, argStrings(args["args"]), envPairs(args["env"])); err != nil {
				j.fail(m, err.Error())
				j.kill()
				return
			}
			ok(nil)
			j.event("initialized", map[string]any{})
		case "setBreakpoints":
			src, _ := args["source"].(map[string]any)
			path, _ := src["path"].(string)
			cls := javaClass(path)
			for _, b := range j.bps[path] {
				j.cmd("clear " + b)
				delete(j.specs, b)
				delete(j.hits, b)
			}
			j.bps[path] = nil
			res := []map[string]any{}
			if bs, isList := args["breakpoints"].([]any); isList {
				for _, b := range bs {
					bm, _ := b.(map[string]any)
					l, _ := bm["line"].(float64)
					at := fmt.Sprintf("%s:%d", cls, int(l))
					ls, err := j.cmd("stop at " + at)
					v := err == nil && jdbError(ls) == ""
					if v {
						j.bps[path] = append(j.bps[path], at)
						var sp core.BPSpec
						sp.Cond, _ = bm["condition"].(string)
						sp.Hit, _ = bm["hitCondition"].(string)
						sp.Log, _ = bm["logMessage"].(string)
						if !sp.Plain() {
							j.mu.Lock()
							j.specs[at] = sp
							j.mu.Unlock()
						}
					}
					res = append(res, map[string]any{"verified": v, "line": int(l)})
				}
			}
			ok(map[string]any{"breakpoints": res})
		case "configurationDone":
			if _, err := j.cmd("resume"); err != nil {
				j.fail(m, i18n.T("実行開始に失敗: ")+err.Error())
				return
			}
			ok(nil)
		case "threads":
			ok(map[string]any{"threads": []map[string]any{{"id": 1, "name": "main"}}})
		case "stackTrace":
			fs := j.frames()
			ok(map[string]any{"stackFrames": fs, "totalFrames": len(fs)})
		case "scopes":
			id, _ := args["frameId"].(float64)
			ok(map[string]any{"scopes": []map[string]any{{"name": i18n.T("ローカル"), "variablesReference": j.ref(int(id), ""), "expensive": false}}})
		case "variables":
			r, _ := args["variablesReference"].(float64)
			i := int(r) - 1
			if i < 0 || i >= len(j.refs) {
				ok(map[string]any{"variables": []map[string]any{}})
				return
			}
			rf := j.refs[i]
			var vs []map[string]any
			var err error
			if rf.expr == "" {
				vs, err = j.locals(rf.frame)
			} else {
				vs, err = j.children(rf.frame, rf.expr)
			}
			if err != nil {
				j.fail(m, err.Error())
				return
			}
			ok(map[string]any{"variables": vs})
		case "evaluate":
			expr, _ := args["expression"].(string)
			fr, _ := args["frameId"].(float64)
			f := max(int(fr), 1)
			if err := j.at(f); err != nil {
				j.fail(m, err.Error())
				return
			}
			ls, err := j.cmd("print " + expr)
			if err == nil {
				if e := jdbError(ls); e != "" {
					err = errors.New(e)
				}
			}
			if err != nil {
				j.fail(m, err.Error())
				return
			}
			res := strings.TrimSpace(strings.Join(ls, "\n"))
			if _, v, cut := strings.Cut(res, " = "); cut {
				res = v
			}
			v := j.value(expr, res, f, expr)
			ok(map[string]any{"result": res, "type": v["type"], "variablesReference": v["variablesReference"]})
		case "continue", "next", "stepIn", "stepOut":
			c := map[string]string{"continue": "cont", "next": "next", "stepIn": "step", "stepOut": "step up"}[m.Command]
			// stepping works on the top frame
			if m.Command != "continue" && j.frame != 1 {
				j.at(1)
			}
			ls, err := j.cmd(c)
			if err == nil {
				if e := jdbError(ls); e != "" {
					err = errors.New(e)
				}
			}
			if err != nil {
				j.fail(m, err.Error())
				return
			}
			ok(map[string]any{"allThreadsContinued": true})
			j.event("continued", map[string]any{"threadId": 1, "allThreadsContinued": true})
		case "pause":
			j.pause()
			ok(nil)
		case "disconnect", "terminate":
			j.mu.Lock()
			if j.stdin != nil {
				io.WriteString(j.stdin, "quit\n")
			}
			j.mu.Unlock()
			ok(nil)
			j.kill()
		default:
			ok(nil)
		}
	}
}

var jdbThreadRe = regexp.MustCompile(`\((?:java\.lang\.)?Thread\)(0x[0-9a-f]+|\d+)\s+main\s`)

// pause stops the program: jdb suspends every thread, but needs to be told
// which one to look at.
func (j *jdbAdapter) pause() {
	j.cmd("suspend")
	ls, _ := j.cmd("threads")
	for _, l := range ls {
		if m := jdbThreadRe.FindStringSubmatch(l); m != nil {
			j.cmd("thread " + m[1])
			break
		}
	}
	j.mu.Lock()
	j.frame = 1
	j.refs = nil
	j.mu.Unlock()
	j.event("stopped", map[string]any{"reason": "pause", "threadId": 1, "allThreadsStopped": true})
}

// ---------------------------------------------------------------- starting

func (j *jdbAdapter) launch(file, cwd string, progArgs, env []string) error {
	javac, java, jdb := javaTool("javac"), javaTool("java"), javaTool("jdb")
	if javac == "" || jdb == "" {
		return errors.New(i18n.T("JDK（javac, jdb）が見つかりません。JDK を入れて PATH か JAVA_HOME を設定してください"))
	}
	// java from the same JDK as javac, so the class files fit it
	if p := filepath.Join(filepath.Dir(javac), "java"+filepath.Ext(javac)); fileExists(p) {
		java = p
	}
	if java == "" {
		return errors.New(i18n.T("java が見つかりません"))
	}
	j.file = file
	j.dir = core.JavaSourceRoot(file) // where the packages start: the other classes are found from here
	tmp, err := os.MkdirTemp("", "radgin-jdb")
	if err != nil {
		return err
	}
	j.tmp = tmp

	c := exec.Command(javac, "-J-Dfile.encoding=UTF-8", "-J-Duser.language=en", "-g", "-encoding", "UTF-8",
		"-Xprefer:source", "-d", tmp, "-sourcepath", j.dir, file)
	c.Dir = j.dir
	core.HideWindow(c)
	if out, err := c.CombinedOutput(); err != nil {
		msg := strings.TrimSpace(strings.ReplaceAll(string(out), "\r\n", "\n"))
		if msg == "" {
			msg = err.Error()
		}
		return errors.New(i18n.T("コンパイルエラー:\n") + msg)
	}

	if cwd == "" {
		cwd = filepath.Dir(file)
	}
	j.java = exec.Command(java, append([]string{"-Dfile.encoding=UTF-8", "-Dstdout.encoding=UTF-8", "-Dstderr.encoding=UTF-8",
		"-agentlib:jdwp=transport=dt_socket,server=y,suspend=y,address=127.0.0.1:0",
		"-cp", tmp, javaClass(file)}, progArgs...)...)
	j.java.Dir = cwd
	if len(env) > 0 {
		j.java.Env = append(os.Environ(), env...)
	}
	core.HideWindow(j.java)
	po, err := j.java.StdoutPipe()
	if err != nil {
		return err
	}
	pe, err := j.java.StderrPipe()
	if err != nil {
		return err
	}
	if err := j.java.Start(); err != nil {
		return i18n.Errorf("java を起動できません: %v", err)
	}
	port := make(chan string, 2)
	go j.output(po, "stdout", port)
	go j.output(pe, "stderr", port)
	go func() {
		err := j.java.Wait()
		code := 0
		var ee *exec.ExitError
		if errors.As(err, &ee) {
			code = ee.ExitCode()
		}
		time.Sleep(100 * time.Millisecond) // let the last output go first
		j.exited.Do(func() {
			j.event("exited", map[string]any{"exitCode": code})
			j.event("terminated", map[string]any{})
		})
		j.kill()
	}()
	var p string
	select {
	case p = <-port:
	case <-j.done:
		return errors.New(i18n.T("プログラムが起動直後に終了しました"))
	case <-time.After(20 * time.Second):
		return errors.New(i18n.T("プログラムの起動を待てませんでした"))
	}

	// JDK 19+ writes to a pipe in the console code page unless stdout.encoding
	// is set too; file.encoding alone only covers JDK 18 and older.
	j.jdb = exec.Command(jdb, "-J-Dfile.encoding=UTF-8", "-J-Dstdout.encoding=UTF-8", "-J-Dstderr.encoding=UTF-8",
		"-J-Dstdin.encoding=UTF-8", "-J-Duser.language=en", "-J-Duser.country=US",
		"-connect", "com.sun.jdi.SocketAttach:hostname=127.0.0.1,port="+p, "-sourcepath", j.dir)
	j.jdb.Dir = cwd
	core.HideWindow(j.jdb)
	in, err := j.jdb.StdinPipe()
	if err != nil {
		return err
	}
	out, err := j.jdb.StdoutPipe()
	if err != nil {
		return err
	}
	j.jdb.Stderr = j.jdb.Stdout
	if err := j.jdb.Start(); err != nil {
		return i18n.Errorf("jdb を起動できません: %v", err)
	}
	j.mu.Lock()
	j.stdin = in
	j.mu.Unlock()
	go j.reader(out)
	select {
	case <-j.ready:
		return nil
	case <-j.done:
		return errors.New(i18n.T("jdb が起動直後に終了しました"))
	case <-time.After(30 * time.Second):
		return errors.New(i18n.T("jdb が応答しません"))
	}
}

func fileExists(p string) bool {
	st, err := os.Stat(p)
	return err == nil && !st.IsDir()
}

const jdwpListen = "Listening for transport dt_socket at address: "

// output passes the program's output on; the JDWP agent's first line gives
// the port jdb attaches to.
func (j *jdbAdapter) output(r io.Reader, cat string, port chan<- string) {
	buf := make([]byte, 32<<10)
	var head string // before the port line is found
	found := false
	for {
		n, err := r.Read(buf)
		s := string(buf[:n])
		if !found && n > 0 {
			head += s
			s = ""
			if i := strings.Index(head, jdwpListen); i >= 0 {
				if k := strings.IndexByte(head[i:], '\n'); k >= 0 {
					port <- strings.TrimSpace(head[i+len(jdwpListen) : i+k])
					s = head[:i] + head[i+k+1:]
					found = true
				}
			} else if len(head) > 4096 || strings.Count(head, "\n") > 3 {
				s, head = head, ""
				found = true // not the agent's stream
			}
		}
		if s != "" {
			j.event("output", map[string]any{"category": cat, "output": strings.ReplaceAll(s, "\r\n", "\n")})
		}
		if err != nil {
			if !found && head != "" {
				j.event("output", map[string]any{"category": cat, "output": head})
			}
			return
		}
	}
}

func (j *jdbAdapter) kill() {
	j.ended.Do(func() {
		close(j.done)
		j.mu.Lock()
		if j.stdin != nil {
			j.stdin.Close()
		}
		j.mu.Unlock()
		for _, c := range []*exec.Cmd{j.jdb, j.java} {
			if c != nil && c.Process != nil {
				core.KillTree(c.Process.Pid)
			}
		}
		if j.tmp != "" {
			go func(d string) {
				time.Sleep(500 * time.Millisecond) // the JVM lets go of its files
				os.RemoveAll(d)
			}(j.tmp)
		}
		j.exited.Do(func() { j.event("terminated", map[string]any{}) })
		j.dap.close()
	})
}

// ---------------------------------------------------------------- conditions, hit counts and log messages
//
// jdb's "stop at" takes none of these, so the adapter does them: when jdb
// stops at such a breakpoint the adapter looks (in the background, as the
// reader must go on), and either reports the stop or resumes without anyone
// noticing. The condition is evaluated before the hit is counted, as in gdb.

var jdbHitRe = regexp.MustCompile(`,\s*([\w$.]+)\.[\w$<>]+\(.*?\),\s*line=(\d+)`)

// specOfHit finds the breakpoint a "Breakpoint hit:" line is about. j.mu is held.
func (j *jdbAdapter) specOfHit(hit string) (string, core.BPSpec, bool) {
	m := jdbHitRe.FindStringSubmatch(hit)
	if m == nil {
		return "", core.BPSpec{}, false
	}
	cls, line := m[1], m[2]
	for key, sp := range j.specs {
		c, l, _ := strings.Cut(key, ":")
		if l == line && (c == cls || strings.HasPrefix(cls, c+"$")) {
			return key, sp, true
		}
	}
	return "", core.BPSpec{}, false
}

// evalValue is the value jdb prints for an expression ("" and an error when
// it cannot).
func (j *jdbAdapter) evalValue(expr string) (string, error) {
	ls, err := j.cmd("print " + expr)
	if err == nil {
		if e := jdbError(ls); e != "" {
			err = errors.New(e)
		}
	}
	if err != nil {
		return "", err
	}
	res := strings.TrimSpace(strings.Join(ls, "\n"))
	if i := strings.LastIndex(res, " = "); i >= 0 {
		res = res[i+3:]
	}
	return res, nil
}

// conditional decides, at a stop on a breakpoint with extras, whether it is a
// stop for the user. It runs outside the reader.
func (j *jdbAdapter) conditional(key string, sp core.BPSpec) {
	stop := func() {
		j.event("stopped", map[string]any{"reason": "breakpoint", "threadId": 1, "allThreadsStopped": true})
	}
	resume := func() {
		if _, err := j.cmd("cont"); err != nil {
			stop()
		}
	}
	if c := strings.TrimSpace(sp.Cond); c != "" {
		v, err := j.evalValue(c)
		if err != nil { // an expression that cannot be evaluated is worth a look
			j.event("output", map[string]any{"category": "console", "output": i18n.Tf("条件「%s」を評価できません: %v", c, err) + "\n"})
			stop()
			return
		}
		if v != "true" && v != "1" {
			resume()
			return
		}
	}
	j.mu.Lock()
	j.hits[key]++
	n := j.hits[key]
	j.mu.Unlock()
	if skip, ok := sp.HitSkip(); ok && n <= skip {
		resume()
		return
	}
	if msg := strings.TrimSpace(sp.Log); msg != "" {
		text := core.RenderLog(msg, func(expr string) string {
			v, err := j.evalValue(expr)
			if err != nil {
				return "<" + err.Error() + ">"
			}
			return v
		})
		j.event("output", map[string]any{"category": "console", "output": text + "\n"})
		resume()
		return
	}
	stop()
}
