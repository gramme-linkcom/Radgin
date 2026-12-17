package main

import (
	"fmt"

	"os"
	"path/filepath"
	"sort"
	"time"

	"gioui.org/layout"
	"gioui.org/widget"

	"radgin/core"
	"radgin/editor"
)

// ---------------------------------------------------------------- general-purpose mode
//
// Pressing the logo switches between the competitive-programming mode (one
// C++ file, tests, problem panel) and this mode: a folder tree on the left
// and any number of files in tabs, coloured by language (lang.go).

const (
	modeCP = iota
	modeGen
)

const maxOpenBytes = editor.HugeBytes // larger files open as huge ones (bigfile.go)

// files larger than this open as plain text: colouring them would slow typing
const plainOverBytes = 50 << 20

type genTab struct {
	path     string // "" until saved
	untitled int    // Untitled-N
	ed       *editor.CodeEditor
	saved    int  // buffer version when last loaded or saved
	crlf     bool // the file used \r\n
	bom      bool // the file started with a UTF-8 BOM
	sjis     bool // the file is Shift_JIS (gen_encoding.go)
	// a large tab's unsaved text is kept in a file of its own, not in state.json
	backup    string
	backupVer int
	backupAt  time.Time
	big       *editor.BigState // a huge file (bigfile.go)
	nb        *notebook        // a Jupyter notebook (gen_notebook.go)
	hex       *hexView         // a binary file (gen_hex.go)
	data      *dataView        // a data file: jsonl, csv, safetensors (gen_dataview.go)
	pdf       *pdfView         // a PDF (gen_pdf.go)
	auto      autoSaveMark     // ui_autosave.go
	btn       widget.Clickable
	bClose    widget.Clickable
	tabW      int      // its width in the tab strip when last drawn
	tabX      int      // and where it began in the row (gen_tabstrip.go)
	lint      tabLint  // the external checkers (gen_lint.go)
	lsp       tabLSP   // its language server (gen_lsp.go)
	diff      *diffTab // a comparison (gen_diffview.go)
	diffTitle string
	rgxTab    bool      // the extensions tab (radgix_tab.go); it is a diff tab underneath, so every "not an editor" check already holds
	typ       *typstTab // the Typst preview (gen_typst.go)
}

func (t *genTab) dirty() bool {
	if t.diff != nil || t.data != nil || t.pdf != nil { // viewers: nothing to save
		return false
	}
	if t.hex != nil {
		return t.hex.dirty()
	}
	if t.nb != nil {
		return t.nb.dirty()
	}
	return t.ed.Buf.Version != t.saved
}

func (t *genTab) name() string {
	if t.diff != nil {
		return t.diffTitle
	}
	if t.path == "" {
		return fmt.Sprintf("Untitled-%d", t.untitled)
	}
	return filepath.Base(t.path)
}

type fnode struct {
	path  string
	name  string
	dir   bool
	depth int
	root  bool // a workspace's folder (shown only with several folders open)
}

type genState struct {
	tabs     []*genTab
	cur      int
	untitled int

	root      string
	extra     []string // the other folders of the workspace (gen_workspace.go)
	expanded  map[string]bool
	children  map[string][]fnode // directory listings, read when first shown
	watchKey  string             // the folders being watched for changes (rootsKey)
	watchStop func()
	rowBtns   map[string]*widget.Clickable
	treeList  layout.List
	tabDrag   tabDrag // a tab being dragged to a new place (gen_tabstrip.go)
	tabScroll int     // how far the tab strip is scrolled, in pixels
	tabStripH int     // the strip and its line: where the editor area starts
	tabShown  *genTab // the current tab when the strip was last drawn
	treeW     int
	bar       resizeBar // between the file tree and the editor
	treeShown int
	treeMin   int
	treeMax   int
	restoring []GenTabSave // huge tabs being opened again after a restart

	// where the tree rows were drawn (window pixels), to place drops
	listTop, rowH         int
	listFirst, listOffset int
	shownRows             []fnode
	sel                   string          // the selected row's path
	selSet                map[string]bool // more rows chosen with Ctrl+click or Shift+click (sel among them)
	listH                 int
	menu                  treeMenu

	sideView                                  int                         // sideExplorer or sideDebug
	sideHidden                                bool                        // the activity bar's current view was clicked again
	sideExtID                                 string                      // the extension whose tab is shown (sideExtTab)
	bSideTabs                                 [sideViews]widget.Clickable // the activity bar's views
	bActSettings                              widget.Clickable
	actHover                                  int // activity bar item under the pointer + 1
	actHoverAt                                time.Time
	actScroll                                 int // px the activity bar's upper icons are scrolled (when they do not fit)
	treeLeft                                  int // window x where the side panel starts
	bOpenFolder, bSaveAs, bCloseTab, bRefresh widget.Clickable
	bHNewFile, bHNewDir, bCollapse            widget.Clickable
	stickyBtns                                [8]widget.Clickable
	hovPath                                   string
	hovSince                                  time.Time
	bWNew, bWOpen, bWFolder, bTFolder         widget.Clickable
}

