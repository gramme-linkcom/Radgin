package sense

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
)

// ---------------------------------------------------------------- what a native function takes
//
// A DLL's export table has names only. When C or C++ headers sit beside the
// DLL (or in an include folder next to it or the project), their prototypes
// say what the functions take and return, and are shown in C# types:
//
//	extern "C" __declspec(dllexport) unsigned int Add(const char* name, double x);
//	-> uint Add(string name, double x)

var (
	protoMu    sync.Mutex
	protoCache = map[string]map[string]string{}

	protoRe   = regexp.MustCompile(`(?m)^[ \t]*([A-Za-z_][\w\s\*&:]*?[\s\*&])([A-Za-z_]\w*)\s*\(([^()]*)\)\s*(?:const)?\s*(?:noexcept)?\s*;`)
	declRe    = regexp.MustCompile(`__declspec\s*\([^()]*\)|__attribute__\s*\(\([^()]*\)\)|extern\s*"C(?:\+\+)?"`)
	skipWords = map[string]bool{"extern": true, "static": true, "inline": true, "__declspec": true, "dllexport": true, "dllimport": true, "__stdcall": true,
		"__cdecl": true, "__fastcall": true, "WINAPI": true, "APIENTRY": true, "CALLBACK": true, "const": true, "struct": true, "enum": true, "volatile": true,
		"EXPORT": true, "API": true, "NTAPI": true, "NTSYSAPI": true, "PASCAL": true, "STDAPICALLTYPE": true, "STDMETHODCALLTYPE": true, "WSAAPI": true, "WINAPIV": true, "CDECL": true, "RPC_ENTRY": true, "CONST": true, "IN": true, "OUT": true, "OPTIONAL": true, "FAR": true, "NEAR": true, "UNALIGNED": true, "DECLSPEC_IMPORT": true, "__forceinline": true, "__inline": true, "DLLEXPORT": true, "DLL_EXPORT": true, "__attribute__": true, "typedef": true, "return": true, "else": true}
)

func resetProtos() {
	protoMu.Lock()
	protoCache = map[string]map[string]string{}
	protoMu.Unlock()
}

// nativeProtos reads the prototypes of the headers around the DLL at path:
// function name -> "ret Name(type arg, ...)" in C# types.
func nativeProtos(path string) map[string]string {
	protoMu.Lock()
	if m, ok := protoCache[path]; ok {
		protoMu.Unlock()
		return m
	}
	protoMu.Unlock()
	out := map[string]string{}
	var heads []string
	dir := filepath.Dir(path)
	roots := []string{dir, filepath.Join(dir, "include"), filepath.Join(dir, "inc"), filepath.Join(filepath.Dir(dir), "include")}
	if d, _ := curDir.Load().(string); d != "" {
		roots = append(roots, d, filepath.Join(d, "include"))
		if p := findProject(d); p != "" {
			roots = append(roots, filepath.Dir(p), filepath.Join(filepath.Dir(p), "include"))
		}
	}
	seen := map[string]bool{}
	for _, r := range roots {
		es, err := os.ReadDir(r)
		if err != nil {
			continue
		}
		for _, e := range es {
			l := strings.ToLower(e.Name())
			if e.IsDir() || !(strings.HasSuffix(l, ".h") || strings.HasSuffix(l, ".hpp")) {
				continue
			}
			if p := filepath.Join(r, e.Name()); !seen[p] && len(heads) < 40 {
				seen[p] = true
				heads = append(heads, p)
			}
		}
	}
	total := int64(0)
	for _, f := range heads {
		if total < 2<<20 {
			total += addProtos(out, f, 512<<10)
		}
	}
	var sdk int64 // the system DLLs' headers of the Windows SDK, when it is installed
	for _, f := range sdkHeaders(path) {
		if sdk < 12<<20 {
			sdk += addProtos(out, f, 3<<20)
		}
	}
	protoMu.Lock()
	if len(protoCache) >= 4 {
		protoCache = map[string]map[string]string{}
	}
	protoCache[path] = out
	protoMu.Unlock()
	return out
}

