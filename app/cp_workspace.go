package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"gioui.org/layout"

	"radgin/core"
	"radgin/editor"
)

// ---------------------------------------------------------------- per-problem workspaces
//
// Every problem keeps its own code, tests and stress-test programs in
// <config>/problems/<task id>.json. Code written with no problem loaded lives
// in the "_untitled" slot. Switching problems saves the current slot and loads
// the next one.

const untitledKey = "_untitled"

type Workspace struct {
	Problem     *Problem              `json:"problem"`
	Code        string                `json:"code"`
	Path        string                `json:"path"`
	Dirty       bool                  `json:"dirty"`
	Tests       []core.TestCase       `json:"tests"`
	BPs         []int                 `json:"bps"`
	BPInfos     map[int]editor.BPInfo `json:"bpInfos,omitempty"`
	CustomInput string                `json:"customInput"`
	StressGen   string                `json:"stressGen"`
	StressBrute string                `json:"stressBrute"`
	AC          bool                  `json:"ac,omitempty"` // the last full test run passed every case
}

var unsafeKey = regexp.MustCompile(`[^A-Za-z0-9_.-]`)

// taskKey is the task id at the end of a task URL ("abc400_c").
func taskKey(url string) string {
	url = strings.TrimRight(url, "/")
	if i := strings.IndexAny(url, "?#"); i >= 0 {
		url = url[:i]
	}
	k := unsafeKey.ReplaceAllString(url[strings.LastIndex(url, "/")+1:], "_")
	if k == "" || k == untitledKey {
		return "task" + k
	}
	return k
}

func problemKey(p *Problem) string {
	if p == nil {
		return untitledKey
	}
	return taskKey(p.URL)
}

// contestOf returns the contest id in a task URL.
func contestOf(url string) string {
	const pre = "/contests/"
	i := strings.Index(url, pre)
	if i < 0 {
		return ""
	}
	rest := url[i+len(pre):]
	if j := strings.Index(rest, "/"); j >= 0 {
		rest = rest[:j]
	}
	return rest
}

func wsDir() string {
	d := filepath.Join(core.ConfigDir(), "problems")
	os.MkdirAll(d, 0o755)
	return d
}

func wsPath(key string) string { return filepath.Join(wsDir(), key+".json") }

func loadWS(key string) (*Workspace, bool) {
	b, err := os.ReadFile(wsPath(key))
	if err != nil {
		return nil, false
	}
	w := &Workspace{}
	if json.Unmarshal(b, w) != nil {
		return nil, false
	}
	return w, true
}

func saveWS(key string, w *Workspace) {
	b, err := json.Marshal(w)
	if err != nil {
		return
	}
	p := wsPath(key)
	if os.WriteFile(p+".tmp", b, 0o644) == nil {
		os.Rename(p+".tmp", p)
	}
}

func hasWS(key string) bool {
	_, err := os.Stat(wsPath(key))
	return err == nil
}

// mergeSamples puts the fetched samples first and keeps the tests the user
// added (any saved case whose input is not one of the samples).
func mergeSamples(samples, saved []core.TestCase) []core.TestCase {
	out := append([]core.TestCase{}, samples...)
	seen := map[string]bool{}
	for _, s := range samples {
		seen[fields(s.Input)] = true
	}
	for _, t := range saved {
		if !seen[fields(t.Input)] {
			seen[fields(t.Input)] = true
			out = append(out, t)
		}
	}
	return out
}

// captureWS snapshots the editor state as the current problem's workspace.
func (u *UI) captureWS() *Workspace {
	u.syncTests()
	return &Workspace{
		Problem:     u.S.Problem,
		Code:        u.ed.Text(),
		Path:        u.S.Path,
		Dirty:       u.S.Dirty,
		Tests:       append([]core.TestCase{}, u.S.Tests...),
		BPs:         u.ed.Breakpoints(),
		BPInfos:     u.ed.BreakpointInfos(),
		CustomInput: u.runIn.Text(),
		StressGen:   u.st.gen.Text(),
		StressBrute: u.st.brute.Text(),
		AC:          u.acDone,
	}
}