// GenSave is the general mode's part of state.json.
type GenSave struct {
	Root       string       `json:"root,omitempty"`
	Extra      []string     `json:"extra,omitempty"`
	Expanded   []string     `json:"expanded,omitempty"`
	Tabs       []GenTabSave `json:"tabs,omitempty"`
	Cur        int          `json:"cur,omitempty"`
	TreeW      int          `json:"treeW,omitempty"`
	TermH      int          `json:"termH,omitempty"`
	SideHidden bool         `json:"sideHidden,omitempty"`
}

// GenTabSave keeps a tab. Unsaved changes survive closing the app: in Text,
// or for a large file in Backup (a file in the "unsaved" folder).
type GenTabSave struct {
	Path     string  `json:"path,omitempty"`
	Untitled int     `json:"untitled,omitempty"`
	Text     *string `json:"text,omitempty"`
	Backup   string  `json:"backup,omitempty"`
	CRLF     bool    `json:"crlf,omitempty"`
	BOM      bool    `json:"bom,omitempty"`
	SJIS     bool    `json:"sjis,omitempty"`
	Caret    int     `json:"caret,omitempty"`
	// a huge file: its mapped copy in bigDir and the original it was made
	// from; with unsaved edits, Backup holds the added text and Pieces the
	// text as pieces of the copy and of that
	Big     string             `json:"big,omitempty"`
	BigSize int64              `json:"bigSize,omitempty"`
	BigMod  int64              `json:"bigMod,omitempty"`
	Pieces  []editor.PieceSave `json:"pieces,omitempty"`
}

// tabs larger than this back up their unsaved text in a file of their own
const backupRunes = 256 << 10

func backupDir() string { return filepath.Join(core.ConfigDir(), "unsaved") }

func (u *UI) initGen() {
	g := &u.gen
	g.expanded = map[string]bool{}
	g.children = map[string][]fnode{}
	g.rowBtns = map[string]*widget.Clickable{}
	g.treeList.Axis = layout.Vertical
	g.treeW = 250
	s := u.S.Gen
	if s == nil {
		return
	}
	if s.TreeW > 0 {
		g.treeW = s.TreeW
	}
	g.sideHidden = s.SideHidden
	if s.TermH > 0 {
		u.term.h = s.TermH
	}
	if fi, err := os.Stat(s.Root); err == nil && fi.IsDir() {
		g.root = s.Root
		for _, d := range s.Extra {
			if fi, err := os.Stat(d); err == nil && fi.IsDir() {
				g.extra = append(g.extra, d)
			}
		}
		for _, d := range s.Expanded {
			g.expanded[d] = true
		}
	}
	keep := map[string]bool{}
	for _, ts := range s.Tabs {
		keep[filepath.Base(ts.Big)] = true
	}
	editor.CleanBigDir(keep)
	for i, ts := range s.Tabs {
		if isNotebook(ts.Path) {
			data := []byte(nil)
			if ts.Text != nil {
				data = []byte(*ts.Text)
			} else if b, err := os.ReadFile(ts.Path); err == nil {
				data = b
			} else {
				continue
			}
			if t, err := u.loadNotebook(ts.Path, data); err == nil {
				if ts.Text != nil {
					t.nb.ver = 1 // unsaved changes
				}
				g.tabs = append(g.tabs, t)
			}
			continue
		}
		if ts.Big != "" || ts.Text == nil && ts.Backup == "" && fileSize(ts.Path) > editor.HugeBytes {
			g.restoring = append(g.restoring, ts) // kept in state.json until it is open
			u.restoreBig(ts, i)
			continue
		}
		var t *genTab
		var unsaved []byte
		if ts.Text != nil {
			unsaved = []byte(*ts.Text)
		} else if ts.Backup != "" {
			unsaved, _ = os.ReadFile(filepath.Join(backupDir(), filepath.Base(ts.Backup)))
		}
		if unsaved != nil {
			t = u.newTab(ts.Path)
			if len(unsaved) > plainOverBytes {
				t.ed.Lang = editor.LangPlain
			}
			t.ed.SetFileBytes(unsaved)
			t.saved = -1 // unsaved changes
			t.crlf, t.bom = ts.CRLF, ts.BOM
			t.sjis = ts.SJIS
			if ts.Backup != "" {
				t.backup, t.backupVer = filepath.Base(ts.Backup), t.ed.Buf.Version
			}
		} else if ts.Path != "" {
			var err error
			if t, err = u.loadTab(ts.Path); err != nil {
				continue
			}
		} else {
			continue
		}
		t.untitled = ts.Untitled
		g.untitled = max(g.untitled, ts.Untitled)
		t.ed.PlaceCaret(ts.Caret)
		g.tabs = append(g.tabs, t)
	}
	g.cur = min(max(s.Cur, 0), max(len(g.tabs)-1, 0))
}