func stripComments(s string) string {
	var b strings.Builder
	for i := 0; i < len(s); i++ {
		switch {
		case strings.HasPrefix(s[i:], "//"):
			for i < len(s) && s[i] != '\n' {
				i++
			}
			b.WriteByte('\n')
		case strings.HasPrefix(s[i:], "/*"):
			j := strings.Index(s[i+2:], "*/")
			if j < 0 {
				return b.String()
			}
			b.WriteString(strings.Repeat("\n", strings.Count(s[i:i+2+j], "\n")))
			i += j + 3
		default:
			b.WriteByte(s[i])
		}
	}
	return b.String()
}

// csProto writes a C prototype in C# types.
func csProto(ret, name, params string) (string, bool) {
	if skipWords[name] {
		return "", false
	}
	rt := csType(ret)
	if rt == "" {
		return "", false
	}
	var ps []string
	if p := strings.TrimSpace(params); p != "" && p != "void" && p != "VOID" {
		for i, a := range strings.Split(p, ",") {
			t, n := splitParam(a)
			arr := strings.HasSuffix(t, "[]")
			ct := csType(strings.TrimSuffix(t, "[]"))
			if ct == "" {
				return "", false
			}
			if arr {
				ct = strings.TrimPrefix(ct, "ref ")
				if ct == "IntPtr" {
					ct = "IntPtr"
				} else {
					ct += "[]"
				}
			}
			if n == "" {
				n = "arg" + string(rune('0'+min(i, 9)))
			}
			ps = append(ps, ct+" "+n)
		}
	}
	return rt + " " + name + "(" + strings.Join(ps, ", ") + ")", true
}

// splitParam cuts "const char *name" into its type and its name.
func splitParam(a string) (typ, name string) {
	a = strings.TrimSpace(a)
	array := false
	if i := strings.IndexByte(a, '['); i >= 0 { // int v[]
		a, array = strings.TrimSpace(a[:i]), true
	}
	if i := strings.IndexByte(a, '='); i >= 0 { // a default value
		a = strings.TrimSpace(a[:i])
	}
	defer func() {
		if array && typ != "" {
			typ += "[]"
		}
	}()
	k := len(a)
	for k > 0 && (isIdent(rune(a[k-1]))) {
		k--
	}
	word := a[k:]
	rest := strings.TrimSpace(a[:k])
	// a lone word is a type ("int"), unless a type precedes it
	if word == "" || rest == "" || strings.HasSuffix(rest, "unsigned") || strings.HasSuffix(rest, "struct") || strings.HasSuffix(rest, "enum") || strings.HasSuffix(rest, "const") {
		return a, ""
	}
	return rest, word
}

