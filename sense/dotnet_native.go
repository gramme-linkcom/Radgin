package sense

import (
	"debug/pe"
	"encoding/binary"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
)

// ---------------------------------------------------------------- the functions of a native DLL
//
// [DllImport("user32.dll", EntryPoint = "MessageBoxW")] names a function of a
// native DLL (C or C++). The DLL lists the names it exports, so Radgin reads
// that list: in the EntryPoint string, and where the extern method's name is
// written ("static extern int MessageBox|"), the exports are offered.

var curDir atomic.Value // string: the folder of the file being analysed

// dllImportName finds the DLL a [DllImport("...")] attribute names, in the
// text before pos: the attribute that is open at pos, or the one just above
// an extern declaration. pos is in the middle of EntryPoint's string when
// entry is true.
func dllImportName(src []rune, pos int) (dll string, entry bool, ok bool) {
	from := max(0, pos-700)
	text := string(src[from:min(pos, len(src))])
	k := strings.LastIndex(text, "DllImport")
	if k < 0 {
		return "", false, false
	}
	rest := text[k:]
	open := strings.IndexByte(rest, '(')
	if open < 0 {
		return "", false, false
	}
	q1 := strings.IndexByte(rest[open:], '"')
	if q1 < 0 {
		return "", false, false
	}
	q1 += open + 1
	q2 := strings.IndexByte(rest[q1:], '"')
	if q2 < 0 {
		return "", false, false
	}
	dll = rest[q1 : q1+q2]
	after := rest[q1+q2+1:]
	closed := strings.Contains(after, "]")
	if !closed { // inside the attribute: the EntryPoint string?
		if e := strings.LastIndex(after, "EntryPoint"); e >= 0 {
			tail := strings.TrimLeft(after[e+len("EntryPoint"):], " \t")
			if strings.HasPrefix(tail, "=") {
				tail = strings.TrimLeft(tail[1:], " \t")
				if strings.HasPrefix(tail, "\"") && !strings.Contains(tail[1:], "\"") {
					return dll, true, dll != ""
				}
			}
		}
		return "", false, false
	}
	// after the attribute: an extern declaration being written
	line := lineBefore(src, pos)
	if !strings.Contains(line, "extern ") {
		return "", false, false
	}
	return dll, false, dll != ""
}

// nativeItems offers the exports of the DLL a DllImport names.
func nativeItems(src []rune, start int, c *collector) ([]Item, bool) {
	dll, entry, ok := dllImportName(src, start)
	if !ok {
		return nil, false
	}
	if !entry && !externName(lineBefore(src, start)) {
		return nil, false
	}
	path := findNative(dll)
	if path == "" {
		return nil, false
	}
	protos := nativeProtos(path)
	for _, name := range nativeExports(path) {
		detail := protos[name]
		if detail == "" {
			detail = filepath.Base(path)
		}
		c.add(Item{Label: name, Detail: detail, Kind: KFunc})
	}
	return c.items(), true
}

// findNative finds the DLL by the name a DllImport gives: beside the file and
// its project, in their build output, then in the system folder.
func findNative(name string) string {
	if name == "" || strings.ContainsAny(name, "*?\"<>|") {
		return ""
	}
	file := name
	if !strings.HasSuffix(strings.ToLower(file), ".dll") && !strings.HasSuffix(strings.ToLower(file), ".so") {
		file += ".dll"
	}
	var dirs []string
	if d, _ := curDir.Load().(string); d != "" {
		dirs = append(dirs, d)
		if p := findProject(d); p != "" {
			dirs = append(dirs, filepath.Dir(p))
		}
	}
	if filepath.IsAbs(file) {
		if fileExists(file) {
			return file
		}
		return ""
	}
	for _, d := range dirs {
		if p := filepath.Join(d, file); fileExists(p) {
			return p
		}
	}
	for _, d := range dirs[min(len(dirs), 1):] {
		if p := walkFor(filepath.Join(d, "bin"), file, 3); p != "" {
			return p
		}
	}
	win := os.Getenv("SystemRoot")
	if win == "" {
		win = `C:\Windows`
	}
	for _, sub := range []string{"System32", "SysWOW64"} {
		if p := filepath.Join(win, sub, file); fileExists(p) {
			return p
		}
	}
	return ""
}

