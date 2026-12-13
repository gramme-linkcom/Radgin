package main

import (
	"fmt"
	"image/color"
	"strings"

	"gioui.org/layout"
	"gioui.org/unit"
	"gioui.org/widget"

	"radgin/radgix"
	"radgin/theme"
)

// ---------------------------------------------------------------- Radgix: install prompt
//
// Dropping a .rep file on Radgin (or "Radgix: 拡張パックをインストール…")
// opens this prompt: the file's name and SHA-256, the extension's details,
// the permissions it asks for, and the disclaimer. The user may paste the
// checksum the author published; a different one stops the install. Nothing
// is written until "インストール" is pressed with the box ticked.

const rgxDisclaimer = "拡張機能は第三者が作ったプログラムで、Radgin の中でそのまま動きます。" +
	"拡張機能の内容・動作・安全性・それによって生じた損害について、Radgin の開発者は一切の責任を負いません。" +
	"信頼できる配布元のものだけを入れてください。"

type rgxDialog struct {
	notice   string // a plain message (with OK) instead of the prompt
	info     radgix.PackInfo
	old      string // the installed version, when this is an update
	sum      widget.Editor
	agree    widget.Bool
	bOK, bNo widget.Clickable
	err      string
}

// rgxOffer starts the install of the pack at path ("" with Radgix off only
// shows that the feature is off).
func (u *UI) rgxOffer(path string) {
	if u.rgx == nil {
		msg := rgxDisabledMsg + "\n\n"
		if u.cfg.Radgix {
			msg += "設定は有効になっています。Radgin を再起動すると使えるようになります。"
		} else {
			msg += "設定の「Radgix（拡張機能）を有効にする」にチェックを入れて保存し、Radgin を再起動してください。"
		}
		u.rgxDlg = &rgxDialog{notice: msg}
		return
	}
	if path == "" {
		return
	}
	info, err := radgix.Inspect(path)
	if err != nil {
		u.rgxDlg = &rgxDialog{notice: "拡張パックを読めません。\n\n" + err.Error()}
		return
	}
	d := &rgxDialog{info: info}
	d.sum.SingleLine = true
	for _, it := range u.rgx.items {
		if it.Manifest.ID == info.Manifest.ID {
			d.old = it.Manifest.Version
		}
	}
	u.rgxDlg = d
}

// rgxDrop looks for a .rep among dropped files and offers to install it.
func (u *UI) rgxDrop(paths []string) bool {
	for _, p := range paths {
		if radgix.IsPack(p) {
			u.rgxOffer(p)
			return true
		}
	}
	return false
}