func (u *UI) saveCurrentWS() { saveWS(problemKey(u.S.Problem), u.captureWS()) }

// applyWS loads w into the editor and side panels.
func (u *UI) applyWS(w *Workspace) {
	code := w.Code
	if code == "" {
		code = u.cfg.Template
	}
	u.ed.SetText(code)
	u.ed.SetBreakpoints(w.BPs)
	u.ed.SetBreakpointInfos(w.BPInfos)
	u.ed.SetDiagnostics(nil)
	u.S.Problem, u.S.Path, u.S.Dirty = w.Problem, w.Path, w.Dirty
	u.S.Tests = w.Tests
	u.acDone = w.AC
	u.rebuildCards()
	u.runIn.SetText(w.CustomInput)
	u.runRes = nil
	u.runOut.SetText("")
	u.runErr.SetText("")
	gen, brute := w.StressGen, w.StressBrute
	if gen == "" {
		gen = genTemplate
	}
	if brute == "" {
		brute = bruteTemplate
	}
	u.st.gen.SetText(gen)
	u.st.brute.SetText(brute)
	u.st.res = nil
	u.probList.Position = layout.Position{}
	if p := w.Problem; p != nil && p.TimeLimitMs > 0 && p.TimeLimitMs != u.cfg.TimeLimitMs {
		u.cfg.TimeLimitMs = p.TimeLimitMs
		u.eng.SaveSettings(u.cfg)
	}
	u.stateDirty = true
	u.ed.Focus()
}

// canSwitch refuses to swap code under a running debug session or stress test.
func (u *UI) canSwitch() bool {
	if u.dbg.active || u.st.running {
		u.status(tr("デバッグ／ストレステスト中は問題を切り替えられません"), msgBad)
		return false
	}
	return true
}

// switchProblem saves the current workspace and opens the one for p.
// samples (from a fresh fetch) replace the saved samples; nil keeps the saved
// tests as they are.
func (u *UI) switchProblem(p *Problem, samples []core.TestCase) {
	u.saveCurrentWS()
	key := problemKey(p)
	w, ok := loadWS(key)
	if !ok {
		w = &Workspace{}
	}
	if p != nil {
		w.Problem = p
	}
	if samples != nil {
		w.Tests = mergeSamples(samples, w.Tests)
	}
	u.applyWS(w)
	saveWS(key, w)
	u.refreshSaved()
}

// openSavedTask switches to a task without the network when its statement
// is already saved; it reports whether it did.
func (u *UI) openSavedTask(url string) bool {
	w, ok := loadWS(taskKey(url))
	if !ok || w.Problem == nil || len(w.Problem.Statement) == 0 {
		return false
	}
	if !u.canSwitch() {
		return true
	}
	u.switchProblem(w.Problem, nil)
	u.tab = tabProblem
	u.status(trf("%s を開きました（保存済み）", w.Problem.Title), msgNormal)
	return true
}

// refreshSaved recomputes which listed tasks have saved code and which
// passed all their tests.
func (u *UI) refreshSaved() {
	u.savedTasks = map[string]taskMark{}
	cur := ""
	if u.S.Problem != nil {
		cur = taskKey(u.S.Problem.URL)
	}
	for _, t := range u.tasks {
		k := taskKey(t.URL)
		switch {
		case k == cur && u.acDone:
			u.savedTasks[t.URL] = markAC
		case k == cur:
			u.savedTasks[t.URL] = markCode
		default:
			if w, ok := loadWS(k); ok {
				u.savedTasks[t.URL] = markCode
				if w.AC {
					u.savedTasks[t.URL] = markAC
				}
			}
		}
	}
}

type taskMark int

const (
	markNone taskMark = iota
	markCode
	markAC
)
