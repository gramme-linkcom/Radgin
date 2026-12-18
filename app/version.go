package main

import (
	"fmt"
	"io"
	"os"
	"runtime"
	"runtime/debug"
	"strings"

	"gioui.org/io/clipboard"
	"gioui.org/layout"
	"gioui.org/widget"

	"radgin/core"
	"radgin/theme"
)

// ---------------------------------------------------------------- version

// appVersion is the release number (also in winres/app.rc).
const appVersion = "0.10.21"

// buildDate can be set with -ldflags "-X main.buildDate=2026-12-07";
// otherwise the exe's modification time is shown.
var buildDate = ""

type aboutDlg struct {
	open                   bool
	bClose, bCopy, bUpdate widget.Clickable
}

// versionLines are the rows of the version dialog: label, value.
func versionLines() [][2]string {
	date := buildDate
	if date == "" {
		if exe, err := os.Executable(); err == nil {
			if fi, err := os.Stat(exe); err == nil {
				date = fi.ModTime().Format("2006-01-02 15:04")
			}
		}
	}
	gio := "?"
	if bi, ok := debug.ReadBuildInfo(); ok {
		for _, d := range bi.Deps {
			if d.Path == "gioui.org" {
				gio = d.Version
			}
		}
	}
	return [][2]string{
		{tr("バージョン"), appVersion},
		{tr("ビルド日時"), date},
		{"Go", runtime.Version()},
		{"Gio", gio},
		{"OS", runtime.GOOS + "/" + runtime.GOARCH},
		{tr("設定フォルダ"), core.ConfigDir()},
	}
}

func (u *UI) aboutDialog(gtx layout.Context) {
	a := &u.about
	if a.bClose.Clicked(gtx) {
		a.open = false
		return
	}
	if a.bUpdate.Clicked(gtx) {
		u.checkUpdateNow()
	}
	lines := versionLines()
	if a.bCopy.Clicked(gtx) {
		var sb strings.Builder
		sb.WriteString("Radgin\n")
		for _, l := range lines {
			fmt.Fprintf(&sb, "%s: %s\n", l[0], l[1])
		}
		gtx.Execute(clipboard.WriteCmd{Type: "application/text", Data: io.NopCloser(strings.NewReader(sb.String()))})
		u.status(tr("バージョン情報をコピーしました"), msgGood)
	}
	u.modal(gtx, 480, func(gtx layout.Context) layout.Dimensions {
		return layout.UniformInset(26).Layout(gtx, func(gtx layout.Context) layout.Dimensions {
			rows := []layout.FlexChild{
				layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					return layout.Flex{Alignment: layout.Middle}.Layout(gtx,
						layout.Rigid(func(gtx layout.Context) layout.Dimensions { return logoSized(gtx, gtx.Dp(44)) }),
						hspace(12),
						layout.Rigid(func(gtx layout.Context) layout.Dimensions {
							return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
								layout.Rigid(func(gtx layout.Context) layout.Dimensions {
									return theme.Label(gtx, u.f.Shaper, u.f.UIBold, 18, theme.Fg, "Radgin")
								}),
								layout.Rigid(func(gtx layout.Context) layout.Dimensions {
									return theme.Label(gtx, u.f.Shaper, u.f.UI, 12, theme.Fg3, tr("競プロ & 汎用エディタ  ·  v")+appVersion)
								}),
							)
						}),
					)
				}),
				vspace(20),
			}
			for _, l := range lines {
				l := l
				rows = append(rows, layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					return layout.Inset{Top: 5, Bottom: 5}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
						return layout.Flex{}.Layout(gtx,
							layout.Rigid(func(gtx layout.Context) layout.Dimensions {
								d := theme.Label(gtx, u.f.Shaper, u.f.UI, 12.5, theme.Fg3, l[0])
								d.Size.X = max(d.Size.X+gtx.Dp(20), gtx.Dp(110))
								return d
							}),
							layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
								return theme.WrapLabel(gtx, u.f.Shaper, u.f.Mono, 12, theme.Fg, l[1])
							}),
						)
					})
				}))
			}
			rows = append(rows, vspace(24), layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				return layout.Flex{Spacing: layout.SpaceStart}.Layout(gtx,
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						return u.button(gtx, &a.bUpdate, btnOpt{text: tr("更新を確認"), minW: 72})
					}),
					hspace(8),
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						return u.button(gtx, &a.bCopy, btnOpt{text: tr("コピー"), minW: 72})
					}),
					hspace(8),
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						return u.button(gtx, &a.bClose, btnOpt{kind: bkSolid, text: tr("閉じる"), minW: 72})
					}),
				)
			}))
			return layout.Flex{Axis: layout.Vertical}.Layout(gtx, rows...)
		})
	})
}
