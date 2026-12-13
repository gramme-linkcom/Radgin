package jupyter

import (
	"bytes"
	"encoding/json"
	"errors"
	"image"
	"radgin/i18n"
	"sort"
	"strings"
	"time"

	"gioui.org/op/paint"
)

// ---------------------------------------------------------------- .ipynb files (nbformat 4)
//
// Cells keep their JSON objects so that fields Radgin does not know (cell
// metadata, attachments, widget state...) are written back unchanged.

type Output struct {
	Raw map[string]any
	// decoded once for drawing
	Text    string     // stream text, text/plain, or the traceback
	Spans   []ANSISpan // the same text in colour, when it had escape sequences (ansi.go)
	IsErr   bool
	ImgSize image.Point // an image output (IsImage): its size in pixels
	HTML    bool        // only HTML / other rich data that is not shown

	// an image is decoded only while it is drawn (images.go)
	imgMime        string
	imgBad         bool
	img            *paint.ImageOp
	imgW, imgBytes int
	imgUse         int
	imgAt          time.Time
}

type File struct {
	Raw   map[string]any // the notebook without its cells
	Cells []map[string]any
}

func SourceText(v any) string {
	switch s := v.(type) {
	case string:
		return s
	case []any:
		var b strings.Builder
		for _, x := range s {
			if t, ok := x.(string); ok {
				b.WriteString(t)
			}
		}
		return b.String()
	}
	return ""
}

// SplitSource turns text into nbformat's list of lines (each keeping its \n).
func SplitSource(s string) []any {
	out := []any{}
	for len(s) > 0 {
		i := strings.IndexByte(s, '\n')
		if i < 0 {
			out = append(out, s)
			break
		}
		out = append(out, s[:i+1])
		s = s[i+1:]
	}
	return out
}

func Parse(b []byte) (*File, error) {
	var raw map[string]any
	if len(bytes.TrimSpace(b)) == 0 {
		raw = map[string]any{}
	} else if err := json.Unmarshal(b, &raw); err != nil {
		return nil, errors.New(i18n.T("ノートブックを読めません: ") + err.Error())
	}
	nb := &File{Raw: raw}
	if cs, ok := raw["cells"].([]any); ok {
		for _, c := range cs {
			if m, ok := c.(map[string]any); ok {
				nb.Cells = append(nb.Cells, m)
			}
		}
	} else if ws, ok := raw["worksheets"].([]any); ok && len(ws) > 0 { // nbformat 3
		if w, ok := ws[0].(map[string]any); ok {
			if cs, ok := w["cells"].([]any); ok {
				for _, c := range cs {
					if m, ok := c.(map[string]any); ok {
						if m["cell_type"] == "code" {
							m["source"] = m["input"]
						}
						nb.Cells = append(nb.Cells, m)
					}
				}
			}
		}
		delete(raw, "worksheets")
	}
	delete(raw, "cells")
	if _, ok := raw["metadata"].(map[string]any); !ok {
		raw["metadata"] = map[string]any{}
	}
	raw["nbformat"] = 4
	if _, ok := raw["nbformat_minor"]; !ok {
		raw["nbformat_minor"] = 5
	}
	return nb, nil
}

// Encode writes the notebook as Jupyter does (one-space indent,
// sorted keys, trailing newline).
func Encode(raw map[string]any, cells []map[string]any) []byte {
	m := map[string]any{}
	for k, v := range raw {
		m[k] = v
	}
	cs := make([]any, len(cells))
	for i, c := range cells {
		cs[i] = c
	}
	m["cells"] = cs
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	enc.SetIndent("", " ")
	enc.Encode(m)
	return buf.Bytes()
}

func DecodeOutput(raw map[string]any) *Output {
	o := &Output{Raw: raw}
	switch raw["output_type"] {
	case "stream":
		o.setText(SourceText(raw["text"]))
		o.IsErr = raw["name"] == "stderr"
	case "error":
		var tb []string
		if a, ok := raw["traceback"].([]any); ok {
			for _, x := range a {
				if s, ok := x.(string); ok {
					tb = append(tb, s)
				}
			}
		}
		o.setText(strings.Join(tb, "\n"))
		if o.Text == "" {
			en, _ := raw["ename"].(string)
			ev, _ := raw["evalue"].(string)
			o.Text = en + ": " + ev
		}
		o.IsErr = true
	case "execute_result", "display_data", "update_display_data":
		data, _ := raw["data"].(map[string]any)
		for _, mt := range []string{"image/png", "image/jpeg"} {
			if v, ok := data[mt]; ok && o.setImage(mt, SourceText(v)) {
				return o
			}
		}
		if v, ok := data["text/plain"]; ok {
			o.setText(SourceText(v))
		} else if v, ok := data["text/markdown"]; ok {
			o.Text = SourceText(v)
		} else if len(data) > 0 {
			var kinds []string
			for k := range data {
				kinds = append(kinds, k)
			}
			sort.Strings(kinds)
			o.Text = i18n.Tf("（%s の出力は表示できません）", strings.Join(kinds, ", "))
			o.HTML = true
		}
	}
	return o
}

// StripANSI removes colour escape sequences (tracebacks are coloured).
func StripANSI(s string) string {
	if !strings.Contains(s, "\x1b") {
		return s
	}
	var b strings.Builder
	for i := 0; i < len(s); i++ {
		if s[i] == 0x1b && i+1 < len(s) && s[i+1] == '[' {
			j := i + 2
			for j < len(s) && (s[j] < 0x40 || s[j] > 0x7e) {
				j++
			}
			i = j
			continue
		}
		b.WriteByte(s[i])
	}
	return b.String()
}

// NewNotebookJSON is an empty notebook with one code cell.
func NewNotebookJSON() []byte {
	return []byte(`{"cells":[{"cell_type":"code","execution_count":null,"metadata":{},"outputs":[],"source":[]}],"metadata":{"language_info":{"name":"python"}},"nbformat":4,"nbformat_minor":5}`)
}

// CollapseCR applies carriage returns the way a terminal would (progress bars).
func CollapseCR(s string) string {
	if !strings.Contains(s, "\r") {
		return s
	}
	s = strings.ReplaceAll(s, "\r\n", "\n")
	ls := strings.Split(s, "\n")
	for i, l := range ls {
		if j := strings.LastIndexByte(strings.TrimRight(l, "\r"), '\r'); j >= 0 {
			ls[i] = l[j+1:]
		}
	}
	return strings.Join(ls, "\n")
}
