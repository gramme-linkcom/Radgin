package main

import (
	"image"
	"image/color"
	"io"
	"slices"
	"strconv"
	"strings"

	"gioui.org/f32"
	"gioui.org/font"
	"gioui.org/gesture"
	"gioui.org/io/clipboard"
	"gioui.org/io/event"
	"gioui.org/io/key"
	"gioui.org/io/pointer"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/op/clip"
	"gioui.org/op/paint"
	"gioui.org/unit"
	"gioui.org/widget"

	"radgin/jupyter"
	"radgin/rich"
	"radgin/theme"
)

// ---------------------------------------------------------------- drawing a notebook

type nbCellUI struct {
	click gesture.Click
	out   int // tag for right clicks on the outputs
}

func (u *UI) notebookView(gtx layout.Context, t *genTab) layout.Dimensions {
	nb := t.nb
	size := gtx.Constraints.Max
	theme.Fill(gtx, image.Rectangle{Max: size}, theme.Bg1)
	u.nbToolbarClicks(gtx, nb)
	u.nbCommandKeys(gtx, nb)
	for i, c := range nb.cells {
		if c.ed.Focused() {
			nb.active = i
		}
	}
	nb.active = min(max(nb.active, 0), len(nb.cells)-1)

	barH := gtx.Dp(34)
	cellsW := size.X
	if nb.vars.open {
		vw := min(gtx.Dp(300), size.X/2)
		cellsW -= vw
		func() {
			gtx := gtx
			gtx.Constraints = layout.Exact(image.Pt(vw, size.Y-barH-1))
			defer op.Offset(image.Pt(cellsW, barH+1)).Push(gtx.Ops).Pop()
			u.varsPanel(gtx, nb)
		}()
	}
	// the cells
	func() {
		gtx := gtx
		gtx.Constraints = layout.Exact(image.Pt(cellsW, size.Y-barH-1))
		defer op.Offset(image.Pt(0, barH+1)).Push(gtx.Ops).Pop()
		st := clip.Rect{Max: gtx.Constraints.Max}.Push(gtx.Ops)
		event.Op(gtx.Ops, &nb.keys)
		st.Pop()
		if nb.scrollTo >= 0 {
			p := nb.list.Position
			if nb.scrollTo < p.First || nb.scrollTo >= p.First+max(p.Count-1, 1) {
				nb.list.ScrollTo(nb.scrollTo)
			}
			nb.scrollTo = -1
		}
		rows := len(nb.cells) + 1
		if len(nb.heights) != rows {
			nb.heights = make([]int, rows) // cells added or removed: measure again
		}
		nb.list.Layout(gtx, rows, func(gtx layout.Context, i int) layout.Dimensions {
			var d layout.Dimensions
			if i == len(nb.cells) {
				d = u.nbEndRow(gtx, nb)
			} else {
				d = u.nbCell(gtx, nb, i)
			}
			nb.heights[i] = d.Size.Y
			return d
		})
		nbScrollbar(gtx, nb, len(nb.cells)+1)
	}()
	// the toolbar
	func() {
		gtx := gtx
		gtx.Constraints = layout.Exact(image.Pt(size.X, barH))
		theme.Fill(gtx, image.Rectangle{Max: gtx.Constraints.Max}, theme.Bg2)
		u.nbToolbar(gtx, nb)
		theme.Fill(gtx, image.Rect(0, barH, size.X, barH+1), theme.Line)
	}()
	return layout.Dimensions{Size: size}
}

