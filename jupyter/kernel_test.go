package jupyter

import (
	"os"
	"strings"
	"sync"
	"testing"
	"time"
)

// RADGIN_TEST_PY=path\to\python.exe (with ipykernel) runs this.
func TestKernelExecute(t *testing.T) {
	py := os.Getenv("RADGIN_TEST_PY")
	if py == "" {
		t.Skip("RADGIN_TEST_PY not set")
	}
	k, err := StartKernel([]string{py, "-m", "ipykernel_launcher", "-f", "{connection_file}"}, nil, "", t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer k.Kill()
	run := func(code string) (string, int) {
		var mu sync.Mutex
		var out strings.Builder
		count := 0
		done := make(chan struct{})
		k.Execute(code, func(m *Msg) {
			mu.Lock()
			defer mu.Unlock()
			switch m.MsgType() {
			case "stream":
				out.WriteString(m.Content["text"].(string))
			case "execute_result":
				out.WriteString(m.Content["data"].(map[string]any)["text/plain"].(string))
			case "error":
				out.WriteString("ERR:" + m.Content["ename"].(string))
			case "execute_reply":
				if c, ok := m.Content["execution_count"].(float64); ok {
					count = int(c)
				}
			}
		}, func() { close(done) })
		select {
		case <-done:
		case <-time.After(20 * time.Second):
			t.Fatal("timeout running " + code)
		}
		mu.Lock()
		defer mu.Unlock()
		return out.String(), count
	}
	if s, c := run("x = 21\nprint('hi')\nx*2"); s != "hi\n42" || c != 1 {
		t.Fatalf("got %q count %d", s, c)
	}
	if s, _ := run("1/0"); s != "ERR:ZeroDivisionError" {
		t.Fatalf("got %q", s)
	}
	// interrupt a long loop
	go func() { time.Sleep(1500 * time.Millisecond); k.Interrupt() }()
	if s, _ := run("import time\nfor i in range(100): time.sleep(0.1)"); s != "ERR:KeyboardInterrupt" {
		t.Fatalf("interrupt: %q", s)
	}
}
