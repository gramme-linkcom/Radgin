package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"golang.org/x/text/encoding/japanese"
)

func sjisBytes(t *testing.T, s string) []byte {
	b, err := japanese.ShiftJIS.NewEncoder().Bytes([]byte(s))
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func TestEncodingOpenAndSave(t *testing.T) {
	d := t.TempDir()
	src := "public class A {\r\n    // 年齢と科目\r\n}\r\n"
	p := filepath.Join(d, "A.java")
	os.WriteFile(p, sjisBytes(t, src), 0o644)

	u := &UI{f: loadFonts("", "")}
	tab, err := u.loadTab(p)
	if err != nil {
		t.Fatal(err)
	}
	if !tab.sjis || !tab.crlf || encName(tab) != "Shift_JIS" || !strings.Contains(tab.ed.Buf.String(), "年齢と科目") {
		t.Fatalf("sjis=%v crlf=%v %q", tab.sjis, tab.crlf, tab.ed.Buf.String())
	}
	u.gen.tabs = []*genTab{tab}
	u.mode, u.gen.cur = modeGen, 0

	// saved back as Shift_JIS, unchanged
	tab.saved = -1
	u.saveTab(tab, true)
	if b, _ := os.ReadFile(p); string(b) != string(sjisBytes(t, src)) {
		t.Fatalf("saved %q", b)
	}
	// as UTF-8, then reopened as UTF-8
	u.saveAs(tab, false, false)
	if b, _ := os.ReadFile(p); string(b) != src || tab.sjis {
		t.Fatalf("utf-8 save %q", b)
	}
	u.reopenAs(tab, false)
	if tab.sjis || !strings.Contains(tab.ed.Buf.String(), "年齢と科目") {
		t.Fatal("reopen utf-8")
	}
	// a character Shift_JIS lacks: the save is refused and the file kept
	tab.ed.SetFileBytes([]byte("😀\n"))
	tab.saved = -1
	u.saveAs(tab, true, false)
	if b, _ := os.ReadFile(p); string(b) != src || tab.sjis {
		t.Fatalf("emoji save %q sjis=%v", b, tab.sjis)
	}
}

func TestJavaRunCommand(t *testing.T) {
	d := t.TempDir()
	p := filepath.Join(d, "Main.java")
	os.WriteFile(p, []byte("package x.y;\nclass Main {}\n"), 0o644)
	u := &UI{}
	c := u.runCommandFor(p, false)
	if !strings.Contains(c, "javac -encoding UTF-8") || !strings.Contains(c, "java -cp") || !strings.HasSuffix(c, "x.y.Main }") {
		t.Fatal(c)
	}
	os.WriteFile(p, sjisBytes(t, "class Main { String s = \"日本\"; }\n"), 0o644)
	if c := u.runCommandFor(p, true); !strings.Contains(c, "-encoding MS932") {
		t.Fatal(c)
	}
}
