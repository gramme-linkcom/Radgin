package editor

import (
	"image"
	"image/color"
	"strings"

	"gioui.org/f32"
	"gioui.org/layout"
	"gioui.org/op/clip"
	"gioui.org/op/paint"

	"radgin/theme"
)

// ---------------------------------------------------------------- breakpoint conditions
//
// A breakpoint can carry a condition, a hit count or a log message. The
// editor only keeps them with the line (they move with it when lines are
// added or removed) and draws a different mark; the debugger does the rest.

// BPInfo is what a breakpoint carries besides its line.
type BPInfo struct {
	Cond string // stop only when this is true
	Hit  string // stop only from this hit on ("5", ">=5", ">5")
	Log  string // print this ({expr} holes) instead of stopping
}

// Plain reports whether the breakpoint is an ordinary one.
func (b BPInfo) Plain() bool {
	return strings.TrimSpace(b.Cond) == "" && strings.TrimSpace(b.Hit) == "" && strings.TrimSpace(b.Log) == ""
}

// BreakpointInfos gives the extras of the breakpoints that have any, by 1-based line.
func (e *CodeEditor) BreakpointInfos() map[int]BPInfo {
	if len(e.bpInfo) == 0 {
		return nil
	}
	m := make(map[int]BPInfo, len(e.bpInfo))
	for l, b := range e.bpInfo {
		if e.bps[l] && l < e.Buf.lineCount() {
			m[l+1] = b
		}
	}
	return m
}

// BreakpointInfoAt gives the extras of the breakpoint on a 1-based line.
func (e *CodeEditor) BreakpointInfoAt(line int) (BPInfo, bool) {
	if !e.bps[line-1] {
		return BPInfo{}, false
	}
	return e.bpInfo[line-1], true
}

// SetBreakpointInfo sets the extras of the breakpoint on a 1-based line (and
// puts the breakpoint there if there is none). The debugger is told as when
// a breakpoint is toggled.
func (e *CodeEditor) SetBreakpointInfo(line int, b BPInfo) {
	if e.NoBreakpoints || line < 1 || line > e.Buf.lineCount() {
		return
	}
	l := line - 1
	e.bps[l] = true
	if b.Plain() {
		delete(e.bpInfo, l)
	} else {
		if e.bpInfo == nil {
			e.bpInfo = map[int]BPInfo{}
		}
		e.bpInfo[l] = b
	}
	if e.OnBreakpoint != nil {
		e.OnBreakpoint(line, true)
	}
}

// SetBreakpointInfos restores extras (by 1-based line) after SetBreakpoints.
func (e *CodeEditor) SetBreakpointInfos(m map[int]BPInfo) {
	e.bpInfo = nil
	for l, b := range m {
		if e.bps[l-1] && !b.Plain() {
			if e.bpInfo == nil {
				e.bpInfo = map[int]BPInfo{}
			}
			e.bpInfo[l-1] = b
		}
	}
}

// drawBreakpoint draws the gutter mark of a breakpoint at the centre (cx, cy):
// a dot, with a pale centre when it has a condition or a hit count, and a
// diamond when it only prints a message.
func (e *CodeEditor) drawBreakpoint(gtx layout.Context, cx, cy float32, line int) {
	r := float32(gtx.Dp(4))
	b, has := e.bpInfo[line]
	switch {
	case has && strings.TrimSpace(b.Log) != "":
		theme.FillPath(gtx, theme.Amber, func(p *clip.Path) {
			s := r + 1
			p.MoveTo(f32.Pt(cx, cy-s))
			p.LineTo(f32.Pt(cx+s, cy))
			p.LineTo(f32.Pt(cx, cy+s))
			p.LineTo(f32.Pt(cx-s, cy))
		})
		return
	}
	paint.FillShape(gtx.Ops, theme.Alpha(theme.BP, 0x40), clip.Ellipse(image.Rect(int(cx-r-2), int(cy-r-2), int(cx+r+2), int(cy+r+2))).Op(gtx.Ops))
	paint.FillShape(gtx.Ops, theme.BP, clip.Ellipse(image.Rect(int(cx-r), int(cy-r), int(cx+r), int(cy+r))).Op(gtx.Ops))
	if has { // condition / hit count: a light centre
		in := r * 0.45
		paint.FillShape(gtx.Ops, color.NRGBA{R: 255, G: 255, B: 255, A: 0xd0}, clip.Ellipse(image.Rect(int(cx-in), int(cy-in), int(cx+in), int(cy+in))).Op(gtx.Ops))
	}
}
