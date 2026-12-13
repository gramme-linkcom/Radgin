package main

import (
	"bytes"
	"encoding/binary"
	"encoding/csv"
	"encoding/json"
	"fmt"
	"image"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"

	"gioui.org/io/event"
	"gioui.org/io/key"
	"gioui.org/io/pointer"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/op/clip"
	"gioui.org/unit"
	"gioui.org/widget"

	"radgin/core"
	"radgin/theme"
)

// ---------------------------------------------------------------- data files: .jsonl, .csv, .safetensors
//
// A data file is shown as a table, one record a row, and the record under
// the caret in full below it. Line files (jsonl, csv) are mapped, not read,
// and indexed in the background keeping only every 256th line's start, so a
// file of many GB costs a few MB. A safetensors file's header (the tensors'
// names, types and shapes) is read; the weights are not.

const (
	dataJSONL = iota
	dataCSV
	dataST
)

const dataStride = 256 // a line start is kept for every dataStride lines

func dataKind(path string) (int, bool) {
	switch strings.ToLower(filepath.Ext(path)) {
	case ".jsonl", ".ndjson":
		return dataJSONL, true
	case ".csv", ".tsv":
		return dataCSV, true
	case ".safetensors", ".pt", ".pth", ".ckpt", ".bin", ".onnx":
		if ext := strings.ToLower(filepath.Ext(path)); ext == ".bin" && !isZip(path) {
			return 0, false // a .bin that is not a PyTorch zip: the binary editor
		}
		return dataST, true
	}
	return 0, false
}

type stTensor struct {
	name, dtype string
	shape       []int64
	params      int64
	bytes       int64
}

type dataView struct {
	path string
	kind int
	data []byte
	size int64
	sep  rune // csv: ',' or '\t'

	mu     sync.Mutex
	starts []int64 // the start of every dataStride-th line
	nrows  atomic.Int64
	done   atomic.Bool
	stop   atomic.Bool

	header []string // csv: the first line's fields
	colW   []int
	tens   []stTensor
	sum    []string // safetensors: the summary lines
	err    string

	top, cur int64
	rows     int
	hx       int // horizontal scroll, px
	sbar     widget.Scrollbar
	detail   layout.List
	detFor   int64
	detLines []string
	bText    widget.Clickable
	focus    bool
	stats    statsUI // gen_datastats.go
	graph    graphUI // model files: the flowchart (ml_graphview.go)
}

func openData(path string, kind int) (*dataView, error) {
	fi, err := os.Stat(path)
	if err != nil {
		return nil, err
	}
	d := &dataView{path: path, kind: kind, size: fi.Size(), focus: true, detFor: -1, sep: ','}
	d.detail.Axis = layout.Vertical
	if strings.EqualFold(filepath.Ext(path), ".tsv") {
		d.sep = '\t'
	}
	if kind == dataST {
		d.readModel()
		d.done.Store(true)
		return d, nil
	}
	if d.size > 0 {
		if d.data, err = core.MapFileRO(path); err != nil {
			return nil, err
		}
	}
	d.starts = []int64{0}
	if kind == dataCSV {
		first := d.line(0)
		d.header = d.fields(first)
	}
	go d.index()
	return d, nil
}

func (d *dataView) close() {
	d.stop.Store(true)
	d.mu.Lock()
	if d.data != nil {
		core.UnmapFile(d.data)
		d.data = nil
	}
	d.mu.Unlock()
}

// index counts the lines, keeping every dataStride-th start.
func (d *dataView) index() {
	d.mu.Lock()
	data := d.data
	d.mu.Unlock()
	var n int64
	pos := 0
	for pos < len(data) {
		if n%4096 == 0 && d.stop.Load() {
			return
		}
		i := bytes.IndexByte(data[pos:], '\n')
		next := len(data)
		if i >= 0 {
			next = pos + i + 1
		}
		n++
		pos = next
		if n%dataStride == 0 && pos < len(data) {
			d.mu.Lock()
			d.starts = append(d.starts, int64(pos))
			d.mu.Unlock()
		}
		if n%65536 == 0 {
			d.nrows.Store(n)
		}
	}
	d.nrows.Store(n)
	d.done.Store(true)
}

