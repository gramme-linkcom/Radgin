package dap

import (
	"bufio"
	"bytes"
	"encoding/csv"
	"errors"
	"net"
	"os/exec"
	"radgin/i18n"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"time"

	"radgin/core"
)

// ---------------------------------------------------------------- attaching to a running process
//
// C and C++ are attached with gdb (-target-attach), Go with Delve ("attach",
// mode "local"). Stopping the session lets the program go on: gdb detaches
// and dlv is told not to terminate it. Python (debugpy) is not offered: it
// needs debugpy inside the target, and nothing here could check it.

// Proc is a running process.
type Proc struct {
	PID  int
	Name string
}

// AttachKinds are the languages one can attach to, with what they are.
var AttachKinds = []struct{ Lang, Label string }{
	{"cpp", "C / C++（gdb）"},
	{"go", "Go（Delve）"},
}

// Processes lists the running processes, by name.
func Processes() ([]Proc, error) {
	var out []byte
	var err error
	if runtime.GOOS == "windows" {
		c := exec.Command("tasklist", "/FO", "CSV", "/NH")
		core.HideWindow(c)
		out, err = c.Output()
		if err != nil {
			return nil, err
		}
		return parseTasklist(out), nil
	}
	out, err = exec.Command("ps", "-eo", "pid=,comm=").Output()
	if err != nil {
		return nil, err
	}
	return parsePs(out), nil
}

// parseTasklist reads `tasklist /FO CSV /NH`: "Image Name","PID",...
func parseTasklist(b []byte) []Proc {
	r := csv.NewReader(bytes.NewReader(b))
	r.FieldsPerRecord = -1
	var ps []Proc
	for {
		rec, err := r.Read()
		if err != nil {
			break
		}
		if len(rec) < 2 {
			continue
		}
		if pid, err := strconv.Atoi(strings.TrimSpace(rec[1])); err == nil && pid > 4 {
			ps = append(ps, Proc{pid, rec[0]})
		}
	}
	return sortProcs(ps)
}

func parsePs(b []byte) []Proc {
	var ps []Proc
	sc := bufio.NewScanner(bytes.NewReader(b))
	for sc.Scan() {
		f := strings.Fields(sc.Text())
		if len(f) < 2 {
			continue
		}
		if pid, err := strconv.Atoi(f[0]); err == nil {
			ps = append(ps, Proc{pid, strings.Join(f[1:], " ")})
		}
	}
	return sortProcs(ps)
}

func sortProcs(ps []Proc) []Proc {
	sort.SliceStable(ps, func(i, j int) bool {
		a, b := strings.ToLower(ps[i].Name), strings.ToLower(ps[j].Name)
		if a != b {
			return a < b
		}
		return ps[i].PID < ps[j].PID
	})
	return ps
}

// StartAttach joins the running process pid with the debugger of lang
// ("cpp" or "go") and walks it through the start-up. The breakpoints are the
// same as for a launch; the program goes on once they are set.
func StartAttach(pid int, lang string, bps map[string][]int, opt Options, setup func(*Session)) (*Session, error) {
	s := &Session{Lang: lang, started: make(chan error, 1), info: opt.BP, funcs: opt.Funcs, exc: opt.Exceptions, attached: true}
	if setup != nil {
		setup(s)
	}
	switch lang {
	case "cpp":
		return s.run(newGDBAdapter(), "attach", map[string]any{"processId": pid}, bps)
	case "go":
		c := exec.Command("dlv", "dap", "--listen=127.0.0.1:0")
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
		return s.run(conn, "attach", map[string]any{"mode": "local", "processId": pid}, bps)
	}
	return nil, i18n.Errorf("%s のプロセスへのアタッチには対応していません（C/C++ と Go のみ）", lang)
}