func (u *UI) nbToolbarClicks(gtx layout.Context, nb *notebook) {
	if nb.vars.bTog.Clicked(gtx) {
		nb.vars.open = !nb.vars.open
		nb.vars.ver = -1
	}
	if nb.bAddCode.Clicked(gtx) || nb.bEndCode.Clicked(gtx) {
		at := nb.active + 1
		if nb.bEndCode.Clicked(gtx) {
			at = len(nb.cells)
		}
		u.insertCell(nb, at, "code")
		nb.focusActive(gtx, true)
	}
	if nb.bAddMd.Clicked(gtx) || nb.bEndMd.Clicked(gtx) {
		u.insertCell(nb, nb.active+1, "markdown")
		nb.focusActive(gtx, true)
	}
	if nb.bRunAll.Clicked(gtx) {
		for _, c := range nb.cells {
			u.runCell(nb, c)
		}
	}
	if nb.bRestart.Clicked(gtx) {
		u.restartKernel(nb)
	}
	if nb.bInterrupt.Clicked(gtx) && nb.k != nil {
		nb.k.Interrupt()
	}
	if nb.bClear.Clicked(gtx) {
		for _, c := range nb.cells {
			c.outs, c.count = nil, 0
		}
		nb.touch()
	}
	if nb.bKernel.Clicked(gtx) {
		nb.kMenu = !nb.kMenu
		if nb.kMenu {
			jupyter.Scan(u.gen.root, false, func() { u.w.Invalidate() })
		}
	}
	for i, c := range nb.cells {
		ui := nb.cellUI(c)
		for {
			e, ok := ui.click.Update(gtx.Source)
			if !ok {
				break
			}
			if e.Kind == gesture.KindClick {
				nb.active = i
				if c.kind == "markdown" && e.NumClicks >= 2 {
					c.editing = true
					c.ed.Focus()
				} else if !c.ed.Focused() {
					gtx.Execute(key.FocusCmd{Tag: &nb.keys})
				}
			}
		}
		for {
			ev, ok := gtx.Event(pointer.Filter{Target: &ui.out, Kinds: pointer.Press})
			if !ok {
				break
			}
			if pe, ok := ev.(pointer.Event); ok && pe.Buttons == pointer.ButtonSecondary {
				var b strings.Builder
				for _, o := range c.outs {
					if o.Text != "" {
						b.WriteString(o.Text)
						if !strings.HasSuffix(o.Text, "\n") {
							b.WriteByte('\n')
						}
					}
				}
				gtx.Execute(clipboard.WriteCmd{Type: "application/text", Data: io.NopCloser(strings.NewReader(b.String()))})
				u.status(tr("出力をコピーしました"), msgNormal)
			}
		}
		if c.bRun.Clicked(gtx) {
			nb.active = i
			if c.state != cellIdle && nb.k != nil {
				nb.k.Interrupt()
			} else {
				u.runCell(nb, c)
			}
		}
		if c.bUp.Clicked(gtx) {
			u.moveCell(nb, i, -1)
			return
		}
		if c.bDown.Clicked(gtx) {
			u.moveCell(nb, i, 1)
			return
		}
		if c.bDel.Clicked(gtx) {
			u.deleteCell(nb, i)
			return
		}
	}
}

var nbCellUIs = map[*nbCell]*nbCellUI{}

func (nb *notebook) cellUI(c *nbCell) *nbCellUI {
	ui := nbCellUIs[c]
	if ui == nil {
		ui = &nbCellUI{}
		nbCellUIs[c] = ui
	}
	return ui
}

func (u *UI) nbToolbar(gtx layout.Context, nb *notebook) {
	b := func(c *widget.Clickable, ic theme.Icon, text string, off bool) layout.FlexChild {
		return layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return u.button(gtx, c, btnOpt{kind: bkKey, icon: ic, text: text, h: 24, textSz: 11.5, iconPx: 13, off: off, color: theme.Fg2})
		})
	}
	running := nb.k != nil && nb.kState == "busy"
	layout.Flex{Alignment: layout.Middle}.Layout(gtx,
		hspace(8),
		b(&nb.bAddCode, theme.IconPlus, tr("コード"), false),
		hspace(4),
		b(&nb.bAddMd, theme.IconPlus, tr("マークダウン"), false),
		hspace(12),
		b(&nb.bRunAll, theme.IconPlay, tr("すべて実行"), false),
		hspace(4),
		b(&nb.bRestart, theme.IconRefresh, tr("再起動"), nb.k == nil),
		hspace(4),
		b(&nb.bInterrupt, theme.IconStop, tr("割り込み"), !running),
		hspace(4),
		b(&nb.bClear, theme.IconX, tr("出力をクリア"), false),
		hspace(4),
		b(&nb.vars.bTog, theme.IconOutline, tr("変数"), false),
		layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
			return layout.Dimensions{Size: image.Pt(gtx.Constraints.Max.X, 0)}
		}),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions { return u.nbKernelButton(gtx, nb) }),
		hspace(8),
	)
}