// line is line n (from 0) without its end.
func (d *dataView) line(n int64) []byte {
	d.mu.Lock()
	defer d.mu.Unlock()
	k := n / dataStride
	if d.data == nil || k >= int64(len(d.starts)) {
		return nil
	}
	pos := int(d.starts[k])
	for i := k * dataStride; i < n; i++ {
		j := bytes.IndexByte(d.data[pos:], '\n')
		if j < 0 {
			return nil
		}
		pos += j + 1
	}
	end := len(d.data)
	if j := bytes.IndexByte(d.data[pos:], '\n'); j >= 0 {
		end = pos + j
	}
	return bytes.TrimRight(d.data[pos:end], "\r")
}

func (d *dataView) fields(b []byte) []string {
	r := csv.NewReader(bytes.NewReader(b))
	r.Comma, r.LazyQuotes, r.FieldsPerRecord = d.sep, true, -1
	f, err := r.Read()
	if err != nil {
		return []string{string(b)}
	}
	return f
}

// count is the number of rows to show (csv: the header is not one).
func (d *dataView) count() int64 {
	if d.kind == dataST {
		return int64(len(d.tens))
	}
	n := d.nrows.Load()
	if d.kind == dataCSV {
		n--
	}
	return max(n, 0)
}

// cells is row i as the table's cells.
func (d *dataView) cells(i int64) []string {
	switch d.kind {
	case dataST:
		t := d.tens[i]
		return []string{t.name, t.dtype, shapeText(t.shape), humanCount(t.params), humanBytes(t.bytes)}
	case dataCSV:
		return d.fields(d.line(i + 1))
	}
	l := d.line(i)
	if len(l) > 600 {
		l = l[:600]
	}
	return []string{string(l)}
}

// details is row i in full, one line of text each.
func (d *dataView) details(i int64) []string {
	switch d.kind {
	case dataST:
		t := d.tens[i]
		return []string{t.name, tr("型: ") + t.dtype, tr("形: ") + shapeText(t.shape), tr("要素数: ") + strconv.FormatInt(t.params, 10), tr("大きさ: ") + humanBytes(t.bytes)}
	case dataCSV:
		f := d.fields(d.line(i + 1))
		var out []string
		for k, v := range f {
			name := strconv.Itoa(k + 1)
			if k < len(d.header) {
				name = d.header[k]
			}
			out = append(out, name+": "+v)
		}
		return out
	}
	l := d.line(i)
	if len(l) > 1<<20 {
		return []string{tr("（1 MB を超える行なので整形しません）"), string(l[:4096]) + "…"}
	}
	var b bytes.Buffer
	if json.Indent(&b, l, "", "  ") != nil {
		return []string{tr("（JSON として読めません）"), string(l)}
	}
	return strings.Split(b.String(), "\n")
}

func (d *dataView) columns() []string {
	switch d.kind {
	case dataST:
		return []string{tr("名前"), tr("型"), tr("形"), tr("要素数"), tr("大きさ")}
	case dataCSV:
		return d.header
	}
	return []string{tr("内容")}
}

// ---------------------------------------------------------------- safetensors

func (d *dataView) readST() {
	f, err := os.Open(d.path)
	if err != nil {
		d.err = err.Error()
		return
	}
	defer f.Close()
	var hl [8]byte
	if _, err := f.ReadAt(hl[:], 0); err != nil {
		d.err = tr("safetensors のヘッダを読めません")
		return
	}
	n := binary.LittleEndian.Uint64(hl[:])
	if n == 0 || n > 100<<20 || int64(n)+8 > d.size {
		d.err = tr("safetensors のヘッダの長さがおかしいです")
		return
	}
	hb := make([]byte, n)
	if _, err := f.ReadAt(hb, 8); err != nil {
		d.err = err.Error()
		return
	}
	d.tens, d.sum, err = parseST(hb)
	if err != nil {
		d.err = err.Error()
	}
}

