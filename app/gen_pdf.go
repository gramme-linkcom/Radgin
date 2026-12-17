package main

import (
	"fmt"
	"image"
	"image/color"
	"math"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"gioui.org/f32"
	"gioui.org/io/event"
	"gioui.org/io/key"
	"gioui.org/io/pointer"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/op/clip"
	"gioui.org/op/paint"

	"radgin/theme"
)

// ---------------------------------------------------------------- PDF viewer
//
// The pages stand one under another. Only the pages in view (and one on
// either side) are drawn to images, at the width they are shown; the rest
// are thrown away as they scroll out, so a long PDF costs no more memory
// than a short one. The drawing itself is Windows' own (sys_pdf_windows.go).

func isPDF(path string) bool { return strings.EqualFold(filepath.Ext(path), ".pdf") }

const (
	pdfMinZoom = 0.25
	pdfMaxZoom = 5
	pdfMaxPx   = 4096 // pages wider than this are drawn at this width and stretched
)

type pdfPage struct {
	w    int // the width it was drawn at
	gen  int // the document it was drawn from (pdfView.gen)
	img  paint.ImageOp
	busy bool // being drawn
	err  string
}

type pdfView struct {
	path string
	size int64
	inv  func() // asks for a new frame (from other goroutines)

	mu    sync.Mutex
	doc   *pdfDoc
	err   string
	pages map[int]*pdfPage
	want  map[int]int // page → the width it is wanted at, now
	shut  bool
	gen   int // counts the documents shown: reload (live preview) starts a new one

	zoom   float32 // 1: the widest page fills the view
	y, hx  int     // scroll, px
	zoomAt time.Time
	viewH  int
	totalH int
	cur    int // the page in view, for "3 / 12"
	focus  bool
	hover  bool // the pointer is over the pages

	fullW    int       // the widest the document is, px (for the horizontal bar)
	dragMode int       // 0 none, 1 grabbing the page, 2 the vertical bar, 3 the horizontal bar
	dragLast f32.Point // where the pointer was
	dragOff  int       // where in the bar the pointer took hold
}

func openPDFView(path string, inv func()) *pdfView {
	v := &pdfView{path: path, inv: inv, zoom: 1, focus: true,
		pages: map[int]*pdfPage{}, want: map[int]int{}}
	if fi, err := os.Stat(path); err == nil {
		v.size = fi.Size()
	}
	go func() {
		d, err := openPDF(path)
		v.mu.Lock()
		if v.shut {
			if d != nil {
				d.close()
			}
		} else if err != nil {
			v.err = err.Error()
		} else {
			v.doc = d
		}
		v.mu.Unlock()
		v.invalidate()
	}()
	return v
}

func (v *pdfView) invalidate() {
	if v.inv != nil {
		v.inv()
	}
}

// reload shows the PDF at path in place of the one shown, keeping the scroll
// position and zoom. The old pages stay on screen until the new ones are drawn,
// so a live preview does not blink. A file that cannot be read leaves what is
// shown as it was (the error is kept for the header).
func (v *pdfView) reload(path string) {
	go func() {
		d, err := openPDF(path)
		v.mu.Lock()
		if v.shut {
			v.mu.Unlock()
			if d != nil {
				d.close()
			}
			return
		}
		if err != nil {
			v.mu.Unlock()
			return
		}
		old := v.doc
		v.doc, v.err, v.path = d, "", path
		v.gen++
		for _, p := range v.pages {
			p.busy, p.err = false, ""
		}
		if fi, err := os.Stat(path); err == nil {
			v.size = fi.Size()
		}
		v.mu.Unlock()
		if old != nil {
			old.close()
		}
		v.invalidate()
	}()
}

func (v *pdfView) close() {
	v.mu.Lock()
	defer v.mu.Unlock()
	v.shut = true
	if v.doc != nil {
		v.doc.close()
		v.doc = nil
	}
	v.pages = map[int]*pdfPage{}
}

// ready says whether the document has been read.
func (v *pdfView) ready() bool {
	v.mu.Lock()
	defer v.mu.Unlock()
	return v.doc != nil || v.err != ""
}

