package main

import (
	"os"
	"os/exec"
	"path/filepath"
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
			u.status("更新の確認はインストーラで入れた Radgin だけでできます", msgNormal)
		}
		return
	}
	args := []string{"/update"}
	if auto {
		args = append(args, "/auto")
	}
	c := exec.Command(p, args...)
	core.HideWindow(c)
	if err := c.Start(); err != nil {
		u.status(err.Error(), msgBad)
		return
	}
	if !auto {
		u.status("更新を確認しています…", msgNormal)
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
