package core

import "strings"

// Minimal GDB/MI output parser.
// Values are: string, map[string]any (tuple) or []any (list).

type miRecord struct {
	token   int
	hasTok  bool
	kind    byte // '^' result, '*' exec async, '=' notify, '+' status, '~' console, '@' target, '&' log
	class   string
	results map[string]any
	text    string // for stream records
}

func parseMILine(line string) (miRecord, bool) {
	line = strings.TrimRight(line, "\r\n")
	if line == "" || strings.HasPrefix(line, "(gdb)") {
		return miRecord{}, false
	}
	var r miRecord
	i := 0
	for i < len(line) && line[i] >= '0' && line[i] <= '9' {
		r.token = r.token*10 + int(line[i]-'0')
		r.hasTok = true
		i++
	}
	if i >= len(line) {
		return miRecord{}, false
	}
	r.kind = line[i]
	i++
	switch r.kind {
	case '~', '@', '&':
		p := &miParser{s: line, i: i}
		if i < len(line) && line[i] == '"' {
			r.text = p.cstring()
		} else {
			r.text = line[i:]
		}
		return r, true
	case '^', '*', '=', '+':
		j := strings.IndexByte(line[i:], ',')
		if j < 0 {
			r.class = line[i:]
			r.results = map[string]any{}
			return r, true
		}
		r.class = line[i : i+j]
		p := &miParser{s: line, i: i + j + 1}
		r.results = p.resultsUntil(0)
		return r, true
	}
	return miRecord{}, false
}

type miParser struct {
	s string
	i int
}

func (p *miParser) peek() byte {
	if p.i < len(p.s) {
		return p.s[p.i]
	}
	return 0
}

func (p *miParser) ident() string {
	st := p.i
	for p.i < len(p.s) && p.s[p.i] != '=' && p.s[p.i] != ',' && p.s[p.i] != '}' && p.s[p.i] != ']' {
		p.i++
	}
	return p.s[st:p.i]
}

// resultsUntil parses name=value pairs separated by ',' until end byte (0 = end of line).
func (p *miParser) resultsUntil(end byte) map[string]any {
	m := map[string]any{}
	for p.i < len(p.s) && p.peek() != end {
		name := p.ident()
		if p.peek() != '=' {
			break
		}
		p.i++
		m[name] = p.value()
		if p.peek() == ',' {
			p.i++
		} else {
			break
		}
	}
	if end != 0 && p.peek() == end {
		p.i++
	}
	return m
}

func (p *miParser) value() any {
	switch p.peek() {
	case '"':
		return p.cstring()
	case '{':
		p.i++
		return p.resultsUntil('}')
	case '[':
		p.i++
		var list []any
		for p.i < len(p.s) && p.peek() != ']' {
			c := p.peek()
			if c == '"' || c == '{' || c == '[' {
				list = append(list, p.value())
			} else { // name=value inside a list
				p.ident()
				if p.peek() == '=' {
					p.i++
				}
				list = append(list, p.value())
			}
			if p.peek() == ',' {
				p.i++
			} else {
				break
			}
		}
		if p.peek() == ']' {
			p.i++
		}
		return list
	}
	return ""
}

func (p *miParser) cstring() string {
	p.i++ // opening quote
	var b []byte
	for p.i < len(p.s) {
		c := p.s[p.i]
		if c == '"' {
			p.i++
			break
		}
		if c == '\\' && p.i+1 < len(p.s) {
			p.i++
			e := p.s[p.i]
			switch e {
			case 'n':
				b = append(b, '\n')
			case 't':
				b = append(b, '\t')
			case 'r':
				b = append(b, '\r')
			case '0', '1', '2', '3', '4', '5', '6', '7':
				v := 0
				k := 0
				for k < 3 && p.i < len(p.s) && p.s[p.i] >= '0' && p.s[p.i] <= '7' {
					v = v*8 + int(p.s[p.i]-'0')
					p.i++
					k++
				}
				b = append(b, byte(v))
				continue
			default:
				b = append(b, e)
			}
			p.i++
			continue
		}
		b = append(b, c)
		p.i++
	}
	return string(b)
}

func miStr(m map[string]any, k string) string {
	if v, ok := m[k].(string); ok {
		return v
	}
	return ""
}

func miQuote(s string) string {
	r := strings.NewReplacer(`\`, `\\`, `"`, `\"`, "\n", `\n`)
	return `"` + r.Replace(s) + `"`
}