func (v *pdfView) pageCount() int {
	v.mu.Lock()
	defer v.mu.Unlock()
	if v.doc == nil {
		return 0
	}
	return len(v.doc.sizes)
}

// pageRect is where page i stands in the document, px, before scrolling.
type pdfRect struct{ x, y, w, h int }

func (v *pdfView) layoutPages(sizes []pdfSize, viewW, gap, pad int) ([]pdfRect, int, int) {
	var maxW float32 = 1
	for _, s := range sizes {
		maxW = max(maxW, s.W)
	}
	scale := float32(max(viewW-2*pad, 50)) * v.zoom / maxW
	rs := make([]pdfRect, len(sizes))
	y, widest := gap, 0
	for i, s := range sizes {
		w, h := int(s.W*scale+0.5), int(s.H*scale+0.5)
		rs[i] = pdfRect{0, y, max(w, 1), max(h, 1)}
		y += h + gap
		widest = max(widest, w)
	}
	full := widest + 2*pad
	for i := range rs {
		rs[i].x = (max(full, viewW) - rs[i].w) / 2
	}
	return rs, y, full
}

func (v *pdfView) scrollBy(dy int) {
	v.y = min(max(v.y+dy, 0), max(v.totalH-v.viewH, 0))
}

// setZoom changes the zoom keeping the document point at view height ay still.
func (v *pdfView) setZoom(z float32, ay int) {
	z = min(max(z, pdfMinZoom), pdfMaxZoom)
	if z == v.zoom {
		return
	}
	if v.totalH > 0 {
		f := float64(v.y+ay) / float64(v.totalH)
		v.totalH = int(float64(v.totalH) * float64(z/v.zoom))
		v.y = max(int(f*float64(v.totalH))-ay, 0)
	}
	v.hx = int(float32(v.hx) * z / v.zoom)
	v.zoom = z
	v.zoomAt = time.Now()
}

func (u *UI) pdfKeys(gtx layout.Context, v *pdfView) {
	for {
		ev, ok := gtx.Event(
			key.FocusFilter{Target: v},
			key.Filter{Focus: v, Name: key.NameUpArrow},
			key.Filter{Focus: v, Name: key.NameDownArrow},
			key.Filter{Focus: v, Name: key.NameLeftArrow},
			key.Filter{Focus: v, Name: key.NameRightArrow},
			key.Filter{Focus: v, Name: key.NamePageUp},
			key.Filter{Focus: v, Name: key.NamePageDown},
			key.Filter{Focus: v, Name: key.NameSpace, Optional: key.ModShift},
			key.Filter{Focus: v, Name: key.NameHome, Optional: key.ModShortcut},
			key.Filter{Focus: v, Name: key.NameEnd, Optional: key.ModShortcut},
			key.Filter{Focus: v, Name: "+", Required: key.ModShortcut, Optional: key.ModShift},
			key.Filter{Focus: v, Name: "=", Required: key.ModShortcut, Optional: key.ModShift},
			key.Filter{Focus: v, Name: "-", Required: key.ModShortcut},
			key.Filter{Focus: v, Name: "0", Required: key.ModShortcut},
		)
		if !ok {
			break
		}
		e, ok := ev.(key.Event)
		if !ok || e.State != key.Press {
			continue
		}
		step, page := gtx.Dp(48), max(v.viewH*9/10, 1)
		switch e.Name {
		case key.NameUpArrow:
			v.scrollBy(-step)
		case key.NameDownArrow:
			v.scrollBy(step)
		case key.NameLeftArrow:
			v.hx = max(v.hx-step, 0)
		case key.NameRightArrow:
			v.hx += step
		case key.NamePageUp:
			v.scrollBy(-page)
		case key.NamePageDown:
			v.scrollBy(page)
		case key.NameSpace:
			if e.Modifiers.Contain(key.ModShift) {
				v.scrollBy(-page)
			} else {
				v.scrollBy(page)
			}
		case key.NameHome:
			v.y = 0
		case key.NameEnd:
			v.scrollBy(1 << 30)
		case "+", "=":
			v.setZoom(v.zoom*1.2, v.viewH/2)
		case "-":
			v.setZoom(v.zoom/1.2, v.viewH/2)
		case "0":
			v.setZoom(1, v.viewH/2)
		}
	}
}

