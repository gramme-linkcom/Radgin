package main

import (
	"os"

	"radgin/winassoc"
)

// setDefaultApp makes Radgin a choice for opening code files in Windows and
// opens the settings page where the user picks it. Windows keeps the real
// default behind a hash that only its own settings page writes, so a program
// cannot set it for the user.
func (u *UI) setDefaultApp() {
	exe, err := os.Executable()
	if err != nil {
		u.status("Radgin の場所がわかりません: "+err.Error(), msgBad)
		return
	}
	if err := winassoc.Register(winassoc.Software, exe); err != nil {
		u.status("ファイルの種類を登録できませんでした: "+err.Error(), msgBad)
		return
	}
	winassoc.OpenDefaultApps()
	u.status("Windows の設定が開きました。コードの種類ごとに Radgin を選んでください", msgNormal)
}
