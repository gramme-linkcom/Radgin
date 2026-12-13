package main

import (
	"bufio"
	"os"
	"path/filepath"
	"strings"

	"gioui.org/layout"
)

// ---------------------------------------------------------------- SSH: terminals on other machines, and their Jupyter through a tunnel

// sshHosts lists the hosts of ~/.ssh/config and the ones used before.
func (u *UI) sshHosts() []string {
	seen := map[string]bool{}
	var out []string
	add := func(h string) {
		if h != "" && !seen[h] && !strings.ContainsAny(h, "*?!") {
			seen[h] = true
			out = append(out, h)
		}
	}
	if u.S != nil {
		for _, h := range u.S.SSHHosts {
			add(h)
		}
	}
	home, _ := os.UserHomeDir()
	if f, err := os.Open(filepath.Join(home, ".ssh", "config")); err == nil {
		sc := bufio.NewScanner(f)
		for sc.Scan() {
			fs := strings.Fields(sc.Text())
			if len(fs) >= 2 && strings.EqualFold(fs[0], "Host") {
				for _, h := range fs[1:] {
					add(h)
				}
			}
		}
		f.Close()
	}
	return out
}

func (u *UI) rememberHost(h string) {
	out := []string{h}
	for _, x := range u.S.SSHHosts {
		if x != h && len(out) < 10 {
			out = append(out, x)
		}
	}
	u.S.SSHHosts = out
	u.stateDirty = true
}

// sshHostOK keeps what goes to the shell to a host name (user@host,
// host:port is not ssh syntax, but -p is not offered here either).
func sshHostOK(h string) bool {
	if h == "" || strings.HasPrefix(h, "-") {
		return false
	}
	for _, r := range h {
		if !(r == '@' || r == '.' || r == '-' || r == '_' || r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9') {
			return false
		}
	}
	return true
}

// runInNewTerminal opens a terminal tab and runs cmd in it.
func (u *UI) runInNewTerminal(cmd string) {
	if u.newTerminal("") == nil {
		return
	}
	u.runInTerminal(cmd)
}

func (u *UI) sshConnect(h string) {
	if !sshHostOK(h) {
		u.status(tr("ホスト名に使えない文字があります: ")+h, msgBad)
		return
	}
	u.rememberHost(h)
	u.runInNewTerminal("ssh " + h)
}

// sshJupyter forwards the host's port 8888 here, then asks for the
// server's URL (with localhost) to start a remote kernel.
func (u *UI) sshJupyter(h string) {
	if !sshHostOK(h) {
		u.status(tr("ホスト名に使えない文字があります: ")+h, msgBad)
		return
	}
	u.rememberHost(h)
	u.runInNewTerminal("ssh -N -L 8888:localhost:8888 " + h)
	u.status(tr("ポート転送を始めました。リモートで jupyter lab を起動し、Notebook のカーネル選択で「リモートの Jupyter サーバーに接続…」から http://localhost:8888/?token=… を入れてください"), msgNormal)
}

// sshCommands are the palette's SSH commands.
func (u *UI) sshCommands() []palItem {
	var out []palItem
	out = append(out, palItem{label: tr("SSH: ホストに接続（ターミナル）…"), run: func(layout.Context) {
		u.askText(tr("接続先（ユーザー@ホスト、または ~/.ssh/config の Host 名）"), "", u.sshConnect)
	}})
	out = append(out, palItem{label: tr("SSH: リモートの Jupyter をポート転送で使う…"), run: func(layout.Context) {
		u.askText(tr("Jupyter を動かすホスト（ユーザー@ホスト）"), "", u.sshJupyter)
	}})
	for _, h := range u.sshHosts() {
		h := h
		out = append(out, palItem{label: trf("SSH: %s に接続", h), run: func(layout.Context) { u.sshConnect(h) }})
	}
	return out
}
