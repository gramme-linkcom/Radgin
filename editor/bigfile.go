package editor

import (
	"bufio"
	"bytes"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"radgin/core"
	"radgin/i18n"
	"time"
	"unicode/utf8"
)

// ---------------------------------------------------------------- huge files
//
// A file larger than hugeBytes is not read into memory. It is copied once
// (with \n line ends, without BOM) into Radgin's cache folder and that copy
// is mapped: the text stays in the file's pages, which Windows does not
// count as the editor's memory, and edits only add pieces (buffer.go). The
// copy also means the original is never locked while it is open.

const (
	HugeBytes   = 64 << 20 // from this size on
	maxBigBytes = 8 << 30
)

func bigDir() string {
	d, err := os.UserCacheDir()
	if err != nil {
		d = os.TempDir()
	}
	return filepath.Join(d, "radgin", "big")
}

// bigState is what a huge tab keeps to come back after a restart.
type BigState struct {
	Copy       string // file name of the mapped copy in bigDir
	Size, Mod  int64  // the original's size and time when copied
	Pieces     []piece
	PiecesVer  int // buffer version the saved pieces are of
	addWritten int // bytes of add already in the backup file
}

// BigReuse names a copy of a huge file made before (from state.json).
type BigReuse struct {
	Copy, Backup string
	Size, Mod    int64
	CRLF, BOM    bool
}

// PieceSave is a piece in state.json.
type PieceSave struct {
	A bool `json:"a,omitempty"`
	O int  `json:"o"`
	N int  `json:"n"`
}

// prepareBig makes the buffer for a huge file; it is slow, so it runs on
// its own goroutine. reuse names a copy made earlier, used if the original
// has not changed since.
func PrepareBig(path string, reuse *BigReuse) (b *Buffer, bs *BigState, crlf, bom bool, err error) {
	fi, err := os.Stat(path)
	if err != nil {
		return nil, nil, false, false, err
	}
	if fi.Size() > maxBigBytes {
		return nil, nil, false, false, i18n.Errorf("%s は大きすぎます（%d GB まで）", filepath.Base(path), maxBigBytes>>30)
	}
	os.MkdirAll(bigDir(), 0o755)
	bs = &BigState{Size: fi.Size(), Mod: fi.ModTime().UnixNano()}
	// the copy made before is used if the original is unchanged, and always
	// when there are unsaved edits (they are pieces of that copy)
	if reuse != nil && reuse.Copy != "" && (reuse.Backup != "" || reuse.Size == bs.Size && reuse.Mod == bs.Mod) {
		if _, err := os.Stat(filepath.Join(bigDir(), filepath.Base(reuse.Copy))); err == nil {
			bs.Copy, crlf, bom = filepath.Base(reuse.Copy), reuse.CRLF, reuse.BOM
			bs.Size, bs.Mod = reuse.Size, reuse.Mod
		} else if reuse.Backup != "" {
			return nil, nil, false, false, errors.New(i18n.T("未保存の変更の元になるコピーが見つかりません"))
		}
	}
	if bs.Copy == "" {
		bs.Copy = fmt.Sprintf("%d.txt", time.Now().UnixNano())
		if crlf, bom, err = copyNormalized(path, filepath.Join(bigDir(), bs.Copy)); err != nil {
			os.Remove(filepath.Join(bigDir(), bs.Copy))
			return nil, nil, false, false, err
		}
	}
	orig, err := core.MapFileRO(filepath.Join(bigDir(), bs.Copy))
	if err != nil {
		return nil, nil, false, false, err
	}
	b = &Buffer{}
	b.setOrig(orig)
	return b, bs, crlf, bom, nil
}