// genSnapshot also writes the backups of large unsaved tabs, at most every
// few seconds unless final; pending reports one still to write.
func (u *UI) genSnapshot(final bool) (s *GenSave, pending bool) {
	g := &u.gen
	s = &GenSave{Root: g.root, Extra: g.extra, Cur: g.cur, TreeW: g.treeW, TermH: u.term.h, SideHidden: g.sideHidden}
	for d, on := range g.expanded {
		if on && u.underRoots(d) {
			s.Expanded = append(s.Expanded, d)
		}
	}
	sort.Strings(s.Expanded)
	for _, t := range g.tabs {
		if t.diff != nil { // not kept
			continue
		}
		ts := GenTabSave{Path: t.path, Untitled: t.untitled, Caret: t.ed.Caret(), CRLF: t.crlf, BOM: t.bom, SJIS: t.sjis}
		if t.hex != nil || t.data != nil || t.pdf != nil { // reopened from the file; unsaved bytes are not kept
			s.Tabs = append(s.Tabs, GenTabSave{Path: t.path})
			continue
		}
		if t.nb != nil {
			if t.nb.dirty() {
				txt := string(t.nb.encode())
				ts.Text = &txt
			}
			s.Tabs = append(s.Tabs, ts)
			continue
		}
		if bs := t.big; bs != nil {
			ts.Big, ts.BigSize, ts.BigMod = bs.Copy, bs.Size, bs.Mod
		}
		switch {
		case !t.dirty() && t.path != "":
			if t.big != nil { // saved: its backup is removed below, start a new one on the next edit
				t.backup = ""
				t.big.ForgetBackup()
			}
		case t.big != nil:
			if t.big.PiecesVer != t.ed.Buf.Version {
				if !final && time.Since(t.backupAt) < 5*time.Second {
					pending = true
				} else {
					t.saveBigBackup()
					t.backupAt = time.Now()
				}
			}
			if t.backup != "" && t.big.Pieces != nil {
				ts.Backup, ts.Pieces = t.backup, editor.SavePieces(t.big.Pieces)
			}
		case t.ed.Buf.Len() <= backupRunes:
			txt := t.ed.Text()
			ts.Text = &txt
		default:
			if t.backup == "" {
				t.backup = fmt.Sprintf("tab-%d.txt", time.Now().UnixNano())
				t.backupVer = -1
			}
			if t.backupVer != t.ed.Buf.Version {
				if !final && time.Since(t.backupAt) < 5*time.Second {
					pending = true
				} else {
					os.MkdirAll(backupDir(), 0o755)
					if editor.SaveText(filepath.Join(backupDir(), t.backup), t.ed.Buf.Snapshot(), false, false) == nil {
						t.backupVer = t.ed.Buf.Version
					}
					t.backupAt = time.Now()
				}
			}
			ts.Backup = t.backup
		}
		s.Tabs = append(s.Tabs, ts)
	}
	s.Tabs = append(s.Tabs, g.restoring...) // huge tabs still opening
	// remove the backups no tab uses any more
	if ents, err := os.ReadDir(backupDir()); err == nil {
		used := map[string]bool{}
		for _, ts := range s.Tabs {
			used[ts.Backup] = true
		}
		for _, en := range ents {
			if !used[en.Name()] {
				os.Remove(filepath.Join(backupDir(), en.Name()))
			}
		}
	}
	return s, pending
}

// cur is the editor the find bar, status bar and title work on.
func (u *UI) cur() *editor.CodeEditor {
	if t := u.curTab(); t != nil {
		if t.nb != nil {
			return t.nb.curEditor()
		}
		return t.ed
	}
	return u.ed
}

func (u *UI) curTab() *genTab {
	g := &u.gen
	if u.mode != modeGen || g.cur < 0 || g.cur >= len(g.tabs) {
		return nil
	}
	return g.tabs[g.cur]
}

func (u *UI) setMode(m int) {
	if u.mode == m {
		return
	}
	if u.find.open {
		u.closeFind()
	}
	u.mode = m
	u.stateDirty = true
	u.cur().Focus()
	if m == modeGen {
		u.status(tr("汎用モード — ロゴを押すと競プロモードに戻ります"), msgNormal)
	} else {
		u.status(tr("競プロモード — F5 テスト · F6 実行 · F8 デバッグ"), msgNormal)
	}
}
