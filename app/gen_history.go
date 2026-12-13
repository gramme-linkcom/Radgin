package main

import (
	"bytes"
	"crypto/sha1"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"gioui.org/layout"
)

// ---------------------------------------------------------------- local history
//
// Every save keeps the file's text in a cache folder (the last 40 saves of a
// file, none older than 60 days, none over 1 MB), so an older state can be
// compared and brought back, as VS Code's Timeline does. The first save of a
// file also keeps what was on disk before it.

const (
	maxHistVersions = 40
	maxHistBytes    = 1 << 20
	maxHistAge      = 60 * 24 * time.Hour
)

func cacheRoot() string {
	d, err := os.UserCacheDir()
	if err != nil {
		d = os.TempDir()
	}
	return filepath.Join(d, "radgin")
}

func historyDirOf(path string) string {
	h := sha1.Sum([]byte(strings.ToLower(filepath.Clean(path))))
	return filepath.Join(cacheRoot(), "history", hex.EncodeToString(h[:8]))
}

type histVersion struct {
	at   time.Time
	file string
	size int64
}

// historyList lists the saved versions of a file, the newest first.
func historyList(path string) []histVersion {
	ents, err := os.ReadDir(historyDirOf(path))
	if err != nil {
		return nil
	}
	var out []histVersion
	for _, e := range ents {
		ms, err := strconv.ParseInt(strings.TrimSuffix(e.Name(), ".txt"), 10, 64)
		if err != nil || e.IsDir() {
			continue
		}
		info, err := e.Info()
		if err != nil {
			continue
		}
		out = append(out, histVersion{time.UnixMilli(ms), filepath.Join(historyDirOf(path), e.Name()), info.Size()})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].at.After(out[j].at) })
	return out
}

var histPrune sync.Once

// historyKeep stores the text of the file now on disk as a version, unless
// the newest version is the same (or, with gap, newer than that: an auto save
// would otherwise fill the list). Files that are large or not UTF-8 are not kept.
func historyKeep(path string, gap time.Duration) {
	info, err := os.Stat(path)
	if err != nil || info.IsDir() || info.Size() > maxHistBytes {
		return
	}
	b, err := os.ReadFile(path)
	if err != nil || !utf8.Valid(b) {
		return
	}
	histPrune.Do(pruneHistory)
	vs := historyList(path)
	if len(vs) > 0 && gap > 0 && time.Since(vs[0].at) < gap {
		return
	}
	if len(vs) > 0 {
		if last, err := os.ReadFile(vs[0].file); err == nil && bytes.Equal(last, b) {
			return
		}
	}
	dir := historyDirOf(path)
	if os.MkdirAll(dir, 0o755) != nil {
		return
	}
	at := time.Now()
	if len(vs) > 0 && !at.After(vs[0].at) {
		at = vs[0].at.Add(time.Millisecond)
	}
	if os.WriteFile(filepath.Join(dir, strconv.FormatInt(at.UnixMilli(), 10)+".txt"), b, 0o644) != nil {
		return
	}
	for i := maxHistVersions - 1; i < len(vs); i++ { // one is new: keep 39 of the old
		os.Remove(vs[i].file)
	}
}

// pruneHistory removes versions older than maxHistAge, and folders left empty.
func pruneHistory() {
	root := filepath.Join(cacheRoot(), "history")
	dirs, _ := os.ReadDir(root)
	for _, d := range dirs {
		sub := filepath.Join(root, d.Name())
		ents, _ := os.ReadDir(sub)
		left := 0
		for _, e := range ents {
			if info, err := e.Info(); err == nil && time.Since(info.ModTime()) > maxHistAge {
				os.Remove(filepath.Join(sub, e.Name()))
			} else {
				left++
			}
		}
		if left == 0 {
			os.Remove(sub)
		}
	}
}

// showHistory lists the saved versions of the shown file.
func (u *UI) showHistory() {
	t := u.textTab()
	if t == nil || t.path == "" {
		u.status("保存したファイルを開いてください（履歴は保存のたびに残ります）", msgNormal)
		return
	}
	vs := historyList(t.path)
	if len(vs) == 0 {
		u.status("このファイルの履歴はまだありません（保存すると残ります）", msgNormal)
		return
	}
	var items []palItem
	for _, v := range vs {
		v := v
		items = append(items, palItem{label: v.at.Format("2006-01-02 15:04:05"), detail: ago(v.at) + "  " + sizeText(v.size), run: func(layout.Context) {
			u.historyActions(t, v)
		}})
	}
	u.pickFrom("ローカル履歴: "+filepath.Base(t.path)+"（"+strconv.Itoa(len(vs))+" 件）", items)
}

