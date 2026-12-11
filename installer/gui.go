//go:build windows

package main

import (
	"bytes"
	_ "embed"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"os"
	"strings"
	"sync"

	"gioui.org/app"
	"gioui.org/f32"
	"gioui.org/io/pointer"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/op/clip"
	"gioui.org/op/paint"
	"gioui.org/unit"
	"gioui.org/widget"

	"radgin/theme"
)

// ---------------------------------------------------------------- the setup window
//
// A small wizard drawn as Radgin is (Gio, Radgin's colours and fonts):
// choices → progress → done. The work runs beside the window, which shows
// each step as it starts.

//go:embed payload/logo128.png
var logoPNG []byte

const (
	pgStart = iota
	pgWork
	pgDone
)

type wizard struct {
	w         *app.Window
	f         *theme.Fonts
	uninstall bool

	desktop, menu, launchNow, wipe widget.Bool
	bMain, bCancel                 widget.Clickable

	mu     sync.Mutex // the fields below are set by the work
	page   int
	step   string
	frac   float32
	err    error
	failed []string

	logo  paint.ImageOp
	logoN int

	upd *updState // set when the window is the updater
}

// updState is what the updater shows: a newer release (tag set), or only
// a note or an error on the last page.
type updState struct {
	tag, url string
	size     int64
	note     string
	err      error
}

// runGUI shows the setup (or the uninstaller) and returns when it closes.
func runGUI(uninstall bool) error {
	g := &wizard{uninstall: uninstall}
	g.desktop.Value, g.menu.Value, g.launchNow.Value = true, true, true
	if o := lastOpts(); !uninstall {
		if _, err := os.Stat(installDir()); err == nil {
			g.desktop.Value, g.menu.Value = o.desktop, o.menu // an update keeps the earlier choices
		}
	}
	title := appName + " セットアップ"
	if uninstall {
		title = appName + " のアンインストール"
	}
	return g.run(title, image.Pt(560, 400))
}

// runUpdateGUI shows the updater: the new version and a button to get it,
// or (u.note / u.err) only the result.
func runUpdateGUI(u *updState) error {
	g := &wizard{upd: u}
	if u.tag == "" {
		g.page, g.err = pgDone, u.err
	}
	return g.run(appName+" の更新", image.Pt(520, 330))
}

func (g *wizard) run(title string, sz image.Point) error {
	if m, err := png.Decode(bytes.NewReader(logoPNG)); err == nil {
		g.logo = paint.NewImageOp(m)
		g.logo.Filter = paint.FilterLinear
		g.logoN = m.Bounds().Dx()
	}
	g.f = theme.LoadFonts("", "")
	done := make(chan struct{})
	go func() {
		defer close(done)
		g.w = new(app.Window)
		g.w.Option(app.Title(title), app.Size(unit.Dp(sz.X), unit.Dp(sz.Y)),
			app.MinSize(unit.Dp(sz.X), unit.Dp(sz.Y)), app.MaxSize(unit.Dp(sz.X), unit.Dp(sz.Y)))
		var ops op.Ops
		for {
			switch e := g.w.Event().(type) {
			case app.DestroyEvent:
				return
			case app.FrameEvent:
				gtx := app.NewContext(&ops, e)
				g.layout(gtx)
				e.Frame(gtx.Ops)
			}
		}
	}()
	go func() {
		<-done
		os.Exit(0)
	}()
	app.Main()
	return nil
}

func (g *wizard) set(f func()) {
	g.mu.Lock()
	f()
	g.mu.Unlock()
	g.w.Invalidate()
}