var stDtypeBytes = map[string]int64{"F64": 8, "I64": 8, "U64": 8, "F32": 4, "I32": 4, "U32": 4, "F16": 2, "BF16": 2, "I16": 2, "U16": 2,
	"F8_E4M3": 1, "F8_E5M2": 1, "I8": 1, "U8": 1, "BOOL": 1}

func parseST(hb []byte) ([]stTensor, []string, error) {
	var raw map[string]json.RawMessage
	if err := json.Unmarshal(hb, &raw); err != nil {
		return nil, nil, fmt.Errorf(tr("safetensors のヘッダを読めません: %v"), err)
	}
	var ts []stTensor
	var meta map[string]string
	var total, totalB int64
	types := map[string]int64{}
	for name, v := range raw {
		if name == "__metadata__" {
			json.Unmarshal(v, &meta)
			continue
		}
		var t struct {
			Dtype   string  `json:"dtype"`
			Shape   []int64 `json:"shape"`
			Offsets []int64 `json:"data_offsets"`
		}
		if json.Unmarshal(v, &t) != nil {
			continue
		}
		p := int64(1)
		for _, s := range t.Shape {
			p *= s
		}
		b := p * stDtypeBytes[t.Dtype]
		if len(t.Offsets) == 2 {
			b = t.Offsets[1] - t.Offsets[0]
		}
		ts = append(ts, stTensor{name: name, dtype: t.Dtype, shape: t.Shape, params: p, bytes: b})
		total += p
		totalB += b
		types[t.Dtype] += p
	}
	sort.Slice(ts, func(i, j int) bool { return naturalLess(ts[i].name, ts[j].name) })
	sum := []string{fmt.Sprintf(tr("テンソル %d 個　パラメータ %s（%d）　重み %s"), len(ts), humanCount(total), total, humanBytes(totalB))}
	var tl []string
	for k, v := range types {
		tl = append(tl, fmt.Sprintf("%s %s", k, humanCount(v)))
	}
	sort.Strings(tl)
	if len(tl) > 0 {
		sum = append(sum, tr("型ごと: ")+strings.Join(tl, "　"))
	}
	var mk []string
	for k, v := range meta {
		if len(v) > 80 {
			v = v[:80] + "…"
		}
		mk = append(mk, k+"="+v)
	}
	sort.Strings(mk)
	if len(mk) > 0 {
		sum = append(sum, "metadata: "+strings.Join(mk, "　"))
	}
	return ts, sum, nil
}

// naturalLess orders "layers.2" before "layers.10".
func naturalLess(a, b string) bool {
	for a != "" && b != "" {
		da, db := digits(a), digits(b)
		if da > 0 && db > 0 {
			na, _ := strconv.Atoi(a[:da])
			nb, _ := strconv.Atoi(b[:db])
			if na != nb {
				return na < nb
			}
			a, b = a[da:], b[db:]
			continue
		}
		if a[0] != b[0] {
			return a[0] < b[0]
		}
		a, b = a[1:], b[1:]
	}
	return len(a) < len(b)
}

func digits(s string) int {
	i := 0
	for i < len(s) && i < 9 && s[i] >= '0' && s[i] <= '9' {
		i++
	}
	return i
}

func shapeText(s []int64) string {
	p := make([]string, len(s))
	for i, v := range s {
		p[i] = strconv.FormatInt(v, 10)
	}
	return "[" + strings.Join(p, ", ") + "]"
}

func humanCount(n int64) string {
	switch {
	case n >= 1e9:
		return fmt.Sprintf("%.2fB", float64(n)/1e9)
	case n >= 1e6:
		return fmt.Sprintf("%.2fM", float64(n)/1e6)
	case n >= 1e3:
		return fmt.Sprintf("%.1fK", float64(n)/1e3)
	}
	return strconv.FormatInt(n, 10)
}