func (u *UI) historyActions(t *genTab, v histVersion) {
	old, err := os.ReadFile(v.file)
	if err != nil {
		u.status(err.Error(), msgBad)
		return
	}
	text := strings.ReplaceAll(string(old), "\r\n", "\n")
	when := v.at.Format("15:04:05")
	u.pickFrom(t.name()+" の "+v.at.Format("2006-01-02 15:04:05")+" の版", []palItem{
		{label: "現在との差分を見る", run: func(layout.Context) {
			u.openDiff(text, strings.ReplaceAll(t.ed.Buf.String(), "\r\n", "\n"), "履歴 "+when, t.path)
		}},
		{label: "この版に戻す（Ctrl+Z で取り消せます）", run: func(layout.Context) {
			t.ed.ReplaceText(strings.ReplaceAll(string(old), "\r\n", "\n"))
			u.status(when+" の版に戻しました（保存はまだです）", msgGood)
		}},
	})
}

// ago says how long ago in a few words.
func ago(at time.Time) string {
	d := time.Since(at)
	switch {
	case d < time.Minute:
		return "たった今"
	case d < time.Hour:
		return strconv.Itoa(int(d.Minutes())) + " 分前"
	case d < 24*time.Hour:
		return strconv.Itoa(int(d.Hours())) + " 時間前"
	}
	return strconv.Itoa(int(d.Hours()/24)) + " 日前"
}

func sizeText(n int64) string {
	if n < 1024 {
		return strconv.FormatInt(n, 10) + " B"
	}
	return fmt.Sprintf("%.1f KB", float64(n)/1024)
}

// ---------------------------------------------------------------- undoing the last change to many files
//
// Replacing in all files writes to files that are not open; Ctrl+Z cannot
// reach those. Before such a change the old text of each file is saved to
// the cache folder, and 編集 > 最後の一括置換を元に戻す puts it back (only
// into a file that still has what the replace wrote).

type undoEntry struct {
	Path   string `json:"path"`
	Backup string `json:"backup"`
	After  string `json:"after"` // hash of the text the replace wrote
}

type undoOp struct {
	Label string      `json:"label"`
	At    time.Time   `json:"at"`
	Files []undoEntry `json:"files"`
}

func undoDir() string { return filepath.Join(cacheRoot(), "undo") }

func hashText(s string) string {
	h := sha1.Sum([]byte(s))
	return hex.EncodeToString(h[:])
}

// newUndoOp starts a record (the folder is emptied of an older one).
func newUndoOp(label string) *undoOp {
	os.RemoveAll(undoDir())
	os.MkdirAll(undoDir(), 0o755)
	return &undoOp{Label: label, At: time.Now()}
}

// add saves old as the backup of path, and remembers what replaced it.
func (o *undoOp) add(path, old, now string) bool {
	name := strconv.Itoa(len(o.Files)) + ".bak"
	if os.WriteFile(filepath.Join(undoDir(), name), []byte(old), 0o644) != nil {
		return false
	}
	o.Files = append(o.Files, undoEntry{path, name, hashText(now)})
	return true
}

func (o *undoOp) commit() {
	if len(o.Files) == 0 {
		os.RemoveAll(undoDir())
		return
	}
	if b, err := json.Marshal(o); err == nil {
		os.WriteFile(filepath.Join(undoDir(), "op.json"), b, 0o644)
	}
}

func loadUndoOp() *undoOp {
	b, err := os.ReadFile(filepath.Join(undoDir(), "op.json"))
	if err != nil {
		return nil
	}
	var o undoOp
	if json.Unmarshal(b, &o) != nil || len(o.Files) == 0 {
		return nil
	}
	return &o
}

// undoBatch puts back the files the last replace changed.
func (u *UI) undoBatch() {
	o := loadUndoOp()
	if o == nil {
		u.status("元に戻せる一括置換はありません", msgNormal)
		return
	}
	back, skipped := 0, 0
	for _, f := range o.Files {
		old, err := os.ReadFile(filepath.Join(undoDir(), f.Backup))
		if err != nil {
			skipped++
			continue
		}
		if t := u.tabOfPath(f.Path); t != nil {
			if hashText(t.ed.Buf.String()) != f.After {
				skipped++ // edited since
				continue
			}
			t.ed.ReplaceText(string(old))
			back++
			continue
		}
		cur, err := os.ReadFile(f.Path)
		if err != nil || hashText(string(cur)) != f.After {
			skipped++
			continue
		}
		if os.WriteFile(f.Path, old, 0o644) == nil {
			back++
		} else {
			skipped++
		}
	}
	os.RemoveAll(undoDir())
	msg := o.Label + " を元に戻しました（" + strconv.Itoa(back) + " ファイル）"
	if skipped > 0 {
		msg += "。その後に変わっていた " + strconv.Itoa(skipped) + " ファイルはそのままです"
	}
	u.status(msg, msgGood)
}
