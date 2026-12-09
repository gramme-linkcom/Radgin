package core

import (
	"encoding/json"
	"io"
	"math"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

// ---------------------------------------------------------------- AtCoder Problems difficulty, and a record of weak problems

const modelsURL = "https://kenkoooo.com/atcoder/resources/problem-models.json"

var diffMu sync.Mutex

// Difficulty is the estimated difficulty of an AtCoder task (from AtCoder
// Problems), read from a copy kept for a week; ok is false when it is not
// known. It may download, so call it off the UI goroutine.
func Difficulty(taskID string) (int, bool) {
	diffMu.Lock()
	defer diffMu.Unlock()
	path := filepath.Join(ConfigDir(), "problem-models.json")
	if st, err := os.Stat(path); err != nil || time.Since(st.ModTime()) > 7*24*time.Hour {
		req, _ := http.NewRequest("GET", modelsURL, nil)
		req.Header.Set("User-Agent", "radgin/0.1 (competitive programming editor)")
		c := &http.Client{Timeout: 30 * time.Second}
		if res, err := c.Do(req); err == nil {
			b, _ := io.ReadAll(io.LimitReader(res.Body, 64<<20))
			res.Body.Close()
			if res.StatusCode == 200 && len(b) > 0 {
				os.WriteFile(path, b, 0o644)
			}
		}
	}
	f, err := os.Open(path)
	if err != nil {
		return 0, false
	}
	defer f.Close()
	// read only the one entry: the file is a big object of objects
	dec := json.NewDecoder(f)
	if t, err := dec.Token(); err != nil || t != json.Delim('{') {
		return 0, false
	}
	for dec.More() {
		t, err := dec.Token()
		if err != nil {
			return 0, false
		}
		if k, _ := t.(string); k == taskID {
			var m struct {
				Difficulty *float64 `json:"difficulty"`
			}
			if dec.Decode(&m) != nil || m.Difficulty == nil {
				return 0, false
			}
			return ClipDifficulty(*m.Difficulty), true
		}
		var skip json.RawMessage
		if dec.Decode(&skip) != nil {
			return 0, false
		}
	}
	return 0, false
}

// ClipDifficulty maps low raw ratings as AtCoder Problems shows them.
func ClipDifficulty(d float64) int {
	if d >= 400 {
		return int(math.Round(d))
	}
	return int(math.Round(400 / math.Exp(1-d/400)))
}

// ColorOf is the rating colour's name for a difficulty.
func ColorOf(d int) string {
	names := []string{"灰", "茶", "緑", "水", "青", "黄", "橙", "赤"}
	return names[min(max(d/400, 0), len(names)-1)]
}

// TaskID is the last part of a task URL (abc300_a).
func TaskID(url string) string {
	url = strings.TrimRight(url, "/")
	return url[strings.LastIndex(url, "/")+1:]
}

// Weak is a problem kept to solve again.
type Weak struct {
	Title string    `json:"title"`
	URL   string    `json:"url"`
	Note  string    `json:"note,omitempty"`
	Diff  int       `json:"diff,omitempty"`
	At    time.Time `json:"at"`
}

func weakPath() string { return filepath.Join(ConfigDir(), "weak.json") }

// LoadWeak reads the record of weak problems, newest first.
func LoadWeak() []Weak {
	var w []Weak
	if b, err := os.ReadFile(weakPath()); err == nil {
		json.Unmarshal(b, &w)
	}
	return w
}

// ToggleWeak adds the problem to the record, or takes it out; it reports
// whether it is in the record now.
func ToggleWeak(w Weak) bool {
	all := LoadWeak()
	for i, x := range all {
		if x.URL == w.URL {
			all = append(all[:i], all[i+1:]...)
			saveWeak(all)
			return false
		}
	}
	saveWeak(append([]Weak{w}, all...))
	return true
}

// IsWeak reports whether the problem is in the record.
func IsWeak(url string) bool {
	for _, x := range LoadWeak() {
		if x.URL == url {
			return true
		}
	}
	return false
}

func saveWeak(w []Weak) {
	b, _ := json.MarshalIndent(w, "", "  ")
	os.WriteFile(weakPath(), b, 0o644)
}