// csType maps a C type to its C# marshalling type; "" when unsure.
func csType(c string) string {
	ptr := strings.Count(c, "*") + strings.Count(c, "&")
	var words []string
	var all []string
	for _, w := range strings.FieldsFunc(c, func(r rune) bool { return !isIdent(r) }) {
		if !skipWords[w] {
			all = append(all, w)
		}
	}
	for i, w := range all {
		if i < len(all)-1 && isMacroWord(w) { // EXPORT, LIBAPI: a macro before the type
			continue
		}
		words = append(words, w)
	}
	if len(words) == 0 {
		return ""
	}
	base := strings.Join(words, " ")
	uns := false
	if words[0] == "unsigned" {
		uns, base = true, strings.Join(words[1:], " ")
		if base == "" {
			base = "int"
		}
	}
	base = strings.TrimPrefix(base, "signed ")
	var t string
	switch base {
	case "void", "VOID":
		t = "void"
	case "int", "int32_t", "INT", "long", "LONG", "INT32":
		t = map[bool]string{true: "uint", false: "int"}[uns]
	case "uint32_t", "UINT", "DWORD", "ULONG", "UINT32", "u32", "uint":
		t = "uint"
	case "short", "int16_t", "SHORT":
		t = map[bool]string{true: "ushort", false: "short"}[uns]
	case "uint16_t", "WORD", "USHORT", "UINT16":
		t = "ushort"
	case "char", "int8_t":
		if ptr == 1 && !uns {
			return "string"
		}
		t = map[bool]string{true: "byte", false: "sbyte"}[uns]
	case "uint8_t", "BYTE", "UCHAR", "UINT8":
		t = "byte"
	case "wchar_t", "WCHAR":
		if ptr == 1 {
			return "string"
		}
		t = "char"
	case "LPCSTR", "LPSTR", "PCSTR", "LPCWSTR", "LPWSTR", "PCWSTR", "LPTSTR", "LPCTSTR", "PCTSTR", "PWSTR", "PSTR":
		if ptr > 0 { // LPWSTR *: a pointer to such strings
			return "IntPtr"
		}
		return "string"
	case "SOCKET":
		t = "UIntPtr"
	case "HRESULT", "NTSTATUS", "LSTATUS", "SHSTDAPI", "STDAPI", "WINOLEAPI", "SHFOLDERAPI":
		t = "int" // (the last four are macros that stand for HRESULT)
	case "ATOM", "LANGID":
		t = "ushort"
	case "COLORREF", "LCID":
		t = "uint"
	case "TCHAR":
		t = "char"
	case "bool", "BOOL", "BOOLEAN":
		t = "bool"
	case "float":
		t = "float"
	case "double":
		t = "double"
	case "long long", "int64_t", "INT64", "LONGLONG", "__int64":
		t = map[bool]string{true: "ulong", false: "long"}[uns]
	case "uint64_t", "UINT64", "ULONGLONG", "DWORD64", "unsigned long long":
		t = "ulong"
	case "size_t", "SIZE_T", "uintptr_t", "UINT_PTR", "ULONG_PTR", "DWORD_PTR":
		t = "UIntPtr"
	case "intptr_t", "INT_PTR", "LONG_PTR", "ssize_t", "ptrdiff_t":
		t = "IntPtr"
	case "HANDLE", "HWND", "HMODULE", "HINSTANCE", "HDC", "LPVOID", "PVOID", "LPARAM", "WPARAM", "LRESULT":
		return "IntPtr"
	default:
		if len(words) > 1 && !uns {
			return ""
		}
		if len(base) >= 3 && strings.ToUpper(base) == base && (base[0] == 'H' && len(base) >= 4 || base[0] == 'L' && base[1] == 'P' || base[0] == 'P') {
			return "IntPtr" // HICON, LPRECT, PDWORD: a handle or a pointer of the Windows headers
		}
		t = base // a type of the library itself
	}
	if ptr == 0 {
		return t
	}
	return "IntPtr"
}

// isMacroWord: ALL_CAPS words that are no C type of the Windows headers.
func isMacroWord(w string) bool {
	if len(w) < 3 || strings.ToUpper(w) != w || strings.ToLower(w) == w {
		return false
	}
	if strings.HasSuffix(w, "API") || strings.HasSuffix(w, "APIENTRY") || strings.HasPrefix(w, "DECLSPEC_") { // WINUSERAPI, NTSYSAPI
		return true
	}
	if w[0] == 'H' && len(w) >= 4 && !strings.Contains(w, "_") || strings.HasPrefix(w, "LP") && !strings.Contains(w, "_") || w[0] == 'P' && !strings.Contains(w, "_") && len(w) >= 4 {
		return false // a handle or pointer type: HICON, LPRECT, PDWORD
	}
	switch w {
	case "SOCKET", "VOID", "HRESULT", "NTSTATUS", "LSTATUS", "ATOM", "COLORREF", "LCID", "LANGID", "TCHAR", "LPTSTR", "LPCTSTR", "PCTSTR", "PWSTR", "PSTR", "BOOL", "BOOLEAN", "DWORD", "WORD", "BYTE", "UINT", "INT", "LONG", "ULONG", "SHORT", "USHORT", "UCHAR", "HANDLE", "HWND", "HMODULE", "HINSTANCE", "HDC", "LPVOID", "PVOID",
		"LPARAM", "WPARAM", "LRESULT", "LPCSTR", "LPSTR", "PCSTR", "LPCWSTR", "LPWSTR", "PCWSTR", "WCHAR", "INT64", "UINT64", "INT32", "UINT32", "UINT16", "UINT8", "LONGLONG",
		"ULONGLONG", "DWORD64", "SIZE_T", "UINT_PTR", "ULONG_PTR", "DWORD_PTR", "INT_PTR", "LONG_PTR":
		return false
	}
	return true
}
