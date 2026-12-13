package editor

import (
	"image/color"
	"radgin/theme"
	"unicode"
)

type tokKind uint8

const (
	tkIdent tokKind = iota
	tkKeyword
	tkType
	tkString
	tkNumber
	tkComment
	tkPreproc
	tkFunc
	tkPunct
	tkSpace
)

func (k tokKind) color() color.NRGBA {
	switch k {
	case tkKeyword:
		return theme.SynKeyword
	case tkType:
		return theme.SynType
	case tkString:
		return theme.SynString
	case tkNumber:
		return theme.SynNumber
	case tkComment:
		return theme.SynComment
	case tkPreproc:
		return theme.SynPreproc
	case tkFunc:
		return theme.SynFunc
	case tkPunct:
		return theme.SynPunct
	case tkBr0, tkBr1, tkBr2, tkBrBad:
		return brColor(k)
	}
	return theme.SynIdent
}

type span struct {
	start, end int // rune indices within the line
	kind       tokKind
}

var cppKeywords = set("alignas alignof and asm auto break case catch class const consteval constexpr constinit const_cast continue " +
	"co_await co_return co_yield decltype default delete do dynamic_cast else enum explicit export extern false final for " +
	"friend goto if inline mutable namespace new noexcept not nullptr operator or override private protected public " +
	"register reinterpret_cast requires return sizeof static static_assert static_cast struct switch template this " +
	"thread_local throw true try typedef typeid typename union using virtual volatile while xor")

var cppTypes = set("bool char char8_t char16_t char32_t double float int long short signed unsigned void wchar_t size_t " +
	"int8_t int16_t int32_t int64_t uint8_t uint16_t uint32_t uint64_t ll ull ld pii pll vi vl vvi " +
	"string vector pair tuple map set multiset multimap unordered_map unordered_set queue priority_queue deque " +
	"stack bitset array list greater less function optional variant string_view mt19937 mt19937_64 __int128")

func set(s string) map[string]bool {
	m := map[string]bool{}
	w := []rune{}
	for _, r := range s + " " {
		if r == ' ' {
			if len(w) > 0 {
				m[string(w)] = true
			}
			w = w[:0]
		} else {
			w = append(w, r)
		}
	}
	return m
}

func isIdentStart(r rune) bool { return r == '_' || unicode.IsLetter(r) }
func isIdent(r rune) bool      { return r == '_' || unicode.IsLetter(r) || unicode.IsDigit(r) }

// lexLine tokenizes one line. inComment says whether the line starts inside /* */;
// the returned bool says whether the next line does.
func lexLine(line []rune, inComment bool, out []span) ([]span, bool) {
	out = out[:0]
	n := len(line)
	i := 0
	push := func(s, e int, k tokKind) {
		if e > s {
			out = append(out, span{s, e, k})
		}
	}
	if inComment {
		j := i
		for j+1 < n && !(line[j] == '*' && line[j+1] == '/') {
			j++
		}
		if j+1 < n {
			push(0, j+2, tkComment)
			i = j + 2
			inComment = false
		} else {
			push(0, n, tkComment)
			return out, true
		}
	}
	// preprocessor line
	k := i
	for k < n && (line[k] == ' ' || line[k] == '\t') {
		k++
	}
	if k < n && line[k] == '#' && i == 0 {
		j := k + 1
		for j < n && (line[j] == ' ' || isIdent(line[j])) {
			j++
		}
		push(0, j, tkPreproc)
		i = j
		// rest: <header> or "header" as string
		for i < n && line[i] == ' ' {
			i++
		}
		if i < n && line[i] == '<' {
			j := i
			for j < n && line[j] != '>' {
				j++
			}
			if j < n {
				j++
			}
			push(i, j, tkString)
			i = j
		}
	}
	for i < n {
		r := line[i]
		switch {
		case r == ' ' || r == '\t':
			j := i
			for j < n && (line[j] == ' ' || line[j] == '\t') {
				j++
			}
			push(i, j, tkSpace)
			i = j
		case r == '/' && i+1 < n && line[i+1] == '/':
			push(i, n, tkComment)
			i = n
		case r == '/' && i+1 < n && line[i+1] == '*':
			j := i + 2
			for j+1 < n && !(line[j] == '*' && line[j+1] == '/') {
				j++
			}
			if j+1 < n {
				push(i, j+2, tkComment)
				i = j + 2
			} else {
				push(i, n, tkComment)
				return out, true
			}
		case r == '"' || r == '\'':
			j := i + 1
			for j < n && line[j] != r {
				if line[j] == '\\' {
					j++
				}
				j++
			}
			if j < n {
				j++
			}
			if j > n {
				j = n
			}
			push(i, j, tkString)
			i = j
		case unicode.IsDigit(r) || (r == '.' && i+1 < n && unicode.IsDigit(line[i+1])):
			j := i + 1
			for j < n && (isIdent(line[j]) || line[j] == '.' || line[j] == '\'' ||
				((line[j] == '+' || line[j] == '-') && (line[j-1] == 'e' || line[j-1] == 'E'))) {
				j++
			}
			push(i, j, tkNumber)
			i = j
		case isIdentStart(r):
			j := i + 1
			for j < n && isIdent(line[j]) {
				j++
			}
			w := string(line[i:j])
			kind := tkIdent
			switch {
			case cppKeywords[w]:
				kind = tkKeyword
			case cppTypes[w]:
				kind = tkType
			default:
				p := j
				for p < n && line[p] == ' ' {
					p++
				}
				if p < n && line[p] == '(' {
					kind = tkFunc
				}
			}
			push(i, j, kind)
			i = j
		default:
			j := i + 1
			for j < n && !isIdent(line[j]) && line[j] != ' ' && line[j] != '\t' && line[j] != '"' && line[j] != '\'' &&
				!(line[j] == '/' && j+1 < n && (line[j+1] == '/' || line[j+1] == '*')) {
				j++
			}
			push(i, j, tkPunct)
			i = j
		}
	}
	return out, inComment
}