func (g *wizard) start() {
	g.set(func() { g.page, g.step, g.frac = pgWork, "準備しています", 0 })
	step := func(s string, frac float32) { g.set(func() { g.step, g.frac = s, frac }) }
	if u := g.upd; u != nil {
		go func() {
			mb := func(n int64) string { return fmt.Sprintf("%.1f", float64(n)/1e6) }
			tmp, err := download(u.url, u.size, func(n int64) {
				f := float32(0)
				if u.size > 0 {
					f = float32(n) / float32(u.size)
				}
				step(mb(n)+" / "+mb(u.size)+" MB", f)
			})
			if err == nil {
				err = startUpdate(tmp)
			}
			g.set(func() { g.page, g.err = pgDone, err })
		}()
		return
	}
	go func() {
		var err error
		var failed []string
		if g.uninstall {
			failed, err = uninstall(g.wipe.Value, step)
		} else {
			err = install(installOpts{desktop: g.desktop.Value, menu: g.menu.Value}, step)
		}
		g.set(func() { g.page, g.err, g.failed = pgDone, err, failed })
	}()
}

func (g *wizard) layout(gtx layout.Context) {
	g.mu.Lock()
	page, step, frac, err, failed := g.page, g.step, g.frac, g.err, g.failed
	g.mu.Unlock()
	if g.bCancel.Clicked(gtx) && page == pgStart {
		os.Exit(0)
	}
	if g.bMain.Clicked(gtx) {
		switch page {
		case pgStart:
			g.start()
		case pgDone:
			if g.upd == nil && !g.uninstall && err == nil && g.launchNow.Value {
				startApp()
			}
			os.Exit(0)
		}
	}
	size := gtx.Constraints.Max
	theme.Fill(gtx, image.Rectangle{Max: size}, theme.Bg1)

	// the header: logo, name, version
	head := gtx.Dp(84)
	theme.Fill(gtx, image.Rect(0, 0, size.X, head), theme.Bg0)
	theme.Fill(gtx, image.Rect(0, head, size.X, head+1), theme.Line)
	pad := gtx.Dp(28)
	if g.logoN > 0 {
		px := gtx.Dp(44)
		k := float32(px) / float32(g.logoN)
		st := op.Offset(image.Pt(pad, (head-px)/2)).Push(gtx.Ops)
		af := op.Affine(f32.Affine2D{}.Scale(f32.Pt(0, 0), f32.Pt(k, k))).Push(gtx.Ops)
		g.logo.Add(gtx.Ops)
		paint.PaintOp{}.Add(gtx.Ops)
		af.Pop()
		st.Pop()
	}
	title := appName + " のセットアップ"
	sub := "バージョン " + version + "  ·  AtCoder 向けの軽いコードエディター"
	if g.uninstall {
		title = appName + " のアンインストール"
		sub = "このパソコンから " + appName + " を取り除きます"
	}
	if g.upd != nil {
		title = appName + " の更新"
		sub = "今の版 " + version
	}
	tx := pad + gtx.Dp(58)
	theme.At(gtx, tx, gtx.Dp(20), func(gtx layout.Context) layout.Dimensions {
		return theme.Label(gtx, g.f.Shaper, g.f.UIBold, 18, theme.Fg, title)
	})
	theme.At(gtx, tx, gtx.Dp(48), func(gtx layout.Context) layout.Dimensions {
		return theme.Label(gtx, g.f.Shaper, g.f.UI, 12, theme.Fg3, sub)
	})

	// the body
	body := image.Rect(pad, head+gtx.Dp(24), size.X-pad, size.Y-gtx.Dp(70))
	func() {
		defer op.Offset(body.Min).Push(gtx.Ops).Pop()
		gtx := gtx
		gtx.Constraints = layout.Constraints{Max: body.Size()}
		switch {
		case page == pgStart && g.upd != nil:
			g.updAskPage(gtx)
		case page == pgStart:
			g.startPage(gtx)
		case page == pgWork:
			g.workPage(gtx, step, frac)
		case page == pgDone && g.upd != nil:
			g.updDonePage(gtx, err)
		case page == pgDone:
			g.donePage(gtx, err, failed)
		}
	}()

	// the footer: the buttons at the right
	fy := size.Y - gtx.Dp(62)
	theme.Fill(gtx, image.Rect(0, fy, size.X, fy+1), theme.Line)
	label := "インストール"
	switch {
	case page == pgStart && g.uninstall:
		label = "アンインストール"
	case page == pgStart && g.upd != nil:
		label = "更新する"
	case page == pgDone && g.upd != nil && err == nil:
		label = "OK"
	case page == pgWork:
		label = "お待ちください…"
	case page == pgDone:
		label = "完了"
		if err != nil {
			label = "閉じる"
		}
	}
	bh := gtx.Dp(34)
	by := fy + (size.Y-fy-bh)/2
	x := size.X - pad
	x -= g.button(gtx, &g.bMain, label, true, page == pgWork, x, by)
	if page == pgStart {
		cancel := "キャンセル"
		if g.upd != nil {
			cancel = "あとで"
		}
		g.button(gtx, &g.bCancel, cancel, false, false, x-gtx.Dp(10), by)
	}
}