func (u *UI) nbKernelButton(gtx layout.Context, nb *notebook) layout.Dimensions {
	text := nb.kLabel
	if text == "" {
		text = tr("カーネルの選択")
	}
	dotC := theme.Fg4
	switch nb.kState {
	case "idle":
		dotC = theme.AC
	case "busy":
		dotC = theme.Amber
	case "起動中":
		dotC = theme.TLE
		text += tr(" — 起動中…")
	case "停止":
		dotC = theme.WA
	}
	gtx.Constraints.Max.X = min(gtx.Constraints.Max.X, gtx.Dp(360))
	d := nb.bKernel.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
		lw := func(gtx layout.Context) layout.Dimensions {
			return theme.Label(gtx, u.f.Shaper, u.f.UI, 12, theme.Fg, text)
		}
		gtx.Constraints.Max.X -= gtx.Dp(24)
		ld := theme.Measure(gtx, lw)
		h := gtx.Dp(24)
		w := ld.Size.X + gtx.Dp(30)
		if nb.bKernel.Hovered() || nb.kMenu {
			theme.FillRound(gtx, image.Rect(0, 0, w, h), gtx.Dp(4), theme.Bg3)
		}
		r := gtx.Dp(4)
		theme.FillRound(gtx, image.Rect(gtx.Dp(8), h/2-r, gtx.Dp(8)+2*r, h/2+r), r, dotC)
		theme.At(gtx, gtx.Dp(20), (h-ld.Size.Y)/2, lw)
		pointer.CursorPointer.Add(gtx.Ops)
		return layout.Dimensions{Size: image.Pt(w, h)}
	})
	if nb.kMenu {
		u.nbKernelMenu(gtx, nb, d)
	}
	return d
}

func (u *UI) nbKernelMenu(gtx layout.Context, nb *notebook, d layout.Dimensions) {
	closeOnAway(gtx, &nb.kAway, &nb.kMenu)
	cs, done := u.kernelChoices()
	var items []menuItem
	need := len(cs) + 4
	for len(nb.kBtns) < need {
		nb.kBtns = append(nb.kBtns, widget.Clickable{})
	}
	n := 0
	next := func() *widget.Clickable { n++; return &nb.kBtns[n-1] }
	head := func(s string, sep bool) {
		items = append(items, menuItem{c: next(), text: s, off: true, sep: sep})
	}
	specs, pys := 0, 0
	for _, c := range cs {
		if c.py == nil {
			specs++
		} else {
			pys++
		}
	}
	if specs > 0 {
		head(tr("Jupyter カーネル"), false)
		for _, c := range cs {
			if c.py != nil {
				continue
			}
			c := c
			items = append(items, menuItem{c: next(), text: c.label, check: c.key == nb.choice,
				do: func(layout.Context) { u.chooseKernel(nb, c) }})
		}
	}
	if pys > 0 {
		head(tr("Python 環境"), specs > 0)
		for _, c := range cs {
			if c.py == nil {
				continue
			}
			c := c
			t := c.label
			if !c.py.HasIPyKernel {
				t += tr("  — ipykernel なし")
			}
			items = append(items, menuItem{c: next(), text: t, check: c.key == nb.choice,
				do: func(layout.Context) { u.chooseKernel(nb, c) }})
		}
	}
	if !done {
		head(tr("環境を探しています…"), len(items) > 0)
	} else if len(cs) == 0 {
		head(tr("Jupyter カーネルも Python も見つかりません"), false)
	}
	items = append(items, menuItem{c: next(), text: tr("再検索"), sep: true, do: func(layout.Context) {
		jupyter.Scan(u.gen.root, true, func() { u.w.Invalidate() })
		nb.kMenu = true
	}})
	w := gtx.Dp(420)
	defer op.Offset(image.Pt(d.Size.X-w, 0)).Push(gtx.Ops).Pop()
	u.dropdown(gtx, layout.Dimensions{Size: image.Pt(w, d.Size.Y)}, &nb.kAway, w, items)
}