var (
	natMu    sync.Mutex
	natCache = map[string][]string{}
)

func resetNative() {
	resetProtos()
	natMu.Lock()
	natCache = map[string][]string{}
	natMu.Unlock()
}

// nativeExports lists the names a DLL exports (sorted), read from its PE
// export table. The list is kept for the few DLLs asked about last.
func nativeExports(path string) (names []string) {
	st, err := os.Stat(path)
	if err != nil {
		return nil
	}
	key := path + "|" + st.ModTime().String()
	natMu.Lock()
	if v, ok := natCache[key]; ok {
		natMu.Unlock()
		return v
	}
	natMu.Unlock()
	defer func() {
		if recover() != nil {
			names = nil
		}
		natMu.Lock()
		if len(natCache) >= 4 {
			natCache = map[string][]string{}
		}
		natCache[key] = names
		natMu.Unlock()
	}()
	f, err := pe.Open(path)
	if err != nil {
		return nil
	}
	defer f.Close()
	var dir pe.DataDirectory
	switch oh := f.OptionalHeader.(type) {
	case *pe.OptionalHeader64:
		dir = oh.DataDirectory[pe.IMAGE_DIRECTORY_ENTRY_EXPORT]
	case *pe.OptionalHeader32:
		dir = oh.DataDirectory[pe.IMAGE_DIRECTORY_ENTRY_EXPORT]
	default:
		return nil
	}
	if dir.VirtualAddress == 0 || dir.Size < 40 {
		return nil
	}
	fh, err := os.Open(path)
	if err != nil {
		return nil
	}
	defer fh.Close()
	off := func(rva uint32) int64 { // the file offset of an RVA
		for _, s := range f.Sections {
			if rva >= s.VirtualAddress && rva < s.VirtualAddress+max(s.VirtualSize, s.Size) {
				return int64(s.Offset + rva - s.VirtualAddress)
			}
		}
		return -1
	}
	o := off(dir.VirtualAddress)
	if o < 0 {
		return nil
	}
	var h [40]byte
	if _, err := fh.ReadAt(h[:], o); err != nil {
		return nil
	}
	count := binary.LittleEndian.Uint32(h[24:])
	namesRVA := binary.LittleEndian.Uint32(h[32:])
	if count == 0 || count > 50000 {
		return nil
	}
	no := off(namesRVA)
	if no < 0 {
		return nil
	}
	rvas := make([]byte, count*4)
	if _, err := fh.ReadAt(rvas, no); err != nil {
		return nil
	}
	buf := make([]byte, 256)
	for i := uint32(0); i < count; i++ {
		so := off(binary.LittleEndian.Uint32(rvas[i*4:]))
		if so < 0 {
			continue
		}
		n, _ := fh.ReadAt(buf, so)
		end := 0
		for end < n && buf[end] != 0 {
			end++
		}
		if end > 0 && end < n {
			if s := string(buf[:end]); okName(s) {
				names = append(names, s)
			}
		}
	}
	sort.Strings(names)
	return names
}

// externName: before is the text of the line before the word being typed, and
// the word is the name of an extern method ("static extern int |").
func externName(before string) bool {
	if i := strings.LastIndexByte(before, ']'); i >= 0 { // [DllImport("x")] static extern int |
		before = before[i+1:]
	}
	if !strings.HasSuffix(before, " ") && !strings.HasSuffix(before, "\t") || strings.ContainsAny(before, "(;=") {
		return false
	}
	f := strings.Fields(before)
	for i, w := range f {
		if w == "extern" {
			return len(f)-i >= 2 // a return type follows it
		}
	}
	return false
}
