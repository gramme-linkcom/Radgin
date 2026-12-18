package main

import (
	"encoding/json"
	"os"
	"path/filepath"

	"radgin/core"
	"radgin/editor"
)

type Problem struct {
	Title string `json:"title"`
	URL   string `json:"url"`

	TimeLimitMs int          `json:"timeLimitMs,omitempty"`
	MemoryMB    int          `json:"memoryMB,omitempty"`
	Statement   []core.Block `json:"statement,omitempty"`
}

// State is what survives restarts (the old localStorage).
type State struct {
	Code            *string               `json:"code"`
	Path            string                `json:"path"`
	Dirty           bool                  `json:"dirty"`
	Tests           []core.TestCase       `json:"tests"`
	CustomInput     string                `json:"customInput"`
	Watches         []string              `json:"watches"`
	BPs             []int                 `json:"bps"`
	BPInfos         map[int]editor.BPInfo `json:"bpInfos,omitempty"` // what those breakpoints carry (by line)
	Problem         *Problem              `json:"problem"`
	SideWidth       int                   `json:"sideWidth"`
	DebugInput      int                   `json:"debugInput"` // -1 custom, else test index
	FetchText       string                `json:"fetchText"`
	StressGen       string                `json:"stressGen"`
	StressBrute     string                `json:"stressBrute"`
	StressCount     int                   `json:"stressCount"`
	Mode            int                   `json:"mode,omitempty"` // modeCP / modeGen
	Gen             *GenSave              `json:"gen,omitempty"`
	PyEnv           string                `json:"pyEnv,omitempty"`           // the Python chosen last (run, debug)
	Launch          string                `json:"launch,omitempty"`          // the launch.json configuration F5 uses
	FuncBPs         []string              `json:"funcBPs,omitempty"`         // breakpoints on functions, by name
	Centered        bool                  `json:"centered,omitempty"`        // the code in a column in the middle
	StopOnException bool                  `json:"stopOnException,omitempty"` // stop when an exception is thrown
	NbKernels       map[string]string     `json:"nbKernels,omitempty"`       // notebook path -> kernel choice key
	Remotes         []string              `json:"remotes,omitempty"`         // Jupyter servers used (URLs with their tokens)
	PyPaths         []string              `json:"pyPaths,omitempty"`         // Python interpreters added by hand
	SplitVert       bool                  `json:"splitVert,omitempty"`       // the split editor is top and bottom
	SplitRatio      float32               `json:"splitRatio,omitempty"`      // where its divider is (0: the middle)
	SSHHosts        []string              `json:"sshHosts,omitempty"`        // hosts connected to by SSH, newest first
	Folders         map[string]*FolderMem `json:"folders,omitempty"`         // the files open in each folder worked in (gen_folder_mem.go)
	Solution        string                `json:"solution,omitempty"`        // the .sln/.slnx opened last (gen_solution.go)
	Startup         map[string]string     `json:"startup,omitempty"`         // solution (lower case) -> the project Ctrl+F5 runs
}

func statePath() string { return filepath.Join(core.ConfigDir(), "state.json") }

func loadState() *State {
	s := &State{SideWidth: 520, DebugInput: 0}
	if b, err := os.ReadFile(statePath()); err == nil {
		json.Unmarshal(b, s)
	}
	if s.SideWidth < 280 {
		s.SideWidth = 520
	}
	return s
}

func (s *State) save() {
	b, err := json.MarshalIndent(s, "", " ")
	if err != nil {
		return
	}
	tmp := statePath() + ".tmp"
	if os.WriteFile(tmp, b, 0o644) == nil {
		os.Rename(tmp, statePath())
	}
}
