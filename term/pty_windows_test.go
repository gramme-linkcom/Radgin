package term

import (
	"strings"
	"testing"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

func TestPTYEcho(t *testing.T) {
	p, err := StartPTY("cmd.exe /c echo hello-pty", "", nil, 80, 24)
	if err != nil {
		t.Fatal(err)
	}
	v := NewVT(80, 24)
	v.Reply = func(b []byte) { p.Write(b) }
	done := make(chan struct{})
	go func() {
		buf := make([]byte, 4096)
		for {
			n, err := p.Read(buf)
			if n > 0 {
				v.Write(buf[:n])
			}
			if err != nil {
				close(done)
				return
			}
		}
	}()
	code := p.Wait()
	time.Sleep(300 * time.Millisecond)
	p.Close()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("read did not end")
	}
	v.Mu.Lock()
	s := v.Text(0, 0, v.TotalLines()-1, 80)
	v.Mu.Unlock()
	if !strings.Contains(s, "hello-pty") || code != 0 {
		t.Fatalf("code %d, screen %q", code, s)
	}
}

// An idle shell is trimmed: its working set drops to a fraction.
func TestPTYTrimsIdleShell(t *testing.T) {
	oldIdle, oldRe := ptyIdleTrim, ptyRetrim
	ptyIdleTrim, ptyRetrim = time.Second, 2*time.Second
	defer func() { ptyIdleTrim, ptyRetrim = oldIdle, oldRe }()
	p, err := StartPTY("powershell.exe -NoLogo", "", nil, 80, 24)
	if err != nil {
		t.Fatal(err)
	}
	defer p.Close()
	go func() { // the console waits for its output to be read
		buf := make([]byte, 4096)
		for {
			if _, err := p.Read(buf); err != nil {
				return
			}
		}
	}()
	ws := func() uintptr {
		var c struct {
			cb                                   uint32
			faults                               uint32
			peakWS, ws, a, b, c2, d, pagefile, e uintptr
		}
		c.cb = uint32(unsafe.Sizeof(c))
		windows.NewLazySystemDLL("psapi.dll").NewProc("GetProcessMemoryInfo").Call(uintptr(p.proc), uintptr(unsafe.Pointer(&c)), uintptr(c.cb))
		return c.ws
	}
	// started up (output came), then quiet for longer than the idle time
	var peak uintptr
	for i := 0; i < 80; i++ {
		time.Sleep(250 * time.Millisecond)
		peak = max(peak, ws())
		if peak > 20<<20 && time.Since(time.Unix(0, p.lastUse.Load())) > 5*time.Second {
			break
		}
	}
	// the trim comes on the watcher's next tick (a slow machine: a while)
	now := ws()
	for i := 0; i < 40 && now > peak/4; i++ {
		time.Sleep(250 * time.Millisecond)
		now = ws()
	}
	t.Logf("working set: peak %d MB, now %d MB", peak>>20, now>>20)
	if peak < 20<<20 || now > peak/4 {
		t.Fatalf("not trimmed: peak %d MB, now %d MB", peak>>20, now>>20)
	}
}
