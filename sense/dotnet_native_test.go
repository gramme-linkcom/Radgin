package sense

import (
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"
)

// The names a native DLL exports, in DllImport.
func TestDotnetNativeExports(t *testing.T) {
	win := os.Getenv("SystemRoot")
	if win == "" {
		win = `C:\Windows`
	}
	if _, err := os.Stat(filepath.Join(win, "System32", "user32.dll")); err != nil {
		t.Skip("no user32.dll here")
	}
	names := nativeExports(filepath.Join(win, "System32", "user32.dll"))
	has := func(n string) bool {
		i := sort.SearchStrings(names, n)
		return i < len(names) && names[i] == n
	}
	if len(names) < 300 || !has("MessageBoxW") || !has("GetWindowTextW") {
		t.Fatalf("user32 exports %d names", len(names))
	}
	if got := nativeExports(filepath.Join("testdata", "Fixture.dll")); len(got) != 0 { // a .NET DLL exports nothing
		t.Errorf("Fixture.dll exports %v", got)
	}
	if got := nativeExports(filepath.Join("testdata", "no-such.dll")); got != nil {
		t.Errorf("a missing file: %v", got)
	}
	for _, c := range []struct {
		src, mark string
		want      string // a label that must be offered ("" for none)
	}{
		{"class N {\n  [DllImport(\"user32.dll\", EntryPoint = \"MessageB", "MessageB", "MessageBoxW"},
		{"class N {\n  [DllImport(\"user32\", EntryPoint = \"GetWindowTe", "GetWindowTe", "GetWindowTextW"},
		{"class N {\n  [DllImport(\"user32.dll\")]\n  static extern int MessageB", "MessageB", "MessageBoxW"},
		{"class N {\n  [DllImport(\"user32.dll\")] static extern int GetWindowTe", "GetWindowTe", "GetWindowTextW"},
		{"class N {\n  [DllImport(\"user32.dll\")]\n  static extern int ", "", "MessageBoxW"},
		{"class N {\n  [DllImport(\"user32.dll\", EntryPoint = \"MessageBoxW\", CharSet = CharSet.Uni", "Uni", ""}, // not in a string
		{"class N {\n  [DllImport(\"user32.dll\")]\n  static extern in", "in", ""},                                 // the type is being written
		{"class N {\n  [DllImport(\"user32.dll\")]\n  static extern int F(int Mess", "Mess", ""},                   // a parameter
	} {
		src := []rune(c.src)
		r := Analyze(For("C#"), src)
		its := r.Complete(src, len(src), c.mark)
		got := " " + labels(its)
		if c.want != "" && !strings.Contains(got, " "+c.want+" ") {
			t.Errorf("%q: %.80s", c.src[len(c.src)-24:], got)
		}
		if c.want == "" && strings.Contains(got, " MessageBoxW ") {
			t.Errorf("%q offers a native name: %.80s", c.src[len(c.src)-24:], got)
		}
	}
}

// A native function's types come from the C headers beside the DLL.
func TestDotnetNativeHeaders(t *testing.T) {
	dir := t.TempDir()
	t.Cleanup(resetNative)
	os.MkdirAll(filepath.Join(dir, "include"), 0o755)
	os.WriteFile(filepath.Join(dir, "include", "api.h"), []byte(`#pragma once
// the library's functions
extern "C" {
__declspec(dllexport) unsigned int Add(const char* name, double x);
__declspec(dllexport) int __stdcall Sum(int* values, size_t count);
EXPORT void Fill(unsigned char buf[], int n);
LIBAPI bool IsReady(void);
/* a comment ; with ( parens ) */
const wchar_t* GetTitle(HWND h);
long long Big(unsigned long long a, uint16_t b, float c);
void Take(void* ptr, struct Thing* t, Thing2 x);
int Callback(int (*cb)(int), int v);
int Define = 3;
}
`), 0o644)
	dll := filepath.Join(dir, "native.dll")
	got := nativeProtos(dll)
	for name, want := range map[string]string{
		"Add":      "uint Add(string name, double x)",
		"Sum":      "int Sum(IntPtr values, UIntPtr count)",
		"Fill":     "void Fill(byte[] buf, int n)",
		"IsReady":  "bool IsReady()",
		"GetTitle": "string GetTitle(IntPtr h)",
		"Big":      "long Big(ulong a, ushort b, float c)",
		"Take":     "void Take(IntPtr ptr, IntPtr t, Thing2 x)",
	} {
		if got[name] != want {
			t.Errorf("%s: %q, want %q", name, got[name], want)
		}
	}
	if _, ok := got["Callback"]; ok {
		t.Error("a function pointer parameter is out of reach")
	}
	if _, ok := got["Define"]; ok {
		t.Error("a variable is no function")
	}
	if _, ok := got["parens"]; ok {
		t.Error("a comment's words are no function")
	}
}

// A system DLL's functions are typed from the Windows SDK's headers, when it is installed.
func TestDotnetNativeSDK(t *testing.T) {
	win := os.Getenv("SystemRoot")
	if win == "" {
		win = `C:\Windows`
	}
	if len(sdkInclude()) == 0 {
		t.Skip("no Windows SDK here")
	}
	t.Cleanup(resetNative)
	u := nativeProtos(filepath.Join(win, "System32", "user32.dll"))
	k := nativeProtos(filepath.Join(win, "System32", "kernel32.dll"))
	sh := nativeProtos(filepath.Join(win, "System32", "shell32.dll")) // SHSTDAPI_(type) Name(...)
	ws := nativeProtos(filepath.Join(win, "System32", "ws2_32.dll"))
	for got, want := range map[string]string{
		u["MessageBoxW"]:         "int MessageBoxW(IntPtr hWnd, string lpText, string lpCaption, uint uType)",
		u["SetWindowPos"]:        "bool SetWindowPos(IntPtr hWnd, IntPtr hWndInsertAfter, int X, int Y, int cx, int cy, uint uFlags)",
		u["GetDC"]:               "IntPtr GetDC(IntPtr hWnd)",
		k["Sleep"]:               "void Sleep(uint dwMilliseconds)",
		k["GetLastError"]:        "uint GetLastError()",
		k["CloseHandle"]:         "bool CloseHandle(IntPtr hObject)",
		k["OpenProcess"]:         "IntPtr OpenProcess(uint dwDesiredAccess, bool bInheritHandle, uint dwProcessId)",
		sh["ShellExecuteW"]:      "IntPtr ShellExecuteW(IntPtr hwnd, string lpOperation, string lpFile, string lpParameters, string lpDirectory, int nShowCmd)",
		sh["CommandLineToArgvW"]: "IntPtr CommandLineToArgvW(string lpCmdLine, IntPtr pNumArgs)",
		ws["closesocket"]:        "int closesocket(UIntPtr s)",
	} {
		if got != want {
			t.Errorf("got %q, want %q", got, want)
		}
	}
	// an unrelated DLL (not the system's) gets no SDK
	if len(sdkHeaders(filepath.Join(t.TempDir(), "user32.dll"))) != 0 {
		t.Error("a DLL outside the system folder has SDK headers")
	}
	// and what completion shows
	src := []rune("class N {\n  [DllImport(\"user32.dll\", EntryPoint = \"MessageBoxW")
	curDir.Store(t.TempDir())
	r := Analyze(For("C#"), src)
	for _, it := range r.Complete(src, len(src)-len("MessageBoxW"), "MessageBoxW") {
		if it.Label == "MessageBoxW" && it.Detail != "int MessageBoxW(IntPtr hWnd, string lpText, string lpCaption, uint uType)" {
			t.Errorf("detail: %q", it.Detail)
		}
	}
}
