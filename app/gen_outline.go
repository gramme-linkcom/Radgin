package main

import (
	"image"
	"image/color"
	"path/filepath"
	"strings"

	"gioui.org/io/pointer"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/op/clip"
	"gioui.org/widget"

	"radgin/editor"
	"radgin/theme"
)

// ---------------------------------------------------------------- outline, breadcrumbs, "@" in the palette

type outlineUI struct {
	list   layout.List
	rows   []widget.Clickable
	crumbs [8]widget.Clickable
}

// textTab is the current tab when it shows code (not a notebook, binary
// or data file).
func (u *UI) textTab() *genTab {
	t := u.curTab()
	if t == nil || t.nb != nil || t.hex != nil || t.data != nil || t.pdf != nil {
		return nil
	}
	return t
}

func kindColor(kind string) color.NRGBA {
	switch kind {
	case "クラス", "構造体", "型":
		return theme.SynType
	case "名前空間", "見出し":
		return theme.Fg2
	}
	return theme.SynFunc
}

// symbolItems: the palette's "@" list.
func (u *UI) symbolItems() []palItem {
	t := u.textTab()
	if t == nil {
		return nil
	}
	ed := t.ed
	var out []palItem
	for _, s := range ed.Symbols() {
		s := s
		out = append(out, palItem{label: strings.Repeat("  ", s.Depth) + s.Name, detail: tr(s.Kind), run: func(layout.Context) {
			u.pushJump()
			ed.JumpTo(s.Line, 0)
		}})
	}
	return out
}

// outlinePanel lists the current file's definitions; the ones around the
// caret are lit.
func (u *UI) outlinePanel(gtx layout.Context) {
	o := &u.outline
	size := gtx.Constraints.Max
	t := u.textTab()
	if t == nil {
		theme.At(gtx, gtx.Dp(14), gtx.Dp(8), func(gtx layout.Context) layout.Dimensions {
			return theme.Label(gtx, u.f.Shaper, u.f.UI, 12, theme.Fg3, tr("コードのファイルを開くと、関数やクラスの一覧が出ます"))
		})
		return
	}
	syms := t.ed.Symbols()
	if len(syms) == 0 {
		theme.At(gtx, gtx.Dp(14), gtx.Dp(8), func(gtx layout.Context) layout.Dimensions {
			return theme.Label(gtx, u.f.Shaper, u.f.UI, 12, theme.Fg3, tr("関数やクラスが見つかりません"))
		})
		return
	}
	if len(o.rows) < len(syms) {
		o.rows = make([]widget.Clickable, len(syms)+16)
	}
	here := map[int]bool{}
	for _, s := range editor.SymbolAt(syms, t.ed.CaretLine()) {
		here[s.Line] = true
	}
	o.list.Axis = layout.Vertical
	rowH := gtx.Dp(24)
	o.list.Layout(gtx, len(syms), func(gtx layout.Context, i int) layout.Dimensions {
		s := syms[i]
		c := &o.rows[i]
		if c.Clicked(gtx) {
			t.ed.JumpTo(s.Line, 0)
			t.ed.Focus()
		}
		return c.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
			r := image.Rect(0, 0, size.X, rowH)
			switch {
			case here[s.Line]:
				theme.Fill(gtx, r, theme.RGB(0x2c3446))
			case c.Hovered():
				theme.Fill(gtx, r, theme.Bg3)
			}
			x := gtx.Dp(12) + s.Depth*gtx.Dp(14)
			mark := map[string]string{"クラス": "C", "構造体": "S", "型": "T", "名前空間": "N", "見出し": "#", "メソッド": "m"}[s.Kind]
			if mark == "" {
				mark = "ƒ"
			}
			theme.At(gtx, x, (rowH-gtx.Dp(15))/2, func(gtx layout.Context) layout.Dimensions {
				return theme.Label(gtx, u.f.Shaper, u.f.Mono, 11.5, kindColor(s.Kind), mark)
			})
			theme.At(gtx, x+gtx.Dp(16), (rowH-gtx.Dp(16))/2, func(gtx layout.Context) layout.Dimensions {
				return theme.Label(gtx, u.f.Shaper, u.f.UI, 12.5, theme.Fg, s.Name)
			})
			pointer.CursorPointer.Add(gtx.Ops)
			return layout.Dimensions{Size: r.Max}
		})
	})
}

// breadcrumbs is the line over the code: the file's folders, the file,
// and the definitions around the caret; a click on a definition lists the
// file's definitions.
func (u *UI) breadcrumbs(gtx layout.Context) layout.Dimensions {
	o := &u.outline
	t := u.textTab()
	h := gtx.Dp(22)
	w := gtx.Constraints.Max.X
	if t == nil {
		return layout.Dimensions{}
	}
	theme.Fill(gtx, image.Rect(0, 0, w, h), theme.Bg1)
	var parts []string
	if t.path != "" {
		rel := t.path
		if r := u.gen.root; r != "" {
			if p, err := filepath.Rel(r, t.path); err == nil && !strings.HasPrefix(p, "..") {
				rel = p
			}
		}
		parts = strings.Split(filepath.ToSlash(rel), "/")
	} else {
		parts = []string{t.name()}
	}
	nFile := len(parts)
	for _, s := range editor.SymbolAt(t.ed.Symbols(), t.ed.CaretLine()) {
		parts = append(parts, s.Name)
	}
	if len(parts) > len(o.crumbs) {
		parts = parts[len(parts)-len(o.crumbs):]
		nFile = max(nFile-(len(parts)-len(o.crumbs)), 0)
	}
	for i := range parts {
		if i >= nFile-1 && o.crumbs[i].Clicked(gtx) {
			u.openPalette("@")
		}
	}
	defer clip.Rect{Max: image.Pt(w, h)}.Push(gtx.Ops).Pop()
	x := gtx.Dp(12)
	for i, p := range parts {
		col := theme.Fg3
		if i >= nFile {
			col = theme.Fg2
		}
		if i > 0 {
			theme.At(gtx, x, (h-gtx.Dp(14))/2, func(gtx layout.Context) layout.Dimensions {
				return theme.Label(gtx, u.f.Shaper, u.f.UI, 11.5, theme.Fg4, "›")
			})
			x += gtx.Dp(14)
		}
		p := p
		st := op.Offset(image.Pt(x, 0)).Push(gtx.Ops)
		d := o.crumbs[i].Layout(gtx, func(gtx layout.Context) layout.Dimensions {
			d := theme.Measure(gtx, func(gtx layout.Context) layout.Dimensions {
				return theme.Label(gtx, u.f.Shaper, u.f.UI, 11.5, col, p)
			})
			if o.crumbs[i].Hovered() && i >= nFile-1 {
				theme.FillRound(gtx, image.Rect(-gtx.Dp(3), gtx.Dp(2), d.Size.X+gtx.Dp(3), h-gtx.Dp(2)), gtx.Dp(3), theme.Bg3)
			}
			theme.At(gtx, 0, (h-d.Size.Y)/2, func(gtx layout.Context) layout.Dimensions {
				return theme.Label(gtx, u.f.Shaper, u.f.UI, 11.5, col, p)
			})
			if i >= nFile-1 {
				pointer.CursorPointer.Add(gtx.Ops)
			}
			return layout.Dimensions{Size: image.Pt(d.Size.X, h)}
		})
		st.Pop()
		x += d.Size.X + gtx.Dp(4)
	}
	return layout.Dimensions{Size: image.Pt(w, h)}
}