func (u *UI) pdfView(gtx layout.Context, t *genTab) layout.Dimensions { return u.pdfPane(gtx, t.pdf) }

// pdfPane draws a PDF view in the whole of gtx's area.
func (u *UI) pdfPane(gtx layout.Context, v *pdfView) layout.Dimensions {
	size := gtx.Constraints.Max
	theme.Fill(gtx, image.Rectangle{Max: size}, theme.Bg1)
	if v.focus {
		gtx.Execute(key.FocusCmd{Tag: v})
		v.focus = false
	}
	u.pdfKeys(gtx, v)
	if v.hover && !gtx.Focused(v) { // Page Up/Down reach it from wherever the focus is (globalKeys)
		u.pdfHover = v
	}
	pad, gap := gtx.Dp(16), gtx.Dp(12)
	headH := gtx.Dp(30)
	bodyH := max(size.Y-headH, 1)
	v.viewH = bodyH

	v.mu.Lock()
	var sizes []pdfSize
	if v.doc != nil {
		sizes = v.doc.sizes
	}
	errMsg := v.err
	v.mu.Unlock()

	vt, ht, hasV, hasH := v.bars(gtx, size, headH, bodyH)
	// the wheel: scroll; with Ctrl, zoom. A drag moves the page (or a bar).
	body := clip.Rect{Min: image.Pt(0, headH), Max: size}.Push(gtx.Ops)
	event.Op(gtx.Ops, v)
	for {
		ev, ok := gtx.Event(pointer.Filter{Target: v, Kinds: pointer.Press | pointer.Drag | pointer.Release | pointer.Cancel | pointer.Scroll | pointer.Enter | pointer.Leave,
			ScrollX: pointer.ScrollRange{Min: -1 << 20, Max: 1 << 20},
			ScrollY: pointer.ScrollRange{Min: -1 << 20, Max: 1 << 20}})
		if !ok {
			break
		}
		e, ok := ev.(pointer.Event)
		if !ok {
			continue
		}
		switch {
		case e.Kind == pointer.Enter:
			v.hover = true
		case e.Kind == pointer.Leave:
			v.hover = false
		case e.Kind == pointer.Press:
			gtx.Execute(key.FocusCmd{Tag: v})
			if !e.Buttons.Contain(pointer.ButtonPrimary) {
				break
			}
			pt := image.Pt(int(e.Position.X), int(e.Position.Y))
			zone := gtx.Dp(16)
			v.dragLast = e.Position
			switch {
			case hasV && pt.X >= size.X-zone:
				v.dragMode, v.dragOff = 2, vt.Dy()/2
				if pt.Y >= vt.Min.Y && pt.Y < vt.Max.Y {
					v.dragOff = pt.Y - vt.Min.Y
				}
				v.dragBar(size, headH, bodyH, vt, ht, e.Position)
			case hasH && pt.Y >= size.Y-zone:
				v.dragMode, v.dragOff = 3, ht.Dx()/2
				if pt.X >= ht.Min.X && pt.X < ht.Max.X {
					v.dragOff = pt.X - ht.Min.X
				}
				v.dragBar(size, headH, bodyH, vt, ht, e.Position)
			default:
				v.dragMode = 1
			}
		case e.Kind == pointer.Drag:
			switch v.dragMode {
			case 1:
				v.scrollBy(-int(e.Position.Y - v.dragLast.Y))
				v.hx = max(v.hx-int(e.Position.X-v.dragLast.X), 0)
			case 2, 3:
				v.dragBar(size, headH, bodyH, vt, ht, e.Position)
			}
			v.dragLast = e.Position
		case e.Kind == pointer.Release || e.Kind == pointer.Cancel:
			v.dragMode = 0
		case e.Modifiers.Contain(key.ModShortcut):
			if e.Scroll.Y < 0 {
				v.setZoom(v.zoom*1.1, int(e.Position.Y)-headH)
			} else if e.Scroll.Y > 0 {
				v.setZoom(v.zoom/1.1, int(e.Position.Y)-headH)
			}
		case e.Modifiers.Contain(key.ModShift):
			v.hx = max(v.hx+int(e.Scroll.Y+e.Scroll.X), 0)
		default:
			v.scrollBy(int(e.Scroll.Y))
			v.hx = max(v.hx+int(e.Scroll.X), 0)
		}
	}
	if v.dragMode == 1 {
		pointer.CursorGrabbing.Add(gtx.Ops)
	} else {
		pointer.CursorGrab.Add(gtx.Ops)
	}
	body.Pop()

	rs, total, fullW := v.layoutPages(sizes, size.X, gap, pad)
	v.totalH, v.fullW = total, fullW
	v.scrollBy(0)
	v.hx = min(v.hx, max(fullW-size.X, 0))

	// which pages are in view
	first, last := -1, -1
	for i, r := range rs {
		if r.y+r.h >= v.y && r.y <= v.y+bodyH {
			if first < 0 {
				first = i
			}
			last = i
		}
	}
	if first >= 0 {
		mid := v.y + bodyH/3
		v.cur = first
		for i := first; i <= last; i++ {
			if rs[i].y <= mid {
				v.cur = i
			}
		}
	}
	settled := time.Since(v.zoomAt) > 150*time.Millisecond
	v.mu.Lock()
	clear(v.want)
	if first >= 0 {
		for i := max(first-1, 0); i <= min(last+1, len(rs)-1); i++ {
			v.want[i] = min(rs[i].w, pdfMaxPx)
		}
	}
	for i := range v.pages {
		if _, ok := v.want[i]; !ok {
			delete(v.pages, i) // scrolled away: its image goes
		}
	}
	for i, w := range v.want {
		p := v.pages[i]
		if p == nil {
			p = &pdfPage{}
			v.pages[i] = p
		}
		if p.busy || p.err != "" || (p.w != 0 && p.gen == v.gen && (p.w == w || !settled)) {
			continue
		}
		p.busy = true
		go v.renderPage(v.doc, i, w, v.gen)
	}
	type shown struct {
		r   pdfRect
		img paint.ImageOp
		w   int
		err string
	}
	var draw []shown
	if first >= 0 {
		for i := first; i <= last; i++ {
			s := shown{r: rs[i]}
			if p := v.pages[i]; p != nil {
				s.img, s.w, s.err = p.img, p.w, p.err
			}
			draw = append(draw, s)
		}
	}
	v.mu.Unlock()
	if !settled {
		gtx.Execute(op.InvalidateCmd{At: v.zoomAt.Add(160 * time.Millisecond)})
	}

	// the pages
	cl := clip.Rect{Min: image.Pt(0, headH), Max: size}.Push(gtx.Ops)
	for _, s := range draw {
		x, y := s.r.x-v.hx, headH+s.r.y-v.y
		rect := image.Rect(x, y, x+s.r.w, y+s.r.h)
		theme.Fill(gtx, rect.Inset(-1), theme.Line)
		theme.Fill(gtx, rect, theme.RGB(0xffffff))
		if s.w > 0 {
			sc := float32(s.r.w) / float32(s.w)
			st := op.Affine(f32.Affine2D{}.Scale(f32.Point{}, f32.Pt(sc, sc)).Offset(f32.Pt(float32(x), float32(y)))).Push(gtx.Ops)
			s.img.Filter = paint.FilterLinear
			s.img.Add(gtx.Ops)
			paint.PaintOp{}.Add(gtx.Ops)
			st.Pop()
		} else if s.err != "" {
			theme.At(gtx, x+pad, y+pad, func(gtx layout.Context) layout.Dimensions {
				return theme.Label(gtx, u.f.Shaper, u.f.UI, 12.5, theme.WA, s.err)
			})
		}
	}
	if errMsg != "" || sizes == nil {
		msg := tr("PDF を読み込んでいます…")
		c := theme.Fg3
		if errMsg != "" {
			msg, c = errMsg, theme.WA
		}
		theme.At(gtx, pad, headH+pad, func(gtx layout.Context) layout.Dimensions {
			return theme.Label(gtx, u.f.Shaper, u.f.UI, 13, c, msg)
		})
	}
	// where in the document the view is: the bars (drag them, or click the track)
	vt, ht, hasV, hasH = v.bars(gtx, size, headH, bodyH)
	barC := func(on bool) color.NRGBA {
		if on {
			return theme.Fg3
		}
		return theme.Line2
	}
	if hasV {
		theme.Fill(gtx, vt, barC(v.dragMode == 2))
	}
	if hasH {
		theme.Fill(gtx, ht, barC(v.dragMode == 3))
	}
	cl.Pop()

	// the header: page, zoom, size
	theme.Fill(gtx, image.Rect(0, 0, size.X, headH), theme.Bg2)
	theme.Fill(gtx, image.Rect(0, headH-1, size.X, headH), theme.Line)
	info := "PDF　" + humanBytes(v.size)
	if n := len(sizes); n > 0 {
		info = fmt.Sprintf("%d / %d　　%d%%　　%s", v.cur+1, n, int(math.Round(float64(v.zoom)*100)), humanBytes(v.size))
	}
	theme.At(gtx, pad, (headH-gtx.Dp(16))/2, func(gtx layout.Context) layout.Dimensions {
		return theme.Label(gtx, u.f.Shaper, u.f.UI, 12.5, theme.Fg2, info)
	})
	hint := tr("Ctrl+ホイールで拡大縮小　Ctrl+0 で幅に合わせる")
	theme.At(gtx, size.X/2, (headH-gtx.Dp(16))/2, func(gtx layout.Context) layout.Dimensions {
		return theme.Label(gtx, u.f.Shaper, u.f.UI, 12, theme.Fg3, hint)
	})
	return layout.Dimensions{Size: size}
}