// copyNormalized checks path is UTF-8 text and writes it to dst with \n
// line ends and no BOM.
func copyNormalized(path, dst string) (crlf, bom bool, err error) {
	src, err := core.MapFileRO(path)
	if err != nil {
		return false, false, err
	}
	defer core.UnmapFile(src)
	name := filepath.Base(path)
	if bytes.IndexByte(src[:min(len(src), 8000)], 0) >= 0 {
		return false, false, i18n.Errorf("%s はバイナリファイルなので開けません", name)
	}
	if bytes.HasPrefix(src, []byte{0xEF, 0xBB, 0xBF}) {
		src, bom = src[3:], true
	}
	if !utf8.Valid(src) {
		return false, false, i18n.Errorf("%s は UTF-8 ではないので開けません（Shift_JIS などは未対応）", name)
	}
	f, err := os.Create(dst)
	if err != nil {
		return false, false, err
	}
	w := bufio.NewWriterSize(f, 1<<20)
	for len(src) > 0 {
		i := bytes.IndexByte(src, '\r')
		if i < 0 {
			w.Write(src)
			break
		}
		w.Write(src[:i])
		if i+1 < len(src) && src[i+1] == '\n' {
			crlf = true
		} else {
			w.WriteByte('\n') // a lone \r ends a line too
		}
		src = src[i+1:]
	}
	if err := w.Flush(); err != nil {
		f.Close()
		return false, false, err
	}
	return crlf, bom, f.Close()
}

// restorePieces puts back an edited text: the pieces over orig and add.
func (b *Buffer) RestorePieces(add []byte, ps []PieceSave) error {
	pcs := make([]piece, len(ps))
	for i, p := range ps {
		src := len(b.orig)
		if p.A {
			src = len(add)
		}
		if p.O < 0 || p.N < 0 || p.O+p.N > src {
			return errors.New(i18n.T("保存されていた変更が壊れています"))
		}
		pcs[i] = piece{p.A, p.O, p.N}
	}
	b.add, b.pcs = add, pcs
	b.reindexAll()
	return nil
}

// reindexAll rebuilds the line index from the pieces.
func (b *Buffer) reindexAll() {
	b.reindexPieces()
	b.bl, b.br, b.bb = []int{0}, []int{0}, []int{0}
	nr, nl := 0, 1
	pos := 0
	for _, p := range b.pcs {
		scanLines(b.src(p), pos, func(r, at int) {
			if nl%blockLines == 0 {
				b.bl, b.br, b.bb = append(b.bl, nl), append(b.br, r), append(b.bb, at)
			}
			nl++
		}, &nr)
		pos += p.n
	}
	b.nr, b.nl = nr, nl
	b.Version++
	b.all, b.long = nil, nil
}

func SavePieces(ps []piece) []PieceSave {
	out := make([]PieceSave, len(ps))
	for i, p := range ps {
		out[i] = PieceSave{p.add, p.off, p.n}
	}
	return out
}

// cleanBigDir removes the copies no tab uses (left from closed tabs).
func CleanBigDir(keep map[string]bool) {
	ents, _ := os.ReadDir(bigDir())
	for _, e := range ents {
		if !keep[e.Name()] {
			os.Remove(filepath.Join(bigDir(), e.Name()))
		}
	}
}

// restored records that the backup holds b's pieces and addLen bytes of its
// added text (a huge tab brought back with unsaved edits).
func (bs *BigState) MarkRestored(b *Buffer, addLen int) {
	bs.Pieces, bs.PiecesVer, bs.addWritten = b.pcs, b.Version, addLen
}

// saveBackup writes b's unsaved edits to the file at path: the added text
// (only the part not written yet) and, in bs, the piece list.
func (bs *BigState) SaveBackup(b *Buffer, path string) bool {
	flag := os.O_WRONLY | os.O_CREATE | os.O_APPEND
	if bs.addWritten == 0 {
		flag |= os.O_TRUNC
	}
	f, err := os.OpenFile(path, flag, 0o644)
	if err != nil {
		return false
	}
	_, err = f.Write(b.add[bs.addWritten:])
	if cerr := f.Close(); err != nil || cerr != nil {
		bs.addWritten = 0 // write it all again next time
		return false
	}
	bs.addWritten = len(b.add)
	bs.Pieces, bs.PiecesVer = append([]piece(nil), b.pcs...), b.Version
	return true
}

// forgetBackup: the file was saved, so the next edit starts a new backup.
func (bs *BigState) ForgetBackup() { bs.addWritten, bs.Pieces, bs.PiecesVer = 0, nil, -1 }