func (u *UI) nbEndRow(gtx layout.Context, nb *notebook) layout.Dimensions {
	h := gtx.Dp(56)
	w := gtx.Constraints.Max.X
	gtx.Constraints = layout.Exact(image.Pt(w, h))
	theme.At(gtx, gtx.Dp(56), gtx.Dp(14), func(gtx layout.Context) layout.Dimensions {
		return layout.Flex{Alignment: layout.Middle}.Layout(gtx,
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				return u.button(gtx, &nb.bEndCode, btnOpt{kind: bkKey, icon: theme.IconPlus, text: tr("コード"), h: 24, textSz: 11.5, iconPx: 13, color: theme.Fg3})
			}),
			hspace(6),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				return u.button(gtx, &nb.bEndMd, btnOpt{kind: bkKey, icon: theme.IconPlus, text: tr("マークダウン"), h: 24, textSz: 11.5, iconPx: 13, color: theme.Fg3})
			}),
		)
	})
	return layout.Dimensions{Size: image.Pt(w, h)}
}

// nbCell draws one cell: the gutter (run button, execution count), the
// source and, for code, the outputs.
func (u *UI) nbCell(gtx layout.Context, nb *notebook, i int) layout.Dimensions {
	c := nb.cells[i]
	ui := nb.cellUI(c)
	w := gtx.Constraints.Max.X
	gutW := gtx.Dp(56)
	padR := gtx.Dp(18)
	bodyW := max(w-gutW-padR, gtx.Dp(100))
	active := i == nb.active
	editing := c.ed.Focused()
	top := gtx.Dp(6)

	m := op.Record(gtx.Ops)
	y := top
	// the source
	srcH := 0
	if c.kind == "markdown" && !c.editing && !editing {
		d := func() layout.Dimensions {
			gtx := gtx
			gtx.Constraints = layout.Constraints{Max: image.Pt(bodyW-gtx.Dp(16), 1<<20)}
			defer op.Offset(image.Pt(gutW+gtx.Dp(8), y+gtx.Dp(6))).Push(gtx.Ops).Pop()
			return u.renderMarkdown(gtx, c.ed.Text())
		}()
		srcH = d.Size.Y + gtx.Dp(12)
	} else {
		srcH = c.ed.FitHeight(gtx)
		func() {
			gtx := gtx
			gtx.Constraints = layout.Exact(image.Pt(bodyW, srcH))
			defer op.Offset(image.Pt(gutW, y)).Push(gtx.Ops).Pop()
			c.ed.Layout(gtx)
			if c.kind == "markdown" && !editing && c.editing && !active {
				c.editing = false
			}
		}()
	}
	box := image.Rect(gutW, y, gutW+bodyW, y+srcH)
	y += srcH
	// outputs
	if c.kind == "code" && len(c.outs) > 0 {
		y += gtx.Dp(4)
		oy := y
		for _, o := range c.outs {
			d := func() layout.Dimensions {
				gtx := gtx
				gtx.Constraints = layout.Constraints{Max: image.Pt(bodyW-gtx.Dp(12), 1<<20)}
				defer op.Offset(image.Pt(gutW+gtx.Dp(10), y)).Push(gtx.Ops).Pop()
				return u.nbOutputView(gtx, o)
			}()
			y += d.Size.Y + gtx.Dp(4)
		}
		st := clip.Rect(image.Rect(gutW, oy, gutW+bodyW, y)).Push(gtx.Ops)
		event.Op(gtx.Ops, &ui.out)
		st.Pop()
	}
	y += gtx.Dp(6)
	body := m.Stop()

	h := y
	// clicks anywhere on the cell select it (the editor takes its own)
	st := clip.Rect{Max: image.Pt(w, h)}.Push(gtx.Ops)
	ui.click.Add(gtx.Ops)
	st.Pop()
	if active {
		theme.Fill(gtx, image.Rect(0, 0, w, h), theme.RGB(0x17181b))
	}
	body.Add(gtx.Ops)
	// frame and the active marker
	bc := theme.Line
	if editing {
		bc = theme.Alpha(theme.Amber, 0xb0)
	} else if active {
		bc = theme.Line2
	}
	theme.StrokeRound(gtx, box, gtx.Dp(3), 1, bc)
	if active {
		mc := theme.Fg3
		if editing {
			mc = theme.Amber
		}
		theme.Fill(gtx, image.Rect(gtx.Dp(6), top, gtx.Dp(6)+gtx.Dp(3), h-gtx.Dp(6)), mc)
	}
	// the gutter: run button and [n]
	if c.kind == "code" {
		ic, col := theme.IconPlay, theme.Fg3
		switch c.state {
		case cellRunning, cellQueued:
			ic, col = theme.IconStop, theme.Amber
		}
		if active || c.state != cellIdle {
			col = theme.Fg
			if c.state != cellIdle {
				col = theme.Amber
			}
		}
		theme.At(gtx, gtx.Dp(16), top+gtx.Dp(2), func(gtx layout.Context) layout.Dimensions {
			return u.button(gtx, &c.bRun, btnOpt{kind: bkIcon, icon: ic, h: 24, minW: 24, iconPx: 14, color: col})
		})
		cnt := "[ ]"
		switch {
		case c.state == cellRunning:
			cnt = "[*]"
		case c.state == cellQueued:
			cnt = "[-]"
		case c.count > 0:
			cnt = "[" + strconv.Itoa(c.count) + "]"
		}
		theme.At(gtx, gtx.Dp(14), top+gtx.Dp(28), func(gtx layout.Context) layout.Dimensions {
			return theme.Label(gtx, u.f.Shaper, u.f.Mono, 10.5, theme.Fg3, cnt)
		})
	} else {
		theme.At(gtx, gtx.Dp(16), top+gtx.Dp(6), func(gtx layout.Context) layout.Dimensions {
			return theme.Label(gtx, u.f.Shaper, u.f.Mono, 10.5, theme.Fg4, "MD")
		})
	}
	// the active cell's actions, at its top right
	if active {
		bw := gtx.Dp(24)
		x := gutW + bodyW - 3*bw - gtx.Dp(6)
		theme.FillRound(gtx, image.Rect(x-gtx.Dp(2), top-gtx.Dp(2)-bw/2, x+3*bw+gtx.Dp(2), top+bw/2+gtx.Dp(2)), gtx.Dp(4), theme.Bg3)
		for k, bt := range []struct {
			c  *widget.Clickable
			ic theme.Icon
		}{{&c.bUp, theme.IconUp}, {&c.bDown, theme.IconDown}, {&c.bDel, theme.IconTrash}} {
			bt := bt
			theme.At(gtx, x+k*bw, top-bw/2, func(gtx layout.Context) layout.Dimensions {
				return u.button(gtx, bt.c, btnOpt{kind: bkIcon, icon: bt.ic, h: 24, minW: 24, iconPx: 13, color: theme.Fg2})
			})
		}
	}
	return layout.Dimensions{Size: image.Pt(w, h)}
}

