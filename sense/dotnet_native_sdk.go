package sense

import (
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
)

// ---------------------------------------------------------------- the Windows SDK's headers
//
// The system DLLs (user32, kernel32 ...) come with no headers beside them,
// but the Windows SDK, when installed, has them. Which header declares what a
// DLL exports is known for the common DLLs; for others the header named like
// the DLL (shlwapi.h, bcrypt.h) is tried.

var sdkMap = map[string][]string{
	"user32":   {"winuser.h"},
	"kernel32": {"fileapi.h", "processthreadsapi.h", "memoryapi.h", "libloaderapi.h", "synchapi.h", "handleapi.h", "errhandlingapi.h", "sysinfoapi.h", "consoleapi.h", "debugapi.h", "winbase.h", "namedpipeapi.h", "processenv.h", "heapapi.h", "ioapiset.h", "profileapi.h", "stringapiset.h", "tlhelp32.h", "timezoneapi.h", "wincon.h", "winnls.h"},
	"gdi32":    {"wingdi.h"},
	"advapi32": {"winreg.h", "securitybaseapi.h", "processthreadsapi.h", "winsvc.h", "wincrypt.h", "aclapi.h", "sddl.h", "winbase.h"},
	"shell32":  {"shellapi.h", "shlobj_core.h", "shlobj.h"},
	"ole32":    {"combaseapi.h", "objbase.h"},
	"ntdll":    {"winternl.h"},
	"ws2_32":   {"winsock2.h", "ws2tcpip.h"},
	"comdlg32": {"commdlg.h"},
	"winmm":    {"mmeapi.h", "timeapi.h", "playsoundapi.h", "joystickapi.h"},
	"version":  {"winver.h"},
	"comctl32": {"commctrl.h"},
	"crypt32":  {"wincrypt.h"},
	"imm32":    {"imm.h"},
	"oleaut32": {"oleauto.h"},
	"opengl32": {"gl/gl.h"},
	"glu32":    {"gl/glu.h"},
}

func init() {
	sdkMap["kernelbase"] = sdkMap["kernel32"]
	sdkMap["user32"] = append(sdkMap["user32"], "winuser.h")
}

// sdkInclude finds the newest Windows SDK's "um" and "shared" header folders.
func sdkInclude() []string {
	pf := os.Getenv("ProgramFiles(x86)")
	if pf == "" {
		pf = `C:\Program Files (x86)`
	}
	vs, _ := filepath.Glob(filepath.Join(pf, "Windows Kits", "10", "Include", "10.*"))
	if len(vs) == 0 {
		return nil
	}
	sort.Strings(vs)
	v := vs[len(vs)-1]
	return []string{filepath.Join(v, "um"), filepath.Join(v, "shared")}
}

// sdkHeaders: the SDK headers that declare what the system DLL at path
// exports. Nothing for a DLL that is not the system's.
func sdkHeaders(path string) []string {
	win := os.Getenv("SystemRoot")
	if win == "" {
		win = `C:\Windows`
	}
	dir := strings.ToLower(filepath.Dir(path))
	if !strings.HasPrefix(dir, strings.ToLower(win)) {
		return nil
	}
	base := strings.ToLower(strings.TrimSuffix(filepath.Base(path), filepath.Ext(path)))
	names := sdkMap[base]
	if len(names) == 0 {
		names = []string{base + ".h", base + "api.h", base + "apiset.h"}
	}
	var out []string
	for _, root := range sdkInclude() {
		for _, n := range names {
			if p := filepath.Join(root, filepath.FromSlash(n)); fileExists(p) {
				out = append(out, p)
			}
		}
	}
	return out
}

var (
	// SHSTDAPI_(BOOL) Name(...): a macro that takes the return type
	retMacroRe = regexp.MustCompile(`\b(?:SHSTDAPI_|STDAPI_|WINOLEAPI_|SHFOLDERAPI_|STDMETHODIMP_|SHDOCAPI_|WINSHELLAPI_)\s*\(([^()]*)\)`)
	// SAL annotations (_In_, _Out_writes_(n), _Success_(...)) and the old __in / __out_opt
	salRe = regexp.MustCompile(`\b_{1,2}[A-Za-z][A-Za-z0-9_]*\b(?:\s*\((?:[^()]|\([^()]*\))*\))?`)
)

// cleanSAL removes the annotations, keeping real keywords like __int64.
func cleanSAL(s string) string {
	return salRe.ReplaceAllStringFunc(s, func(m string) string {
		w := m
		if i := strings.IndexAny(w, " \t\r\n("); i >= 0 {
			w = w[:i]
		}
		switch w {
		case "__int64", "__int32", "__int16", "__int8", "__stdcall", "__cdecl", "__fastcall", "__declspec", "__attribute__", "__forceinline", "__inline":
			return m
		}
		if strings.HasPrefix(w, "__") && !strings.HasPrefix(w, "__in") && !strings.HasPrefix(w, "__out") && !strings.HasPrefix(w, "__inout") && !strings.HasPrefix(w, "__deref") && !strings.HasPrefix(w, "__ecount") && !strings.HasPrefix(w, "__bcount") {
			return m
		}
		return " "
	})
}

// addProtos reads the prototypes of one header into out (the first of a name stays).
func addProtos(out map[string]string, file string, limit int64) int64 {
	st, err := os.Stat(file)
	if err != nil || st.Size() > limit {
		return 0
	}
	b, err := os.ReadFile(file)
	if err != nil {
		return 0
	}
	text := cleanSAL(retMacroRe.ReplaceAllString(declRe.ReplaceAllString(stripComments(string(b)), " "), " $1 "))
	for _, m := range protoRe.FindAllStringSubmatch(text, -1) {
		if _, dup := out[m[2]]; dup {
			continue
		}
		if sig, ok := csProto(m[1], m[2], m[3]); ok {
			out[m[2]] = sig
		}
	}
	return st.Size()
}
