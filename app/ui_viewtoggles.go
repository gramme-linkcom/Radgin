package main

// ---------------------------------------------------------------- 表示 > 折り返し / Markdown のライブ表示

// toggleWrap turns soft wrap (表示 > 折り返し) on or off, and keeps it.
func (u *UI) toggleWrap() {
	u.cfg.WordWrap = !u.cfg.WordWrap
	u.sWrap.Value = u.cfg.WordWrap
	if err := u.eng.SaveSettings(u.cfg); err != nil {
		u.status(err.Error(), msgBad)
	}
	if u.cfg.WordWrap {
		u.status("折り返し: オン", msgNormal)
	} else {
		u.status("折り返し: オフ", msgNormal)
	}
}

// toggleLiveMD turns the live Markdown display on or off, and keeps it.
func (u *UI) toggleLiveMD() {
	u.cfg.NoLiveMarkdown = !u.cfg.NoLiveMarkdown
	u.sLiveMD.Value = !u.cfg.NoLiveMarkdown
	if err := u.eng.SaveSettings(u.cfg); err != nil {
		u.status(err.Error(), msgBad)
	}
	if u.cfg.NoLiveMarkdown {
		u.status("Markdown のライブ表示: オフ", msgNormal)
	} else {
		u.status("Markdown のライブ表示: オン", msgNormal)
	}
}