func (g *wizard) updAskPage(gtx layout.Context) {
	u := g.upd
	layout.Flex{Axis: layout.Vertical}.Layout(gtx,
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return theme.Label(gtx, g.f.Shaper, g.f.UIBold, 16, theme.Fg, "新しい版 "+u.tag+" があります")
		}),
		layout.Rigid(layout.Spacer{Height: 12}.Layout),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return g.text(gtx, fmt.Sprintf("%.1f MB をダウンロードします。%s を閉じると更新が始まり、終わると自動で起動し直します。",
				float64(u.size)/1e6, appName), theme.Fg2)
		}),
	)
}

func (g *wizard) updDonePage(gtx layout.Context, err error) {
	head, col, text := "ダウンロードしました", theme.AC,
		appName+" を閉じると更新が始まります。終わると自動で起動し直します。"
	switch {
	case err != nil:
		head, col, text = "うまくいきませんでした", theme.WA, err.Error()
	case g.upd.note != "":
		head, col, text = "更新はありません", theme.AC, g.upd.note
	}
	layout.Flex{Axis: layout.Vertical}.Layout(gtx,
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return theme.Label(gtx, g.f.Shaper, g.f.UIBold, 15, col, head)
		}),
		layout.Rigid(layout.Spacer{Height: 12}.Layout),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions { return g.text(gtx, text, theme.Fg2) }),
	)
}

// button draws a button ending at x (right edge); its width is returned.
func (g *wizard) button(gtx layout.Context, c *widget.Clickable, text string, primary, off bool, right, y int) int {
	m := op.Record(gtx.Ops)
	d := theme.Label(gtx, g.f.Shaper, g.f.UIBold, 13, theme.Fg, text)
	m.Stop()
	w, h := max(d.Size.X+gtx.Dp(36), gtx.Dp(104)), gtx.Dp(34)
	defer op.Offset(image.Pt(right-w, y)).Push(gtx.Ops).Pop()
	if off {
		gtx = gtx.Disabled()
	}
	gtx.Constraints = layout.Exact(image.Pt(w, h))
	c.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
		bg, fg := theme.Bg3, theme.Fg
		if primary {
			bg, fg = theme.Amber, theme.Ink
		}
		if c.Hovered() && !off {
			bg = lighten(bg)
		}
		if off {
			bg, fg = theme.Bg3, theme.Fg3
		}
		r := image.Rect(0, 0, w, h)
		theme.FillRound(gtx, r, gtx.Dp(5), bg)
		if !primary {
			theme.StrokeRound(gtx, r, gtx.Dp(5), 1, theme.Line2)
		}
		pointer.CursorPointer.Add(gtx.Ops)
		theme.At(gtx, (w-d.Size.X)/2, (h-d.Size.Y)/2, func(gtx layout.Context) layout.Dimensions {
			return theme.Label(gtx, g.f.Shaper, g.f.UIBold, 13, fg, text)
		})
		return layout.Dimensions{Size: r.Size()}
	})
	return w
}

