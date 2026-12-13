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
		u.status(tr("折り返し: オン"), msgNormal)
	} else {
		u.status(tr("折り返し: オフ"), msgNormal)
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
		u.status(tr("Markdown のライブ表示: オフ"), msgNormal)
	} else {
		u.status(tr("Markdown のライブ表示: オン"), msgNormal)
	}
}

// toggleSmoothFrames switches between drawing at most 60 frames a second
// (the default, lighter on the GPU) and at the display's own rate.
func (u *UI) toggleSmoothFrames() {
	u.cfg.SmoothFrames = !u.cfg.SmoothFrames
	if err := u.eng.SaveSettings(u.cfg); err != nil {
		u.status(err.Error(), msgBad)
	}
	if u.cfg.SmoothFrames {
		u.status(tr("滑らかな描画: オン（ディスプレイと同じ回数だけ描き直します）"), msgNormal)
	} else {
		u.status(tr("滑らかな描画: オフ（1 秒に 60 回まで。GPU の負担が軽くなります）"), msgNormal)
	}
}
