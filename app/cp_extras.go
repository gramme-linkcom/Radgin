package main

import (
	"fmt"
	"image/color"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"gioui.org/layout"
	"gioui.org/widget"

	"radgin/core"
	"radgin/theme"
)

// ---------------------------------------------------------------- AtCoder extras: difficulty, editorial, weak problems, hints, generators, ACL

type cpExtras struct {
	bEditorial, bWeak widget.Clickable
	diffOf            string // the task the difficulty is for
	diff              int
	diffOK            bool
	weak              bool
	hintOf            string
	hint              string
}

// problemExtras works out what the header shows for p (once per problem).
func (u *UI) problemExtras(p *Problem) {
	x := &u.cpx
	if x.diffOf == p.URL {
		return
	}
	x.diffOf, x.diffOK, x.weak = p.URL, false, core.IsWeak(p.URL)
	var text strings.Builder
	for _, b := range p.Statement {
		text.WriteString(core.PlainText(b.Spans))
		text.WriteByte('\n')
	}
	x.hint = core.ComplexityHint(text.String(), p.TimeLimitMs)
	url := p.URL
	go func() {
		d, ok := core.Difficulty(core.TaskID(url))
		u.post(func() {
			if x.diffOf == url {
				x.diff, x.diffOK = d, ok
			}
		})
	}()
}

func diffColor(d int) color.NRGBA {
	cols := []uint32{0x808080, 0x8b5a2b, 0x3fa34d, 0x3cc4c4, 0x4a7bf7, 0xc8c832, 0xf09030, 0xe8413c}
	return theme.RGB(cols[min(max(d/400, 0), len(cols)-1)])
}

// problemMeta is the line under the title: difficulty, hint, editorial,
// and the weak-problem record.
func (u *UI) problemMeta(gtx layout.Context, p *Problem) layout.Dimensions {
	x := &u.cpx
	u.problemExtras(p)
	if x.bEditorial.Clicked(gtx) {
		if c := contestOf(p.URL); c != "" {
			openURL("https://atcoder.jp/contests/" + c + "/tasks/" + core.TaskID(p.URL) + "/editorial")
		}
	}
	if x.bWeak.Clicked(gtx) {
		x.weak = core.ToggleWeak(core.Weak{Title: p.Title, URL: p.URL, Diff: x.diff, At: time.Now()})
		if x.weak {
			u.status(tr("苦手な問題に記録しました（コマンドパレットの「AtCoder: 苦手な問題」で見られます）"), msgGood)
		}
	}
	weakText := tr("☆ 苦手に記録")
	if x.weak {
		weakText = tr("★ 苦手に記録済み")
	}
	return layout.Inset{Top: 4}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
		return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				return layout.Flex{Alignment: layout.Middle}.Layout(gtx,
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						if !x.diffOK {
							return layout.Dimensions{}
						}
						return theme.Label(gtx, u.f.Shaper, u.f.UIBold, 12, diffColor(x.diff), fmt.Sprintf("● Diff %d（%s）  ", x.diff, core.ColorOf(x.diff)))
					}),
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						return u.button(gtx, &x.bEditorial, btnOpt{text: tr("解説"), icon: theme.IconExt, iconPx: 12, textSz: 11.5, iconRight: true})
					}),
					hspace(6),
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						return u.button(gtx, &x.bWeak, btnOpt{text: weakText, textSz: 11.5})
					}),
				)
			}),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				if x.hint == "" {
					return layout.Dimensions{}
				}
				return layout.Inset{Top: 4}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
					return theme.WrapLabel(gtx, u.f.Shaper, u.f.UI, 11.5, theme.Fg3, tr("計算量の目安: ")+x.hint)
				})
			}),
		)
	})
}

// weakItems lists the record for the palette.
func (u *UI) weakItems() []palItem {
	var out []palItem
	for _, w := range core.LoadWeak() {
		w := w
		d := w.At.Format("2006-01-02")
		if w.Diff > 0 {
			d = fmt.Sprintf("Diff %d ・ %s", w.Diff, d)
		}
		out = append(out, palItem{label: w.Title, detail: d, run: func(layout.Context) { openURL(w.URL) }})
	}
	return out
}

// ---------------------------------------------------------------- ACL expansion

var aclInclude = regexp.MustCompile(`(?m)^\s*#\s*include\s*[<"](atcoder/[^>"]+)[>"]\s*$`)

// aclDir finds the AtCoder Library: the -I folders in the build flags
// that have an atcoder folder.
func (u *UI) aclDir() string {
	for _, f := range strings.Fields(u.cfg.Flags) {
		if d, ok := strings.CutPrefix(f, "-I"); ok && d != "" {
			if st, err := os.Stat(filepath.Join(d, "atcoder")); err == nil && st.IsDir() {
				return d
			}
		}
	}
	return ""
}

// expandACL puts the ACL headers the code includes into the code (each
// once), so it can be sent to judges that do not have the library.
func expandACL(code, dir string) (string, int, error) {
	done := map[string]bool{}
	n := 0
	var expand func(src string) (string, error)
	expand = func(src string) (string, error) {
		var err error
		out := aclInclude.ReplaceAllStringFunc(src, func(line string) string {
			name := aclInclude.FindStringSubmatch(line)[1]
			if done[name] || err != nil {
				return ""
			}
			done[name] = true
			b, e := os.ReadFile(filepath.Join(dir, filepath.FromSlash(name)))
			if e != nil {
				err = e
				return line
			}
			n++
			inner, e := expand(string(b))
			if e != nil {
				err = e
			}
			return "// ---- " + name + "\n" + inner + "\n// ---- end " + name
		})
		return out, err
	}
	out, err := expand(code)
	return out, n, err
}