func humanBytes(n int64) string {
	switch {
	case n >= 1<<30:
		return fmt.Sprintf("%.2f GB", float64(n)/(1<<30))
	case n >= 1<<20:
		return fmt.Sprintf("%.1f MB", float64(n)/(1<<20))
	case n >= 1<<10:
		return fmt.Sprintf("%.1f KB", float64(n)/(1<<10))
	}
	return fmt.Sprintf("%d B", n)
}

// ---------------------------------------------------------------- drawing

func (d *dataView) moveTo(i int64) {
	n := d.count()
	d.cur = min(max(i, 0), max(n-1, 0))
	if d.cur < d.top {
		d.top = d.cur
	} else if d.rows > 0 && d.cur >= d.top+int64(d.rows) {
		d.top = d.cur - int64(d.rows) + 1
	}
}

func (d *dataView) scrollTo(top int64) {
	d.top = min(max(top, 0), max(d.count()-int64(max(d.rows, 1)), 0))
}

func (u *UI) dataKeys(gtx layout.Context, d *dataView) {
	for {
		ev, ok := gtx.Event(
			key.FocusFilter{Target: d},
			key.Filter{Focus: d, Name: key.NameUpArrow}, key.Filter{Focus: d, Name: key.NameDownArrow},
			key.Filter{Focus: d, Name: key.NamePageUp}, key.Filter{Focus: d, Name: key.NamePageDown},
			key.Filter{Focus: d, Name: key.NameHome, Optional: key.ModShortcut}, key.Filter{Focus: d, Name: key.NameEnd, Optional: key.ModShortcut},
			key.Filter{Focus: d, Name: key.NameLeftArrow}, key.Filter{Focus: d, Name: key.NameRightArrow},
		)
		if !ok {
			break
		}
		e, ok := ev.(key.Event)
		if !ok || e.State != key.Press {
			continue
		}
		page := int64(max(d.rows-1, 1))
		switch e.Name {
		case key.NameUpArrow:
			d.moveTo(d.cur - 1)
		case key.NameDownArrow:
			d.moveTo(d.cur + 1)
		case key.NamePageUp:
			d.scrollTo(d.top - page)
			d.moveTo(d.cur - page)
		case key.NamePageDown:
			d.scrollTo(d.top + page)
			d.moveTo(d.cur + page)
		case key.NameHome:
			d.moveTo(0)
		case key.NameEnd:
			d.moveTo(d.count() - 1)
		case key.NameLeftArrow:
			d.hx = max(d.hx-gtx.Dp(80), 0)
		case key.NameRightArrow:
			d.hx += gtx.Dp(80)
		}
	}
}

