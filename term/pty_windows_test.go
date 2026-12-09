package term

import (
	"strings"
	"testing"
	"time"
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