const nbMaxOutLines = 400

func (u *UI) nbOutputView(gtx layout.Context, o *jupyter.Output) layout.Dimensions {
	if o.IsImage() {
		maxW := gtx.Constraints.Max.X
		sz := o.ImgSize
		// images are drawn at their pixel size (scaled to the screen like
		// the rest of the UI), smaller when the column is narrow
		s := float32(gtx.Metric.PxPerDp)
		if float32(sz.X)*s > float32(maxW) {
			s = float32(maxW) / float32(sz.X)
		}
		dw, dh := int(float32(sz.X)*s), int(float32(sz.Y)*s)
		img := o.Image(dw) // decoded at about the drawn width
		if img == nil {
			return layout.Dimensions{}
		}
		k := float32(dw) / float32(img.Size().X)
		st := clip.Rect{Max: image.Pt(dw, dh)}.Push(gtx.Ops)
		tr := op.Affine(f32.Affine2D{}.Scale(f32.Point{}, f32.Pt(k, k))).Push(gtx.Ops)
		img.Add(gtx.Ops)
		paint.PaintOp{}.Add(gtx.Ops)
		tr.Pop()
		st.Pop()
		return layout.Dimensions{Size: image.Pt(dw, dh)}
	}
	if o.Text == "" {
		return layout.Dimensions{}
	}
	txt := strings.TrimRight(o.Text, "\n")
	if n := strings.Count(txt, "\n") + 1; n > nbMaxOutLines {
		ls := strings.SplitN(txt, "\n", nbMaxOutLines+1)
		txt = strings.Join(ls[:nbMaxOutLines], "\n") + "\n" + trf("… (%d 行省略。右クリックで全体をコピー)", n-nbMaxOutLines)
	}
	col := theme.Fg2
	if o.IsErr {
		col = theme.RGB(0xe08a74)
	}
	if o.HTML {
		col = theme.Fg4
	}
	m := op.Record(gtx.Ops)
	d := layout.Inset{Top: 3, Bottom: 3, Left: 6, Right: 6}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
		if len(o.Spans) > 0 && !o.HTML {
			return rich.Text(u.f.Shaper, u.ansiSpans(o.Spans, col, 12.5)...).Layout(gtx, nil)
		}
		return theme.WrapLabel(gtx, u.f.Shaper, u.f.Mono, 12.5, col, txt)
	})
	call := m.Stop()
	if o.IsErr {
		theme.Fill(gtx, image.Rectangle{Max: image.Pt(gtx.Constraints.Max.X, d.Size.Y)}, theme.RGB(0x241a18))
	}
	call.Add(gtx.Ops)
	return layout.Dimensions{Size: image.Pt(gtx.Constraints.Max.X, d.Size.Y)}
}

