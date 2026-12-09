package main

import (
	"os"
	"os/exec"
	"testing"
)

func TestLooksLikePrompt(t *testing.T) {
	for s, want := range map[string]bool{`PS C:\work> `: true, "user@host:~$ ": true, `C:\x>`: true, "Epoch 3/10 loss 0.12": false, "": false} {
		if looksLikePrompt(s) != want {
			t.Errorf("%q", s)
		}
	}
}

// RADGIN_TOAST=1 shows a real notification.
func TestToast(t *testing.T) {
	if os.Getenv("RADGIN_TOAST") == "" {
		t.Skip()
	}
	c := exec.Command("powershell", "-NoProfile", "-NonInteractive", "-Command", toastScript)
	c.Env = append(os.Environ(), "RADGIN_TOAST_TITLE=Radgin: テスト", "RADGIN_TOAST_BODY=通知のテストです")
	if out, err := c.CombinedOutput(); err != nil || len(out) > 0 {
		t.Fatalf("%v %s", err, out)
	}
}

func TestShellQuote(t *testing.T) {
	cases := []struct{ shell, p, want string }{
		{`C:\Windows\System32\WindowsPowerShell\v1.0\powershell.exe`, `C:\work\a.py`, `C:\work\a.py`},
		{"powershell.exe", `C:\my work\it's.py`, `'C:\my work\it''s.py'`},
		{"cmd.exe", `C:\my work\a.py`, `"C:\my work\a.py"`},
		{"bash.exe", `/home/me/it's`, `'/home/me/it'\''s'`},
	}
	for _, c := range cases {
		if got := shellQuote(c.shell, c.p); got != c.want {
			t.Errorf("%s %q: %q", c.shell, c.p, got)
		}
	}
}
