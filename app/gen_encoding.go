package main

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"unicode/utf8"

	"gioui.org/layout"
	"golang.org/x/text/encoding/japanese"
	"golang.org/x/text/transform"

	"radgin/editor"
)

// ---------------------------------------------------------------- text encodings
//
// Files are UTF-8 (with or without a BOM) or Shift_JIS (Windows' cp932, what
// older Japanese tools and the JDK 8 javac on Japanese Windows expect). A file
// that is not UTF-8 opens as Shift_JIS and is saved back as Shift_JIS; the
// status bar shows which, and "文字コード…" reopens or saves it as another.

var errNotUTF8 = errors.New("not UTF-8")

// encName is how the status bar names the tab's encoding.
func encName(t *genTab) string {
	switch {
	case t.sjis:
		return "Shift_JIS"
	case t.bom:
		return "UTF-8 (BOM)"
	}
	return "UTF-8"
}

// decodeSJIS turns Shift_JIS into UTF-8.
func decodeSJIS(b []byte) ([]byte, error) {
	out, _, err := transform.Bytes(japanese.ShiftJIS.NewDecoder(), b)
	if err != nil || !utf8.Valid(out) {
		return nil, errors.New(tr("Shift_JIS として読めません"))
	}
	return out, nil
}

// sjisWriter encodes to Shift_JIS; a character it has no code for stops the
// save with a message saying which (the file is left as it was).
type sjisWriter struct {
	w   io.WriteCloser
	err error
}

func (s *sjisWriter) Write(p []byte) (int, error) {
	n, err := s.w.Write(p)
	if err != nil {
		return n, sjisErr(p)
	}
	return n, nil
}

func (s *sjisWriter) Close() error {
	if err := s.w.Close(); err != nil {
		return errors.New(tr("Shift_JIS で表せない文字があるので保存できません"))
	}
	return nil
}

// sjisErr names the first character of p Shift_JIS has no code for.
func sjisErr(p []byte) error {
	enc := japanese.ShiftJIS.NewEncoder()
	for _, r := range string(p) {
		if _, err := enc.String(string(r)); err != nil {
			return fmt.Errorf(tr("「%c」は Shift_JIS で表せないので保存できません（UTF-8 で保存してください）"), r)
		}
	}
	return errors.New(tr("Shift_JIS で表せない文字があるので保存できません"))
}

// encoderFor is the encoder a save goes through (nil: UTF-8).
func encoderFor(sjis bool) func(io.Writer) io.WriteCloser {
	if !sjis {
		return nil
	}
	return func(w io.Writer) io.WriteCloser {
		return &sjisWriter{w: transform.NewWriter(w, japanese.ShiftJIS.NewEncoder())}
	}
}

// loadSJISTab opens a file that is not UTF-8 as Shift_JIS.
func (u *UI) loadSJISTab(path string) (*genTab, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	text, err := decodeSJIS(b)
	if err != nil {
		return nil, fmt.Errorf(tr("%s は UTF-8 でも Shift_JIS でもないので開けません"), filepath.Base(path))
	}
	t := u.newTab(path)
	if len(text) > plainOverBytes {
		t.ed.Lang = editor.LangPlain
	}
	t.ed.SetFileBytes(text)
	t.saved = t.ed.Buf.Version
	t.crlf, t.sjis = bytes.Contains(text, []byte("\r\n")), true
	return t, nil
}

// reopenAs reads the tab's file again as UTF-8 or Shift_JIS.
func (u *UI) reopenAs(t *genTab, sjis bool) {
	if t.path == "" || t.nb != nil {
		u.status(tr("ファイルを開いているタブで使えます"), msgBad)
		return
	}
	if t.dirty() {
		u.status(tr("変更が保存されていません。保存するか元に戻してから開き直してください"), msgBad)
		return
	}
	b, err := os.ReadFile(t.path)
	if err != nil {
		u.status(err.Error(), msgBad)
		return
	}
	bom := false
	if sjis {
		if b, err = decodeSJIS(b); err != nil {
			u.status(err.Error(), msgBad)
			return
		}
	} else {
		if bytes.HasPrefix(b, []byte{0xEF, 0xBB, 0xBF}) {
			b, bom = b[3:], true
		}
		if !utf8.Valid(b) {
			u.status(trf("%s は UTF-8 として読めません", filepath.Base(t.path)), msgBad)
			return
		}
	}
	ln, col := t.ed.CaretPos()
	t.ed.SetFileBytes(b)
	t.ed.JumpTo(ln-1, col-1)
	t.saved = t.ed.Buf.Version
	t.crlf, t.bom, t.sjis = bytes.Contains(b, []byte("\r\n")), bom, sjis
	u.stateDirty = true
	u.status(trf("%s で開き直しました", encName(t)), msgNormal)
}

// saveAs saves the tab in another encoding.
func (u *UI) saveAs(t *genTab, sjis, bom bool) {
	if t.nb != nil {
		u.status(tr("Notebook は UTF-8 で保存します"), msgBad)
		return
	}
	if sjis {
		// check first, so a character Shift_JIS lacks leaves the encoding as it was
		if _, err := japanese.ShiftJIS.NewEncoder().Bytes([]byte(t.ed.Buf.String())); err != nil {
			u.status(sjisErr([]byte(t.ed.Buf.String())).Error(), msgBad)
			return
		}
	}
	t.sjis, t.bom = sjis, bom && !sjis
	u.stateDirty = true
	if t.path == "" {
		u.saveTabAs(t)
		return
	}
	u.saveTab(t, true)
	u.status(trf("%s で保存しました", encName(t)), msgNormal)
}

// chooseEncoding lists what can be done with the tab's encoding.
func (u *UI) chooseEncoding() {
	t := u.curTab()
	if t == nil || t.ed == nil {
		u.status(tr("ファイルを開いてください"), msgBad)
		return
	}
	item := func(label, detail string, f func()) palItem {
		return palItem{label: label, detail: detail, run: func(layout.Context) { f() }}
	}
	u.pickFrom(tr("文字コード（今は ")+encName(t)+"）", []palItem{
		item(tr("文字コードを指定して開き直す: UTF-8"), "", func() { u.reopenAs(t, false) }),
		item(tr("文字コードを指定して開き直す: Shift_JIS"), tr("Windows の日本語（cp932）"), func() { u.reopenAs(t, true) }),
		item(tr("文字コードを指定して保存: UTF-8"), "", func() { u.saveAs(t, false, false) }),
		item(tr("文字コードを指定して保存: UTF-8 (BOM 付き)"), "", func() { u.saveAs(t, false, true) }),
		item(tr("文字コードを指定して保存: Shift_JIS"), tr("JDK 8 の javac などはこちら"), func() { u.saveAs(t, true, false) }),
	})
}