// ---------------------------------------------------------------- the scrollbar

// nbScrollbar draws the notebook's scrollbar at the right edge of the cell
// list (n items) and scrolls the list when it is dragged or its track clicked.
func nbScrollbar(gtx layout.Context, nb *notebook, n int) {
	p := nb.list.Position
	view := gtx.Constraints.Max.Y
	if n == 0 || len(nb.heights) != n {
		return
	}
	// The whole length from the rows' heights as drawn; a row never drawn
	// counts as the average of those that were. (The list's own estimate
	// jumps whenever a tall cell comes into view.)
	known, cnt := 0, 0
	for _, h := range nb.heights {
		if h > 0 {
			known += h
			cnt++
		}
	}
	if cnt == 0 {
		return
	}
	avg := known / cnt
	height := func(i int) int {
		if nb.heights[i] > 0 {
			return nb.heights[i]
		}
		return avg
	}
	total, before := 0, 0
	for i := range n {
		if i < p.First {
			before += height(i)
		}
		total += height(i)
	}
	if total <= view {
		return
	}
	start := float32(before+p.Offset) / float32(total)
	end := start + float32(view)/float32(total)
	if !p.BeforeEnd || end > 1 {
		start, end = 1-float32(view)/float32(total), 1
	}
	start, end = max(start, 0), min(end, 1)
	nb.sbar.Update(gtx, layout.Vertical, start, end)
	if d := nb.sbar.ScrollDistance(); d != 0 {
		nb.list.Position.Offset += int(d * float32(total))
		nb.list.Position.BeforeEnd = true
	}
	w := gtx.Dp(10)
	track := image.Rect(gtx.Constraints.Max.X-w, 0, gtx.Constraints.Max.X, view)
	st := op.Offset(track.Min).Push(gtx.Ops)
	tc := clip.Rect{Max: track.Size()}.Push(gtx.Ops)
	nb.sbar.AddTrack(gtx.Ops)
	tc.Pop()
	top, bot := int(start*float32(view)), int(end*float32(view))
	bot = max(bot, top+gtx.Dp(24))
	thumb := image.Rect(gtx.Dp(2), top, w-gtx.Dp(2), min(bot, view))
	col := theme.RGB(0x4a4b52)
	if nb.sbar.IndicatorHovered() || nb.sbar.Dragging() {
		col = theme.RGB(0x6a6b72)
	}
	theme.FillRound(gtx, thumb, gtx.Dp(3), col)
	ic := clip.Rect(thumb).Push(gtx.Ops)
	nb.sbar.AddIndicator(gtx.Ops)
	nb.sbar.AddDrag(gtx.Ops)
	ic.Pop()
	st.Pop()
}