func lighten(c color.NRGBA) color.NRGBA {
	up := func(v uint8) uint8 { return uint8(min(255, int(v)+22)) }
	return color.NRGBA{R: up(c.R), G: up(c.G), B: up(c.B), A: c.A}
}

// check draws a checkbox with its label.
func (g *wizard) check(gtx layout.Context, b *widget.Bool, text, note string) layout.Dimensions {
	return b.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
		s := gtx.Dp(18)
		r := image.Rect(0, gtx.Dp(1), s, gtx.Dp(1)+s)
		if b.Value {
			theme.FillRound(gtx, r, gtx.Dp(4), theme.Amber)
			theme.StrokePath(gtx, theme.Ink, float32(gtx.Dp(2)), func(p *clip.Path) {
				fs := float32(s)
				y0 := float32(r.Min.Y)
				p.MoveTo(f32.Pt(fs*0.24, y0+fs*0.52))
				p.LineTo(f32.Pt(fs*0.43, y0+fs*0.72))
				p.LineTo(f32.Pt(fs*0.78, y0+fs*0.30))
			})
		} else {
			theme.StrokeRound(gtx, r, gtx.Dp(4), float32(gtx.Dp(1))*1.4, theme.Fg3)
		}
		if b.Hovered() {
			theme.StrokeRound(gtx, r.Inset(-gtx.Dp(2)), gtx.Dp(5), 1, theme.Alpha(theme.Amber, 0x80))
		}
		pointer.CursorPointer.Add(gtx.Ops)
		x := s + gtx.Dp(12)
		d := theme.At(gtx, x, 0, func(gtx layout.Context) layout.Dimensions {
			return theme.Label(gtx, g.f.Shaper, g.f.UI, 14, theme.Fg, text)
		})
		hgt := max(d.Size.Y, s+gtx.Dp(2))
		if note != "" {
			n := theme.At(gtx, x, hgt+gtx.Dp(2), func(gtx layout.Context) layout.Dimensions {
				gtx.Constraints.Max.X -= x
				return theme.WrapLabel(gtx, g.f.Shaper, g.f.UI, 11.5, theme.Fg3, note)
			})
			hgt += gtx.Dp(2) + n.Size.Y
		}
		return layout.Dimensions{Size: image.Pt(gtx.Constraints.Max.X, hgt)}
	})
}

func (g *wizard) text(gtx layout.Context, s string, c color.NRGBA) layout.Dimensions {
	return theme.WrapLabel(gtx, g.f.Shaper, g.f.UI, 13, c, s)
}

func (g *wizard) startPage(gtx layout.Context) {
	gap := layout.Spacer{Height: 16}
	if g.uninstall {
		layout.Flex{Axis: layout.Vertical}.Layout(gtx,
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				return g.text(gtx, "アプリ、ショートカット、右クリックメニュー、「インストールされているアプリ」への登録を削除します。", theme.Fg2)
			}),
			layout.Rigid(layout.Spacer{Height: 22}.Layout),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				return g.check(gtx, &g.wipe, "設定やデータも消す（完全アンインストール）",
					"設定、保存した問題、履歴、キャッシュなどをすべて消します。チェックしなければ残るので、入れ直したときにそのまま使えます。")
			}),
		)
		return
	}
	layout.Flex{Axis: layout.Vertical}.Layout(gtx,
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return g.text(gtx, "インストール先: "+installDir(), theme.Fg2)
		}),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return g.text(gtx, "管理者の権限は要りません。スタートメニューには必ず追加されます。", theme.Fg3)
		}),
		layout.Rigid(layout.Spacer{Height: 22}.Layout),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return g.check(gtx, &g.desktop, "デスクトップにショートカットを作る", "")
		}),
		layout.Rigid(gap.Layout),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return g.check(gtx, &g.menu, "右クリックメニューに「Radgin で開く」を追加する",
				menuNote())
		}),
	)
}

