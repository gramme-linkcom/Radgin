package main

import (
	"encoding/binary"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"time"
)

// ---------------------------------------------------------------- Discord
//
// Rich Presence: shows the open file in the user's Discord profile. Discord
// listens on a local pipe (discord-ipc-0..9); a message is an 8-byte header
// (opcode, length, little-endian) and JSON. Nothing is sent anywhere else,
// and when Discord is not running nothing happens.

const discordAppID = "1579505128497742015"

type presence struct {
	details, state string
	icon, iconText string // the language picture (discordIcons) and its label
	off            bool
}

// The language pictures come from vscord's icon set (MIT), pinned to one
// commit on jsDelivr; Discord fetches them itself. Radgin's own logo is the
// app's "radgin" asset, shown small in the corner beside a language.
const discordIconBase = "https://cdn.jsdelivr.net/gh/leonardssh/vscord@1807e6d0e0c63adf4019d9a4d654cd3742ab559b/assets/icons/"

var discordIcons = map[string]string{
	"C++": "cpp", "C": "c", "Go": "go", "Python": "python", "JavaScript": "js", "TypeScript": "ts",
	"C#": "csharp", "Java": "java", "Kotlin": "kotlin", "Rust": "rust", "HTML": "html", "XML": "xml",
	"CSS": "css", "JSON": "json", "YAML": "yaml", "TOML": "toml", "Shell": "shell", "PowerShell": "powershell",
	"Batch": "bat", "SQL": "sql", "Markdown": "markdown", "テキスト": "text", "Jupyter": "jupyter",
}

// activity is what Discord shows for p, laid out as VS Code's presence: the
// language large with Radgin small in its corner, the file, the folder and
// the time since start.
func (p presence) activity(start int64) map[string]any {
	assets := map[string]any{"large_image": "radgin", "large_text": "Radgin"}
	if p.icon != "" {
		assets = map[string]any{
			"large_image": discordIconBase + p.icon + ".png", "large_text": p.iconText,
			"small_image": "radgin", "small_text": "Radgin",
		}
	}
	act := map[string]any{"details": p.details, "timestamps": map[string]any{"start": start}, "assets": assets}
	if p.state != "" {
		act["state"] = p.state
	}
	return act
}

type discordRPC struct {
	ch    chan presence
	start int64 // unix seconds Radgin started: the "elapsed" time
}

func newDiscordRPC() *discordRPC {
	d := &discordRPC{ch: make(chan presence, 1), start: time.Now().Unix()}
	go d.run()
	return d
}

// set asks for p to be shown; it never blocks (only the newest counts).
func (d *discordRPC) set(p presence) {
	select {
	case <-d.ch:
	default:
	}
	d.ch <- p
}

func (d *discordRPC) run() {
	var conn io.ReadWriteCloser
	var want presence
	have, sent := false, false
	retry := time.NewTicker(20 * time.Second)
	defer retry.Stop()
	for {
		select {
		case p := <-d.ch:
			want, have, sent = p, true, false
		case <-retry.C:
		}
		if !have {
			continue
		}
		if want.off {
			if conn != nil {
				conn.Close() // Discord clears the activity when we leave
				conn = nil
			}
			continue
		}
		if conn == nil {
			c, err := dialDiscord()
			if err != nil {
				continue // Discord not running; try again later
			}
			if discordWrite(c, 0, map[string]any{"v": 1, "client_id": discordAppID}) != nil {
				c.Close()
				continue
			}
			// replies are read in turn, not by a reader left waiting: on
			// Windows a waiting read on the pipe blocks every write
			if discordRead(c) != nil {
				c.Close()
				continue
			}
			conn, sent = c, false
		}
		if sent {
			continue
		}
		msg := map[string]any{
			"cmd":   "SET_ACTIVITY",
			"args":  map[string]any{"pid": os.Getpid(), "activity": want.activity(d.start)},
			"nonce": fmt.Sprint(time.Now().UnixNano()),
		}
		if discordWrite(conn, 1, msg) != nil || discordRead(conn) != nil {
			conn.Close()
			conn = nil // reconnect on the next tick
			continue
		}
		sent = true
	}
}

// discordRead reads one message and drops it.
func discordRead(r io.Reader) error {
	h := make([]byte, 8)
	if _, err := io.ReadFull(r, h); err != nil {
		return err
	}
	_, err := io.CopyN(io.Discard, r, int64(binary.LittleEndian.Uint32(h[4:])))
	return err
}

func discordWrite(w io.Writer, op uint32, v any) error {
	b, err := json.Marshal(v)
	if err != nil {
		return err
	}
	h := make([]byte, 8, 8+len(b))
	binary.LittleEndian.PutUint32(h, op)
	binary.LittleEndian.PutUint32(h[4:], uint32(len(b)))
	_, err = w.Write(append(h, b...))
	return err
}

// presenceNow is what Discord should show now.
func (u *UI) presenceNow() presence {
	p := presence{off: u.cfg.NoDiscord}
	if !p.off {
		if u.mode == modeGen {
			p.details = tr("ファイルを選んでいます")
			if t := u.curTab(); t != nil {
				p.details = trf("%s を編集中", t.name())
				p.iconText = t.ed.Language().Name
				if t.nb != nil {
					p.iconText = "Jupyter"
				}
				if p.icon = discordIcons[p.iconText]; p.icon == "" {
					p.icon = "text"
				}
			}
			if u.gen.root != "" {
				p.state = tr("ワークスペース: ") + filepath.Base(u.gen.root)
			}
		} else {
			p.details = tr("競プロ")
			if pr := u.S.Problem; pr != nil && pr.Title != "" {
				p.details = tr("競プロ: ") + pr.Title
			}
			p.state, p.icon, p.iconText = "AtCoder", "cpp", "C++"
		}
	}
	return p
}

// syncDiscord tells Discord what is open, when that changed.
func (u *UI) syncDiscord() {
	p := u.presenceNow()
	if p == u.lastPresence {
		return
	}
	u.lastPresence = p
	if u.discord == nil {
		if p.off {
			return
		}
		u.discord = newDiscordRPC()
	}
	u.discord.set(p)
}
