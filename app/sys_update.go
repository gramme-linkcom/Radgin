package main

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"radgin/core"
)

// ---------------------------------------------------------------- updates (through the installer)
//
// An installed Radgin has RadginSetup.exe next to it; "/update" asks
// GitHub for a newer release and offers it. At start this runs at most once
// a day with /auto (silent unless there is an update).

func setupExe() string {
	exe, err := os.Executable()
	if err != nil {
		return ""
	}
	p := filepath.Join(filepath.Dir(exe), "RadginSetup.exe")
	if _, err := os.Stat(p); err != nil {
		return ""
	}
	return p
}

func (u *UI) checkUpdate(auto bool) {
	p := setupExe()
	if p == "" {
		if !auto {
			u.status(tr("更新の確認はインストーラで入れた Radgin だけでできます"), msgNormal)
		}
		return
	}
	args := []string{"/update"}
	if auto {
		args = append(args, "/auto")
	}
	// not core.HideWindow: the setup has a window of its own (gui.go), and
	// starting it hidden would hide that window too
	c := exec.Command(p, args...)
	if err := c.Start(); err != nil {
		u.status(err.Error(), msgBad)
		return
	}
	if !auto {
		u.status(tr("更新を確認しています…"), msgNormal)
	}
}

// autoUpdateCheck runs once a day at start.
func (u *UI) autoUpdateCheck() {
	if u.cfg.NoUpdateCheck || setupExe() == "" {
		return
	}
	stamp := filepath.Join(core.ConfigDir(), "update-checked")
	if fi, err := os.Stat(stamp); err == nil && time.Since(fi.ModTime()) < 24*time.Hour {
		return
	}
	os.WriteFile(stamp, nil, 0o644)
	u.checkUpdate(true)
}

// ---------------------------------------------------------------- a check by hand (ヘルプ > 更新を確認)

const (
	releaseAPI  = "https://api.github.com/repos/gramme-linkcom/Radgin/releases/latest"
	releasePage = "https://github.com/gramme-linkcom/Radgin/releases/latest"
)

// latestTag asks GitHub for the newest release's tag ("" when there is none).
func latestTag() (string, error) {
	cl := &http.Client{Timeout: 15 * time.Second}
	req, _ := http.NewRequest("GET", releaseAPI, nil)
	req.Header.Set("Accept", "application/vnd.github+json")
	req.Header.Set("User-Agent", "Radgin")
	res, err := cl.Do(req)
	if err != nil {
		return "", err
	}
	defer res.Body.Close()
	if res.StatusCode == http.StatusNotFound {
		return "", nil
	}
	if res.StatusCode != http.StatusOK {
		return "", fmt.Errorf("GitHub: %s", res.Status)
	}
	var r struct {
		Tag string `json:"tag_name"`
	}
	if err := json.NewDecoder(io.LimitReader(res.Body, 1<<20)).Decode(&r); err != nil {
		return "", err
	}
	return r.Tag, nil
}

// newerVersion: tag (v1.2.3) is later than cur (1.2.0).
func newerVersion(tag, cur string) bool {
	parse := func(s string) []int {
		var v []int
		for _, p := range strings.Split(strings.TrimPrefix(strings.TrimSpace(s), "v"), ".") {
			n, _ := strconv.Atoi(strings.TrimFunc(p, func(r rune) bool { return r < '0' || r > '9' }))
			v = append(v, n)
		}
		return v
	}
	a, b := parse(tag), parse(cur)
	for i := range max(len(a), len(b)) {
		x, y := 0, 0
		if i < len(a) {
			x = a[i]
		}
		if i < len(b) {
			y = b[i]
		}
		if x != y {
			return x > y
		}
	}
	return false
}

// checkUpdateNow asks GitHub and says what it found. A newer version is
// installed through RadginSetup.exe when there is one, else its page opens.
func (u *UI) checkUpdateNow() {
	u.status(tr("更新を確認しています…"), msgNormal)
	go func() {
		tag, err := latestTag()
		u.post(func() {
			switch {
			case err != nil:
				u.status(tr("更新を確認できませんでした: ")+err.Error(), msgBad)
			case tag == "" || !newerVersion(tag, appVersion):
				u.status(tr("最新の版です（v")+appVersion+"）", msgGood)
			case setupExe() != "":
				u.status(trf("新しい版 %s があります。インストーラを起動します…", tag), msgGood)
				u.checkUpdate(false)
			default:
				u.status(trf("新しい版 %s があります（今は v%s）。ダウンロードのページを開きました", tag, appVersion), msgGood)
				openURL(releasePage)
			}
		})
	}()
}