func (u *UI) dataView(gtx layout.Context, t *genTab) layout.Dimensions {
	d := t.data
	size := gtx.Constraints.Max
	theme.Fill(gtx, image.Rectangle{Max: size}, theme.Bg1)
	if d.focus {
		gtx.Execute(key.FocusCmd{Tag: d})
		d.focus = false
	}
	if d.bText.Clicked(gtx) {
		u.reopenAsText(t)
		return layout.Dimensions{Size: size}
	}
	u.dataKeys(gtx, d)
	fsz := unit.Sp(12.5)
	lineH := gtx.Dp(22)
	pad := gtx.Dp(10)

	// the header line: what the file holds
	headH := gtx.Dp(30)
	theme.Fill(gtx, image.Rect(0, 0, size.X, headH), theme.Bg2)
	theme.Fill(gtx, image.Rect(0, headH-1, size.X, headH), theme.Line)
	info := ""
	switch {
	case d.err != "":
		info = d.err
	case d.kind == dataST:
		if len(d.sum) > 0 {
			info = d.sum[0]
		}
	default:
		n := strconv.FormatInt(d.count(), 10)
		if !d.done.Load() {
			n += tr(" 行以上（数えています…）")
		} else {
			n += tr(" 行")
		}
		info = n + "　" + humanBytes(d.size)
	}
	theme.At(gtx, pad, (headH-gtx.Dp(16))/2, func(gtx layout.Context) layout.Dimensions {
		return theme.Label(gtx, u.f.Shaper, u.f.UI, 12.5, theme.Fg2, info)
	})
	if d.stats.bTog.Clicked(gtx) {
		d.stats.on = !d.stats.on
	}
	if d.kind != dataST || len(d.tens) > 0 {
		bw := gtx.Dp(110)
		label := tr("統計・グラフ")
		if d.stats.on {
			label = tr("表に戻る")
		} else if d.kind == dataST {
			label = tr("構造（図）")
		}
		theme.At(gtx, size.X-bw-gtx.Dp(140)-pad, gtx.Dp(4), func(gtx layout.Context) layout.Dimensions {
			return d.stats.bTog.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				r := image.Rect(0, 0, bw, headH-gtx.Dp(8))
				c := theme.Bg3
				if d.stats.bTog.Hovered() || d.stats.on {
					c = theme.Bg4
				}
				theme.FillRound(gtx, r, gtx.Dp(4), c)
				theme.At(gtx, gtx.Dp(10), (r.Dy()-gtx.Dp(15))/2, func(gtx layout.Context) layout.Dimensions {
					return theme.Label(gtx, u.f.Shaper, u.f.UI, 12, theme.Fg, label)
				})
				return layout.Dimensions{Size: r.Size()}
			})
		})
	}
	if d.stats.on && d.kind != dataST {
		u.statsView(gtx, d, headH)
		return layout.Dimensions{Size: size}
	}
	if d.stats.on && d.kind == dataST {
		u.modelChart(gtx, d, headH)
		return layout.Dimensions{Size: size}
	}
	if d.kind != dataST && d.size <= maxOpenBytes {
		bw := gtx.Dp(130)
		theme.At(gtx, size.X-bw-pad, gtx.Dp(4), func(gtx layout.Context) layout.Dimensions {
			return d.bText.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				r := image.Rect(0, 0, bw, headH-gtx.Dp(8))
				c := theme.Bg3
				if d.bText.Hovered() {
					c = theme.Bg4
				}
				theme.FillRound(gtx, r, gtx.Dp(4), c)
				theme.At(gtx, gtx.Dp(10), (r.Dy()-gtx.Dp(15))/2, func(gtx layout.Context) layout.Dimensions {
					return theme.Label(gtx, u.f.Shaper, u.f.UI, 12, theme.Fg, tr("テキストとして開く"))
				})
				return layout.Dimensions{Size: r.Size()}
			})
		})
	}
	y0 := headH
	if d.kind == dataST && len(d.sum) > 1 {
		for _, s := range d.sum[1:] {
			s := s
			theme.At(gtx, pad, y0+gtx.Dp(4), func(gtx layout.Context) layout.Dimensions {
				return theme.Label(gtx, u.f.Shaper, u.f.UI, 12, theme.Fg3, s)
			})
			y0 += gtx.Dp(22)
		}
		theme.Fill(gtx, image.Rect(0, y0, size.X, y0+1), theme.Line)
	}

	// the split: the table above, the record below
	detH := (size.Y - y0) * 2 / 5
	tableH := size.Y - y0 - detH
	cols := d.columns()
	numW := gtx.Dp(70)
	if len(d.colW) != len(cols) {
		d.colW = make([]int, len(cols))
		for c, name := range cols {
			w := theme.Measure(gtx, func(gtx layout.Context) layout.Dimensions {
				return theme.Label(gtx, u.f.Shaper, u.f.UIBold, fsz, theme.Fg, name)
			}).Size.X
			for i := int64(0); i < min(d.count(), 40); i++ {
				cs := d.cells(i)
				if c < len(cs) {
					s := cs[c]
					w = max(w, theme.Measure(gtx, func(gtx layout.Context) layout.Dimensions {
						return theme.Label(gtx, u.f.Shaper, u.f.Mono, fsz, theme.Fg, s)
					}).Size.X)
				}
			}
			d.colW[c] = min(max(w+gtx.Dp(20), gtx.Dp(60)), gtx.Dp(360))
		}
		if len(cols) == 1 {
			d.colW[0] = 1 << 20
		}
		if d.kind == dataST {
			d.colW[0] = max(d.colW[0], gtx.Dp(200))
		}
	}
	func() {
		gtx := gtx
		defer op.Offset(image.Pt(0, y0)).Push(gtx.Ops).Pop()
		defer clip.Rect{Max: image.Pt(size.X, tableH)}.Push(gtx.Ops).Pop()
		d.rows = max((tableH-lineH)/lineH, 1)
		// the mouse
		event.Op(gtx.Ops, d)
		for {
			ev, ok := gtx.Event(pointer.Filter{Target: d, Kinds: pointer.Press | pointer.Scroll,
				ScrollY: pointer.ScrollRange{Min: -1 << 20, Max: 1 << 20}, ScrollX: pointer.ScrollRange{Min: -1 << 20, Max: 1 << 20}})
			if !ok {
				break
			}
			e, ok := ev.(pointer.Event)
			if !ok {
				continue
			}
			switch e.Kind {
			case pointer.Scroll:
				if e.Scroll.X != 0 || e.Modifiers.Contain(key.ModShift) {
					dx := e.Scroll.X
					if dx == 0 {
						dx = e.Scroll.Y
					}
					d.hx = max(d.hx+int(dx), 0)
				} else {
					n := int64(e.Scroll.Y / float32(lineH))
					if n == 0 {
						n = int64(sign(e.Scroll.Y))
					}
					d.scrollTo(d.top + n*3)
				}
			case pointer.Press:
				gtx.Execute(key.FocusCmd{Tag: d})
				if r := int(e.Position.Y) - lineH; r >= 0 {
					d.moveTo(d.top + int64(r/lineH))
				}
			}
		}
		// the column heads
		theme.Fill(gtx, image.Rect(0, 0, size.X, lineH), theme.Bg2)
		x := numW - d.hx
		for c, name := range cols {
			name, cx := name, x
			if cx+d.colW[c] > numW && cx < size.X {
				theme.At(gtx, cx+gtx.Dp(8), (lineH-gtx.Dp(16))/2, func(gtx layout.Context) layout.Dimensions {
					return theme.Label(gtx, u.f.Shaper, u.f.UIBold, fsz, theme.Fg, name)
				})
			}
			x += d.colW[c]
		}
		theme.Fill(gtx, image.Rect(0, lineH-1, size.X, lineH), theme.Fg4)
		// the rows
		n := d.count()
		for r := 0; r < d.rows; r++ {
			i := d.top + int64(r)
			if i >= n {
				break
			}
			y := lineH + r*lineH
			if i == d.cur {
				theme.Fill(gtx, image.Rect(0, y, size.X, y+lineH), theme.RGB(0x2c3446))
			} else if i%2 == 1 {
				theme.Fill(gtx, image.Rect(0, y, size.X, y+lineH), theme.RGB(0x1b1c20))
			}
			cs := d.cells(i)
			x := numW - d.hx
			for c := range cols {
				if c < len(cs) && x+d.colW[c] > numW && x < size.X {
					s, cx, w := cs[c], x, d.colW[c]
					func() {
						st := op.Offset(image.Pt(cx+gtx.Dp(8), y+(lineH-gtx.Dp(16))/2)).Push(gtx.Ops)
						defer st.Pop()
						cl := clip.Rect{Min: image.Pt(numW-cx-gtx.Dp(8), -2), Max: image.Pt(w-gtx.Dp(14), gtx.Dp(20))}.Push(gtx.Ops)
						defer cl.Pop()
						theme.Label(gtx, u.f.Shaper, u.f.Mono, fsz, theme.Fg, s)
					}()
				}
				x += d.colW[c]
			}
			// the row number, over the cells that scrolled left
			theme.Fill(gtx, image.Rect(0, y, numW, y+lineH), theme.Bg1)
			if i == d.cur {
				theme.Fill(gtx, image.Rect(0, y, numW, y+lineH), theme.RGB(0x2c3446))
			}
			num := strconv.FormatInt(i+1, 10)
			theme.At(gtx, gtx.Dp(8), y+(lineH-gtx.Dp(16))/2, func(gtx layout.Context) layout.Dimensions {
				return theme.Label(gtx, u.f.Shaper, u.f.Mono, fsz, theme.Fg3, num)
			})
		}
		theme.Fill(gtx, image.Rect(numW-1, 0, numW, tableH), theme.Line)
		// the scrollbar
		if n > int64(d.rows) {
			start := float32(d.top) / float32(n)
			end := min(start+float32(d.rows)/float32(n), 1)
			d.sbar.Update(gtx, layout.Vertical, start, end)
			if dd := d.sbar.ScrollDistance(); dd != 0 {
				d.scrollTo(d.top + int64(dd*float32(n)))
			}
			w := gtx.Dp(10)
			h := tableH - lineH
			st := op.Offset(image.Pt(size.X-w, lineH)).Push(gtx.Ops)
			tc := clip.Rect{Max: image.Pt(w, h)}.Push(gtx.Ops)
			d.sbar.AddTrack(gtx.Ops)
			tc.Pop()
			top := int(start * float32(h))
			bot := max(int(end*float32(h)), top+gtx.Dp(24))
			thumb := image.Rect(gtx.Dp(2), top, w-gtx.Dp(2), min(bot, h))
			col := theme.RGB(0x4a4b52)
			if d.sbar.IndicatorHovered() || d.sbar.Dragging() {
				col = theme.RGB(0x6a6b72)
			}
			theme.FillRound(gtx, thumb, gtx.Dp(3), col)
			ic := clip.Rect(thumb).Push(gtx.Ops)
			d.sbar.AddIndicator(gtx.Ops)
			d.sbar.AddDrag(gtx.Ops)
			ic.Pop()
			st.Pop()
		}
	}()

	// the record under the caret
	func() {
		gtx := gtx
		defer op.Offset(image.Pt(0, y0+tableH)).Push(gtx.Ops).Pop()
		gtx.Constraints = layout.Exact(image.Pt(size.X, detH))
		theme.Fill(gtx, image.Rect(0, 0, size.X, detH), theme.Bg0)
		theme.Fill(gtx, image.Rect(0, 0, size.X, 1), theme.Line)
		if d.count() == 0 {
			return
		}
		if d.detFor != d.cur {
			d.detFor, d.detLines = d.cur, d.details(d.cur)
			if len(d.detLines) > 20000 {
				d.detLines = append(d.detLines[:20000], "…")
			}
			d.detail.Position = layout.Position{}
		}
		layout.Inset{Top: 6, Left: 10, Right: 10, Bottom: 6}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
			return d.detail.Layout(gtx, len(d.detLines), func(gtx layout.Context, i int) layout.Dimensions {
				return theme.WrapLabel(gtx, u.f.Shaper, u.f.Mono, fsz, theme.Fg2, d.detLines[i])
			})
		})
	}()
	return layout.Dimensions{Size: size}
}

// openDataTab opens path in the data viewer.
func (u *UI) openDataTab(path string, kind int) (*genTab, error) {
	d, err := openData(path, kind)
	if err != nil {
		return nil, err
	}
	t := u.newTab(path)
	t.data = d
	return t, nil
}

// reopenAsText swaps a data tab for the text editor.
func (u *UI) reopenAsText(t *genTab) {
	g := &u.gen
	text, crlf, bom, err := readTextFile(t.path)
	if err != nil {
		u.status(err.Error(), msgBad)
		return
	}
	nt := u.newTab(t.path)
	nt.ed.SetFileBytes(text)
	nt.saved = nt.ed.Buf.Version
	nt.crlf, nt.bom = crlf, bom
	for i := range g.tabs {
		if g.tabs[i] == t {
			t.data.close()
			g.tabs[i] = nt
			u.selectTab(i)
		}
	}
}
