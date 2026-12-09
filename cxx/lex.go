// Package cxx is a small, forgiving reader of competitive-programming C++:
// it finds declarations, struct members and type aliases well enough to
// complete "v." or "it->" without a real compiler front end.
package cxx

import "unicode"

type tok struct {
	s    string
	pos  int  // rune offset in the source
	kind byte // 'i' identifier, 'n' number, 'p' punctuation
}

func isIdentStart(r rune) bool { return r == '_' || unicode.IsLetter(r) }
func isIdent(r rune) bool      { return r == '_' || unicode.IsLetter(r) || unicode.IsDigit(r) }

// lex splits src[:end] into tokens, dropping comments, string and char
// literals and preprocessor lines. "->" and "::" are single tokens; '<' and
// '>' always stand alone so nested template arguments parse.
func lex(src []rune, end int) []tok {
	if end > len(src) || end < 0 {
		end = len(src)
	}
	var out []tok
	lineStart := true
	for i := 0; i < end; {
		r := src[i]
		switch {
		case r == '\n':
			lineStart = true
			i++
			continue
		case r == ' ' || r == '\t' || r == '\r':
			i++
			continue
		case r == '#' && lineStart:
			for i < end && src[i] != '\n' { // whole directive line (no continuations)
				i++
			}
			continue
		}
		lineStart = false
		switch {
		case r == '/' && i+1 < end && src[i+1] == '/':
			for i < end && src[i] != '\n' {
				i++
			}
		case r == '/' && i+1 < end && src[i+1] == '*':
			i += 2
			for i+1 < end && !(src[i] == '*' && src[i+1] == '/') {
				i++
			}
			i += 2
		case r == '"' || r == '\'':
			q := r
			i++
			for i < end && src[i] != q && src[i] != '\n' {
				if src[i] == '\\' {
					i++
				}
				i++
			}
			i++
		case isIdentStart(r):
			j := i
			for j < end && isIdent(src[j]) {
				j++
			}
			out = append(out, tok{string(src[i:j]), i, 'i'})
			i = j
		case unicode.IsDigit(r):
			j := i
			for j < end && (isIdent(src[j]) || src[j] == '.' || src[j] == '\'') {
				j++
			}
			out = append(out, tok{string(src[i:j]), i, 'n'})
			i = j
		case r == '-' && i+1 < end && src[i+1] == '>':
			out = append(out, tok{"->", i, 'p'})
			i += 2
		case r == ':' && i+1 < end && src[i+1] == ':':
			out = append(out, tok{"::", i, 'p'})
			i += 2
		default:
			out = append(out, tok{string(r), i, 'p'})
			i++
		}
	}
	return out
}