func (g *wizard) workPage(gtx layout.Context, step string, frac float32) {
	w := gtx.Constraints.Max.X
	what := "インストールしています…"
	if g.uninstall {
		what = "アンインストールしています…"
	}
	if g.upd != nil {
		what = "ダウンロードしています…"
	}
	theme.At(gtx, 0, gtx.Dp(10), func(gtx layout.Context) layout.Dimensions {
		return theme.Label(gtx, g.f.Shaper, g.f.UIBold, 15, theme.Fg, what)
	})
	y := gtx.Dp(50)
	bar := image.Rect(0, y, w, y+gtx.Dp(8))
	theme.FillRound(gtx, bar, gtx.Dp(4), theme.Bg3)
	fill := bar
	fill.Max.X = bar.Min.X + max(int(float32(bar.Dx())*frac), gtx.Dp(8))
	theme.FillRound(gtx, fill, gtx.Dp(4), theme.Amber)
	theme.At(gtx, 0, y+gtx.Dp(20), func(gtx layout.Context) layout.Dimensions {
		return theme.Label(gtx, g.f.Shaper, g.f.UI, 12.5, theme.Fg2, step)
	})
}

func (g *wizard) donePage(gtx layout.Context, err error, failed []string) {
	if err != nil {
		layout.Flex{Axis: layout.Vertical}.Layout(gtx,
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				return theme.Label(gtx, g.f.Shaper, g.f.UIBold, 15, theme.WA, "うまくいきませんでした")
			}),
			layout.Rigid(layout.Spacer{Height: 12}.Layout),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions { return g.text(gtx, err.Error(), theme.Fg2) }),
		)
		return
	}
	if g.uninstall {
		msg := appName + " をアンインストールしました。"
		if g.wipe.Value {
			msg = appName + " と、その設定・データをすべて削除しました。"
		}
		ch := []layout.FlexChild{
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				return theme.Label(gtx, g.f.Shaper, g.f.UIBold, 15, theme.AC, "完了しました")
			}),
			layout.Rigid(layout.Spacer{Height: 12}.Layout),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions { return g.text(gtx, msg, theme.Fg2) }),
		}
		if len(failed) > 0 {
			ch = append(ch, layout.Rigid(layout.Spacer{Height: 12}.Layout),
				layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					return g.text(gtx, "使用中で消せなかったもの（再起動のあとで手で消してください）:\n"+strings.Join(failed, "\n"), theme.TLE)
				}))
		}
		layout.Flex{Axis: layout.Vertical}.Layout(gtx, ch...)
		return
	}
	layout.Flex{Axis: layout.Vertical}.Layout(gtx,
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return theme.Label(gtx, g.f.Shaper, g.f.UIBold, 15, theme.AC, "インストールしました")
		}),
		layout.Rigid(layout.Spacer{Height: 12}.Layout),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return g.text(gtx, "スタートメニューの「"+appName+"」から起動できます。", theme.Fg2)
		}),
		layout.Rigid(layout.Spacer{Height: 22}.Layout),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return g.check(gtx, &g.launchNow, appName+" を起動する", "")
		}),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			if len(notes) == 0 {
				return layout.Dimensions{}
			}
			gtx.Constraints.Min.Y = 0
			return layout.Inset{Top: 16}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				return g.text(gtx, strings.Join(notes, "\n"), theme.TLE)
			})
		}),
	)
}

func menuNote() string {
	if hasModernMenu() {
		return "エクスプローラーでファイルやフォルダーを右クリックしたときに出ます。Windows 11 の最初のメニューに出すため、初めてのときだけ管理者の確認（Radgin の証明書を信頼する）が出ます。"
	}
	return "エクスプローラーでファイルやフォルダーを右クリックしたときに出ます（Windows 11 では「その他のオプションを確認」の中）。"
}
