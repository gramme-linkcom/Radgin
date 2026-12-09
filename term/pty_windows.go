package term

import (
	"errors"
	"os"
	"os/exec"
	"radgin/core"
	"strings"
	"sync"
	"unsafe"

	"golang.org/x/sys/windows"
)

// PTY runs a program in a Windows pseudo console (ConPTY): it sees a real
// console, and its screen comes back as VT escape sequences.
type PTY struct {
	hpc     windows.Handle
	in, out *os.File
	proc    windows.Handle
	pid     uint32
	once    sync.Once
}

func StartPTY(cmdline, dir string, env []string, cols, rows int) (*PTY, error) {
	var inR, inW, outR, outW windows.Handle
	if err := windows.CreatePipe(&inR, &inW, nil, 0); err != nil {
		return nil, err
	}
	if err := windows.CreatePipe(&outR, &outW, nil, 0); err != nil {
		windows.CloseHandle(inR)
		windows.CloseHandle(inW)
		return nil, err
	}
	var hpc windows.Handle
	err := windows.CreatePseudoConsole(windows.Coord{X: int16(cols), Y: int16(rows)}, inR, outW, 0, &hpc)
	windows.CloseHandle(inR)
	windows.CloseHandle(outW)
	if err != nil {
		windows.CloseHandle(inW)
		windows.CloseHandle(outR)
		return nil, err
	}
	p := &PTY{hpc: hpc, in: os.NewFile(uintptr(inW), "pty-in"), out: os.NewFile(uintptr(outR), "pty-out")}
	attrs, err := windows.NewProcThreadAttributeList(1)
	if err != nil {
		p.Close()
		return nil, err
	}
	defer attrs.Delete()
	if err := attrs.Update(windows.PROC_THREAD_ATTRIBUTE_PSEUDOCONSOLE, unsafe.Pointer(hpc), unsafe.Sizeof(hpc)); err != nil {
		p.Close()
		return nil, err
	}
	si := new(windows.StartupInfoEx)
	si.Cb = uint32(unsafe.Sizeof(*si))
	si.ProcThreadAttributeList = attrs.List()
	// without this the program would write to our own standard handles when
	// they are redirected, not to the pseudo console
	si.Flags |= windows.STARTF_USESTDHANDLES
	var pi windows.ProcessInformation
	cl, _ := windows.UTF16PtrFromString(cmdline)
	var dirp *uint16
	if dir != "" {
		dirp, _ = windows.UTF16PtrFromString(dir)
	}
	var envBlock *uint16
	if env != nil {
		envBlock = makeEnvBlock(env)
	}
	err = windows.CreateProcess(nil, cl, nil, nil, false,
		windows.EXTENDED_STARTUPINFO_PRESENT|windows.CREATE_UNICODE_ENVIRONMENT,
		envBlock, dirp, &si.StartupInfo, &pi)
	if err != nil {
		p.Close()
		return nil, err
	}
	windows.CloseHandle(pi.Thread)
	p.proc, p.pid = pi.Process, pi.ProcessId
	return p, nil
}

func makeEnvBlock(env []string) *uint16 {
	var b []uint16
	for _, s := range env {
		u, err := windows.UTF16FromString(s)
		if err != nil {
			continue
		}
		b = append(b, u...)
	}
	b = append(b, 0)
	return &b[0]
}

func (p *PTY) Read(b []byte) (int, error)  { return p.out.Read(b) }
func (p *PTY) Write(b []byte) (int, error) { return p.in.Write(b) }

func (p *PTY) Resize(cols, rows int) {
	windows.ResizePseudoConsole(p.hpc, windows.Coord{X: int16(cols), Y: int16(rows)})
}

// Wait returns when the program has exited, with its exit code.
func (p *PTY) Wait() int {
	windows.WaitForSingleObject(p.proc, windows.INFINITE)
	var code uint32
	windows.GetExitCodeProcess(p.proc, &code)
	return int(code)
}

// Close ends the console; the program (and what it started) goes with it.
func (p *PTY) Close() {
	p.once.Do(func() {
		if p.proc != 0 {
			core.KillTree(int(p.pid))
		}
		p.in.Close()
		// ClosePseudoConsole waits until its output is read: keep reading
		go func() {
			windows.ClosePseudoConsole(p.hpc)
			p.out.Close()
			if p.proc != 0 {
				windows.CloseHandle(p.proc)
			}
		}()
	})
}

// DefaultShells lists the shells offered for new terminals, the first being the default.
func DefaultShells() []string {
	var out []string
	if p, err := exec.LookPath("pwsh.exe"); err == nil {
		out = append(out, p)
	}
	out = append(out, "powershell.exe", "cmd.exe")
	if p, err := exec.LookPath("bash.exe"); err == nil && !strings.Contains(strings.ToLower(p), `\windows\system32`) {
		out = append(out, p)
	}
	return out
}

var errNoPTY = errors.New("pseudo console unavailable")
