package radgix

import (
	"fmt"
	"radgin/i18n"
	"strings"
)

// Node is one piece of an extension's panel. An extension returns plain
// data (objects and arrays) and Radgin draws it with its own widgets; the
// extension never touches the drawing. Types:
//
//	heading  {text}                     a title
//	text     {text, dim}                a line (dim: grey)
//	button   {id, text}                 a button; clicking sends event(id, "")
//	input    {id, value, placeholder}   a one-line field; Enter sends event(id, value)
//	list     {id, items:[...]}          rows; clicking one sends event(id, "<index>")
//	table    {header:[...], rows:[[...]]}
//	row      {children:[...]}           left to right
//	column   {children:[...]}           top to bottom
//	separator {}
type Node struct {
	Type        string
	Text        string
	Dim         bool
	ID          string
	Value       string
	Placeholder string
	Items       []string
	Header      []string
	Rows        [][]string
	Children    []Node
}

const (
	maxNodes    = 400
	maxDepth    = 6
	maxText     = 2000
	maxListRows = 500
)

var nodeTypes = map[string]bool{"heading": true, "text": true, "button": true, "input": true,
	"list": true, "table": true, "row": true, "column": true, "separator": true}

// toNode checks and converts what a script returned (goja's Export()).
func toNode(v any) (Node, error) {
	n := 0
	return convNode(v, 0, &n)
}

func convNode(v any, depth int, count *int) (Node, error) {
	var nd Node
	m, ok := v.(map[string]any)
	if !ok {
		return nd, i18n.Errorf("部品は {type: …} の形のオブジェクトにしてください")
	}
	if *count++; *count > maxNodes {
		return nd, i18n.Errorf("部品が %d 個を超えています", maxNodes)
	}
	if depth > maxDepth {
		return nd, i18n.Errorf("部品の入れ子が %d 段を超えています", maxDepth)
	}
	nd.Type, _ = m["type"].(string)
	if !nodeTypes[nd.Type] {
		return nd, i18n.Errorf("知らない部品の種類: %q", nd.Type)
	}
	str := func(k string) string {
		s, _ := m[k].(string)
		if len(s) > maxText {
			s = s[:maxText]
		}
		return strings.ToValidUTF8(s, "")
	}
	nd.Text, nd.ID, nd.Value, nd.Placeholder = str("text"), str("id"), str("value"), str("placeholder")
	nd.Dim, _ = m["dim"].(bool)
	if (nd.Type == "button" || nd.Type == "input" || nd.Type == "list") && nd.ID == "" {
		return nd, i18n.Errorf("%s には id が要ります", nd.Type)
	}
	strs := func(k string) ([]string, error) {
		a, _ := m[k].([]any)
		if len(a) > maxListRows {
			return nil, i18n.Errorf("%s が %d 行を超えています", k, maxListRows)
		}
		return cells(a), nil
	}
	var err error
	if nd.Items, err = strs("items"); err != nil {
		return nd, err
	}
	if nd.Header, err = strs("header"); err != nil {
		return nd, err
	}
	rows := asSlice(m["rows"])
	if len(rows) > maxListRows {
		return nd, i18n.Errorf("rows が %d 行を超えています", maxListRows)
	}
	for _, r := range rows {
		nd.Rows = append(nd.Rows, cells(asSlice(r)))
	}
	for _, c := range asSlice(m["children"]) {
		ch, err := convNode(c, depth+1, count)
		if err != nil {
			return nd, err
		}
		nd.Children = append(nd.Children, ch)
	}
	return nd, nil
}

func asSlice(v any) []any {
	a, _ := v.([]any)
	return a
}

// cells turns script values into the strings of a list or table: numbers and
// booleans are written out, anything else that is not a string is empty.
func cells(a []any) []string {
	out := make([]string, 0, len(a))
	for _, x := range a {
		var s string
		switch v := x.(type) {
		case string:
			s = v
		case int64, float64, bool:
			s = fmt.Sprint(v)
		}
		if len(s) > maxText {
			s = s[:maxText]
		}
		out = append(out, strings.ToValidUTF8(s, ""))
	}
	return out
}