func (u *UI) rgxDialogView(gtx layout.Context) {
	d := u.rgxDlg
	if d.bNo.Clicked(gtx) {
		u.rgxDlg = nil
		return
	}
	typed := strings.TrimSpace(d.sum.Text())
	match := typed != "" && radgix.SumMatches(typed, d.info.SHA256)
	canInstall := d.notice == "" && d.agree.Value && (typed == "" || match)
	if d.bOK.Clicked(gtx) {
		if d.notice != "" {
			u.rgxDlg = nil
			return
		}
		if canInstall {
			u.rgxInstall(d, typed)
			return
		}
	}
	label := func(sz float32, c color.NRGBA, s string) layout.Widget {
		return func(gtx layout.Context) layout.Dimensions {
			return theme.WrapLabel(gtx, u.f.Shaper, u.f.UI, unit.Sp(sz), c, s)
		}
	}
	mono := func(s string) layout.Widget {
		return func(gtx layout.Context) layout.Dimensions {
			return theme.WrapLabel(gtx, u.f.Shaper, u.f.Mono, 11.5, theme.Fg, s)
		}
	}
	kv := func(k, v string) layout.FlexChild {
		return layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return layout.Inset{Bottom: 3}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				return layout.Flex{}.Layout(gtx,
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						d := theme.Label(gtx, u.f.Shaper, u.f.UI, 12, theme.Fg3, k)
						d.Size.X = max(d.Size.X+gtx.Dp(8), gtx.Dp(84))
						return d
					}),
					layout.Flexed(1, label(12.5, theme.Fg, v)),
				)
			})
		})
	}
	u.modal(gtx, 580, func(gtx layout.Context) layout.Dimensions {
		return layout.UniformInset(20).Layout(gtx, func(gtx layout.Context) layout.Dimensions {
			if d.notice != "" {
				return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
					layout.Rigid(label(13, theme.Fg, d.notice)),
					vspace(20),
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						return layout.Flex{Spacing: layout.SpaceStart}.Layout(gtx, layout.Rigid(func(gtx layout.Context) layout.Dimensions {
							return u.button(gtx, &d.bOK, btnOpt{kind: bkSolid, text: "OK", minW: 72})
						}))
					}),
				)
			}
			m := d.info.Manifest
			title := "拡張パックのインストール"
			if d.old != "" {
				title = fmt.Sprintf("拡張パックの更新（%s → %s）", d.old, m.Version)
			}
			rows := []layout.FlexChild{
				layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					return theme.Label(gtx, u.f.Shaper, u.f.UIBold, 14, theme.Fg, title)
				}),
				vspace(12),
				kv("ファイル名", d.info.File+fmt.Sprintf("（%.1f KB、%d ファイル）", float64(d.info.Size)/1024, d.info.Files)),
				kv("名前", m.Name+"  "+m.Version),
				kv("id", m.ID),
			}
			if m.Publisher != "" {
				rows = append(rows, kv("発行元", m.Publisher))
			}
			if m.Description != "" {
				rows = append(rows, kv("説明", m.Description))
			}
			rows = append(rows,
				vspace(8),
				layout.Rigid(label(12, theme.Fg3, "SHA-256（このファイルのチェックサム）")),
				layout.Rigid(mono(d.info.SHA256)),
				vspace(8),
				layout.Rigid(label(12, theme.Fg3, "配布元が公開しているチェックサムを貼り付けると、比較します（空でも進められます）")),
				layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					return u.field(gtx, &d.sum, fieldOpt{mono: true, size: 11.5, hint: "sha256:…"})
				}),
				layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					switch {
					case typed == "":
						return theme.Label(gtx, u.f.Shaper, u.f.UI, 12, theme.Fg3, "未入力（比較しません）")
					case match:
						return theme.Label(gtx, u.f.Shaper, u.f.UIBold, 12, theme.AC, "一致しました")
					}
					return theme.Label(gtx, u.f.Shaper, u.f.UIBold, 12, theme.WA, "一致しません。別のファイルか、改ざんされた可能性があります")
				}),
				vspace(10),
				layout.Rigid(label(12, theme.Fg3, "この拡張機能が求める権限")),
			)
			if len(m.Permissions) == 0 {
				rows = append(rows, layout.Rigid(label(12.5, theme.Fg, "なし（コマンドの登録とイベントの受け取りだけ）")))
			}
			for _, p := range m.Permissions {
				rows = append(rows, layout.Rigid(label(12.5, theme.Amber, "・"+p+"　"+radgix.Permissions[p])))
			}
			rows = append(rows,
				vspace(10),
				layout.Rigid(label(12, theme.WA, rgxDisclaimer)),
				vspace(8),
				layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					return u.checkbox(gtx, &d.agree, "上記を理解し、自分の責任でインストールします")
				}),
				layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					if d.err == "" {
						return layout.Dimensions{}
					}
					return theme.WrapLabel(gtx, u.f.Shaper, u.f.UI, 12, theme.WA, d.err)
				}),
				vspace(14),
				layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					return layout.Flex{Spacing: layout.SpaceStart}.Layout(gtx,
						layout.Rigid(func(gtx layout.Context) layout.Dimensions {
							return u.button(gtx, &d.bNo, btnOpt{text: "キャンセル"})
						}),
						hspace(6),
						layout.Rigid(func(gtx layout.Context) layout.Dimensions {
							return u.button(gtx, &d.bOK, btnOpt{kind: bkSolid, text: "インストール", minW: 96, off: !canInstall})
						}),
					)
				}),
			)
			return layout.Flex{Axis: layout.Vertical}.Layout(gtx, rows...)
		})
	})
}

// rgxInstall unpacks the pack, records what the user accepted and starts it.
func (u *UI) rgxInstall(d *rgxDialog, typedSum string) {
	m, err := radgix.Install(d.info.Path, u.rgx.store.Root, typedSum)
	if err != nil {
		d.err = err.Error()
		return
	}
	u.rgx.store.Update(m.ID, func(s *radgix.State) {
		s.Enabled = true
		s.Approved = append([]string(nil), m.Permissions...)
		s.Version, s.Sum = m.Version, d.info.SHA256
	})
	u.rgxDlg = nil
	u.rgxReload()
	u.rgx.sel = m.ID
	u.showSide(sideExt)
	u.status("拡張機能「"+m.Name+"」をインストールしました", msgGood)
}