func (v *pdfView) renderPage(doc *pdfDoc, i, w, gen int) {
	still := func() bool {
		v.mu.Lock()
		defer v.mu.Unlock()
		return !v.shut && v.want[i] == w
	}
	img, err := doc.render(i, w, still)
	v.mu.Lock()
	if p := v.pages[i]; p != nil && !v.shut && v.gen == gen { // not of a document since replaced
		p.busy = false
		switch {
		case err != nil:
			p.err = err.Error()
		case img != nil:
			p.img, p.w, p.gen = paint.NewImageOp(img), w, gen
		}
	}
	v.mu.Unlock()
	v.invalidate()
}

// openPDFTab opens path in the PDF viewer.
func (u *UI) openPDFTab(path string) *genTab {
	t := u.newTab(path)
	t.pdf = openPDFView(path, func() {
		if u.w != nil {
			u.w.Invalidate()
		}
	})
	return t
}

// bars gives the two scroll bars' thumbs, px in the pane: the vertical one at
// the right, the horizontal one at the bottom (each only when it is needed).
func (v *pdfView) bars(gtx layout.Context, size image.Point, headH, bodyH int) (vt, ht image.Rectangle, hasV, hasH bool) {
	w, edge, minLen := gtx.Dp(7), gtx.Dp(2), gtx.Dp(24)
	if v.totalH > bodyH {
		th := max(bodyH*bodyH/v.totalH, minLen)
		ty := headH + (bodyH-th)*v.y/max(v.totalH-bodyH, 1)
		vt, hasV = image.Rect(size.X-w-edge, ty, size.X-edge, ty+th), true
	}
	if v.fullW > size.X {
		tw := max(size.X*size.X/v.fullW, minLen)
		tx := (size.X - tw) * v.hx / max(v.fullW-size.X, 1)
		ht, hasH = image.Rect(tx, size.Y-w-edge, tx+tw, size.Y-edge), true
	}
	return
}

// dragBar moves the page so that the bar's thumb follows the pointer.
func (v *pdfView) dragBar(size image.Point, headH, bodyH int, vt, ht image.Rectangle, p f32.Point) {
	if v.dragMode == 2 {
		room := bodyH - vt.Dy()
		if room > 0 {
			v.y = 0
			v.scrollBy((int(p.Y) - headH - v.dragOff) * max(v.totalH-bodyH, 0) / room)
		}
		return
	}
	room := size.X - ht.Dx()
	if room > 0 {
		v.hx = max((int(p.X)-v.dragOff)*max(v.fullW-size.X, 0)/room, 0)
	}
}
