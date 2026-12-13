package main

import (
	"encoding/base64"
	"encoding/json"
	"image"
	"strings"

	"gioui.org/layout"
	"gioui.org/widget"

	"radgin/theme"
)

// ---------------------------------------------------------------- the notebook's variables (with shapes and dtypes for arrays and tensors)

type nbVar struct{ Name, Type, Shape, DType, Value string }

type nbVarsUI struct {
	open bool
	bTog widget.Clickable
	vars []nbVar
	busy bool
	err  string
	list layout.List
	ver  int // the cell run count the list is for
	runs int // bumped when a cell finishes
}

// varsExpr lists the user's globals as base64 JSON (so the repr is plain).
const varsExpr = `__import__('base64').b64encode(__import__('json').dumps([[k, type(v).__name__, (str(tuple(v.shape)) if hasattr(v, 'shape') and not callable(v.shape) else (str(len(v)) if hasattr(v, '__len__') and not isinstance(v, (str, bytes)) and not isinstance(v, type) else '')), (str(v.dtype) if hasattr(v, 'dtype') else ''), (lambda r: r if len(r) <= 120 else r[:120] + '…')(' '.join(repr(v).split()))] for k, v in list(globals().items()) if not k.startswith('_') and k not in ('In', 'Out', 'exit', 'quit', 'get_ipython', 'open') and type(v).__name__ not in ('module', 'function', 'type', 'builtin_function_or_method', 'method', 'ABCMeta')], ensure_ascii=False).encode()).decode()`

// parseVars reads what varsExpr gives: a Python repr of a base64 string.
func parseVars(repr string) ([]nbVar, bool) {
	s := strings.Trim(repr, `'"`)
	b, err := base64.StdEncoding.DecodeString(s)
	if err != nil {
		return nil, false
	}
	var rows [][]string
	if json.Unmarshal(b, &rows) != nil {
		return nil, false
	}
	out := make([]nbVar, 0, len(rows))
	for _, r := range rows {
		if len(r) == 5 {
			out = append(out, nbVar{r[0], r[1], r[2], r[3], r[4]})
		}
	}
	return out, true
}

// refreshVars asks the kernel for its variables (Python kernels only).
func (u *UI) refreshVars(nb *notebook) {
	v := &nb.vars
	if nb.k == nil || v.busy || !strings.Contains(strings.ToLower(nb.kLang), "python") {
		return
	}
	v.busy, v.ver = true, v.runs
	nb.k.Eval(varsExpr, func(repr string, ok bool) {
		vars, good := parseVars(repr)
		u.post(func() {
			v.busy = false
			if !ok || !good {
				v.err = tr("変数を読めませんでした")
				return
			}
			v.vars, v.err = vars, ""
		})
	})
}

// varsPanel is the list at the notebook's right.
func (u *UI) varsPanel(gtx layout.Context, nb *notebook) layout.Dimensions {
	v := &nb.vars
	size := gtx.Constraints.Max
	theme.Fill(gtx, image.Rectangle{Max: size}, theme.Bg2)
	theme.Fill(gtx, image.Rect(0, 0, 1, size.Y), theme.Line)
	if v.ver != v.runs {
		u.refreshVars(nb)
	}
	pad := gtx.Dp(10)
	msg := ""
	switch {
	case nb.k == nil:
		msg = tr("カーネルを起動すると、変数が出ます")
	case !strings.Contains(strings.ToLower(nb.kLang), "python"):
		msg = tr("Python のカーネルだけで使えます")
	case v.err != "":
		msg = v.err
	case len(v.vars) == 0:
		msg = tr("変数はまだありません")
	}
	theme.At(gtx, pad, gtx.Dp(8), func(gtx layout.Context) layout.Dimensions {
		return theme.Label(gtx, u.f.Shaper, u.f.UIBold, 12, theme.Fg2, tr("変数"))
	})
	if msg != "" {
		theme.At(gtx, pad, gtx.Dp(32), func(gtx layout.Context) layout.Dimensions {
			gtx.Constraints.Max.X = size.X - 2*pad
			return theme.WrapLabel(gtx, u.f.Shaper, u.f.UI, 12, theme.Fg3, msg)
		})
		return layout.Dimensions{Size: size}
	}
	v.list.Axis = layout.Vertical
	y := gtx.Dp(30)
	theme.At(gtx, 0, y, func(gtx layout.Context) layout.Dimensions {
		gtx.Constraints = layout.Exact(image.Pt(size.X, size.Y-y))
		return v.list.Layout(gtx, len(v.vars), func(gtx layout.Context, i int) layout.Dimensions {
			x := v.vars[i]
			h := gtx.Dp(44)
			if i%2 == 1 {
				theme.Fill(gtx, image.Rect(0, 0, size.X, h), theme.Alpha(theme.Bg3, 0x80))
			}
			head := x.Name + "  "
			meta := x.Type
			if x.Shape != "" {
				meta += " " + x.Shape
			}
			if x.DType != "" {
				meta += " " + x.DType
			}
			d := theme.Measure(gtx, func(gtx layout.Context) layout.Dimensions {
				return theme.Label(gtx, u.f.Shaper, u.f.Mono, 12, theme.SynFunc, head)
			})
			theme.At(gtx, pad, gtx.Dp(4), func(gtx layout.Context) layout.Dimensions {
				return theme.Label(gtx, u.f.Shaper, u.f.Mono, 12, theme.SynFunc, head)
			})
			theme.At(gtx, pad+d.Size.X, gtx.Dp(5), func(gtx layout.Context) layout.Dimensions {
				gtx.Constraints.Max.X = max(size.X-pad*2-d.Size.X, 0)
				return theme.Label(gtx, u.f.Shaper, u.f.UI, 11.5, theme.SynType, meta)
			})
			theme.At(gtx, pad, gtx.Dp(23), func(gtx layout.Context) layout.Dimensions {
				gtx.Constraints.Max.X = size.X - pad*2
				return theme.Label(gtx, u.f.Shaper, u.f.Mono, 11, theme.Fg3, x.Value)
			})
			return layout.Dimensions{Size: image.Pt(size.X, h)}
		})
	})
	return layout.Dimensions{Size: size}
}