// ansiSpans styles an output's coloured spans (jupyter/ansi.go) as the
// terminal colours them, the rest in def; long outputs are cut like plain
// ones.
func (u *UI) ansiSpans(spans []jupyter.ANSISpan, def color.NRGBA, size unit.Sp) []rich.SpanStyle {
	// a span starting with a line break makes the layout break twice: the
	// break goes to the end of the span before instead
	spans = slices.Clone(spans)
	for i := 1; i < len(spans); i++ {
		for strings.HasPrefix(spans[i].Text, "\n") {
			spans[i].Text = spans[i].Text[1:]
			spans[i-1].Text += "\n"
		}
	}
	var out []rich.SpanStyle
	lines := 0
	total := 0
	for _, sp := range spans {
		total += strings.Count(sp.Text, "\n")
	}
	for i, sp := range spans {
		t := sp.Text
		if i == len(spans)-1 {
			t = strings.TrimRight(t, "\n")
		}
		if n := strings.Count(t, "\n"); lines+n >= nbMaxOutLines {
			ls := strings.SplitN(t, "\n", nbMaxOutLines-lines+1)
			t = strings.Join(ls[:nbMaxOutLines-lines], "\n")
			out = append(out, u.ansiSpan(t, sp, def, size),
				rich.SpanStyle{Font: u.f.Mono, Size: size, Color: theme.Fg4,
					Content: "\n" + trf("… (%d 行省略。右クリックで全体をコピー)", total+1-nbMaxOutLines)})
			return out
		} else {
			lines += n
		}
		out = append(out, u.ansiSpan(t, sp, def, size))
	}
	return out
}

func (u *UI) ansiSpan(t string, sp jupyter.ANSISpan, def color.NRGBA, size unit.Sp) rich.SpanStyle {
	col := def
	switch {
	case sp.FG >= 0 && sp.FG&jupyter.ANSIRGB != 0:
		col = theme.RGB(uint32(sp.FG &^ jupyter.ANSIRGB))
	case sp.FG == 0: // black on a dark background: a dim grey instead
		col = theme.RGB(0x808080)
	case sp.FG > 0 && sp.FG < 16:
		col = theme.RGB(termPalette[sp.FG])
	}
	f := u.f.Mono
	if sp.Bold {
		f.Weight = font.Bold
	}
	return rich.SpanStyle{Font: f, Size: size, Color: col, Content: t}
}
