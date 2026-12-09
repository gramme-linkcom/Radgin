package core

import (
	"strings"
	"unicode"
)

// TeX turns the small subset of TeX used inside AtCoder's <var> tags into
// plain math spans. Sub- and superscripts become spans with Script set.
func TeX(src string) []Span {
	t := &texParser{s: []rune(src)}
	var out []Span
	t.seq(&out, 0, false)
	for i := range out {
		out[i].Kind = SpMath
	}
	out = mergeSpans(out)
	if n := len(out); n > 0 {
		out[0].Text = strings.TrimLeft(out[0].Text, " ")
		out[n-1].Text = strings.TrimRight(out[n-1].Text, " ")
	}
	return out
}

type texParser struct {
	s []rune
	i int
}

var texSym = map[string]string{
	// relations: padded with spaces, collapsed later
	"leq": " ≤ ", "le": " ≤ ", "leqq": " ≤ ", "leqslant": " ≤ ",
	"geq": " ≥ ", "ge": " ≥ ", "geqq": " ≥ ", "geqslant": " ≥ ",
	"neq": " ≠ ", "ne": " ≠ ", "lt": " < ", "gt": " > ",
	"equiv": " ≡ ", "approx": " ≈ ", "sim": " ~ ", "simeq": " ≃ ",
	"in": " ∈ ", "notin": " ∉ ", "ni": " ∋ ",
	"subset": " ⊂ ", "subseteq": " ⊆ ", "supset": " ⊃ ", "supseteq": " ⊇ ",
	"to": " → ", "rightarrow": " → ", "leftarrow": " ← ", "leftrightarrow": " ↔ ",
	"Rightarrow": " ⇒ ", "Leftarrow": " ⇐ ", "Leftrightarrow": " ⇔ ", "iff": " ⇔ ",
	"mapsto": " ↦ ", "implies": " ⇒ ", "mid": " | ", "nmid": " ∤ ", "parallel": " ∥ ",
	// operators
	"times": " × ", "cdot": "·", "div": " ÷ ", "pm": "±", "mp": "∓",
	"oplus": " ⊕ ", "otimes": " ⊗ ", "cup": " ∪ ", "cap": " ∩ ", "setminus": " ∖ ",
	"land": " ∧ ", "wedge": " ∧ ", "lor": " ∨ ", "vee": " ∨ ", "lnot": "¬", "neg": "¬",
	"circ": "∘", "ast": "*", "star": "⋆", "bullet": "•",
	"bmod": " mod ", "mod": " mod ",
	"sum": "Σ", "prod": "Π", "int": "∫", "bigcup": "∪", "bigcap": "∩", "bigoplus": "⊕",
	"max": "max", "min": "min", "gcd": "gcd", "lcm": "lcm", "log": "log", "ln": "ln",
	"lim": "lim", "sup": "sup", "inf": "inf", "exp": "exp", "det": "det",
	"sin": "sin", "cos": "cos", "tan": "tan", "deg": "deg", "dim": "dim", "Pr": "Pr",
	"argmax": "argmax", "argmin": "argmin",
	// dots
	"dots": "…", "ldots": "…", "cdots": "⋯", "vdots": "⋮", "ddots": "⋱", "dotsc": "…", "dotsb": "⋯",
	// delimiters
	"lbrace": "{", "rbrace": "}", "{": "{", "}": "}", "langle": "⟨", "rangle": "⟩",
	"lfloor": "⌊", "rfloor": "⌋", "lceil": "⌈", "rceil": "⌉",
	"vert": "|", "lvert": "|", "rvert": "|", "Vert": "‖", "lVert": "‖", "rVert": "‖", "|": "‖",
	"lbrack": "[", "rbrack": "]", "backslash": "\\",
	// misc
	"infty": "∞", "emptyset": "∅", "varnothing": "∅", "forall": "∀", "exists": "∃",
	"partial": "∂", "nabla": "∇", "prime": "′", "angle": "∠", "triangle": "△",
	"square": "□", "checkmark": "✓", "dagger": "†", "hbar": "ℏ", "ell": "ℓ",
	"%": "%", "#": "#", "&": "&", "_": "_", "$": "$",
	"quad": "  ", "qquad": "    ", ",": " ", ";": " ", ":": " ", " ": " ", "!": "",
	"\\": "\n",
	// greek
	"alpha": "α", "beta": "β", "gamma": "γ", "delta": "δ", "epsilon": "ε", "varepsilon": "ε",
	"zeta": "ζ", "eta": "η", "theta": "θ", "vartheta": "ϑ", "iota": "ι", "kappa": "κ",
	"lambda": "λ", "mu": "μ", "nu": "ν", "xi": "ξ", "pi": "π", "varpi": "ϖ", "rho": "ρ",
	"sigma": "σ", "tau": "τ", "upsilon": "υ", "phi": "φ", "varphi": "φ", "chi": "χ",
	"psi": "ψ", "omega": "ω",
	"Gamma": "Γ", "Delta": "Δ", "Theta": "Θ", "Lambda": "Λ", "Xi": "Ξ", "Pi": "Π",
	"Sigma": "Σ", "Upsilon": "Υ", "Phi": "Φ", "Psi": "Ψ", "Omega": "Ω",
}

// commands that just show their argument
var texWrap = map[string]bool{
	"mathrm": true, "text": true, "textrm": true, "mathit": true, "mathbf": true,
	"textbf": true, "textit": true, "mathtt": true, "texttt": true, "mathsf": true,
	"operatorname": true, "boldsymbol": true, "bm": true, "mathbb": true, "mathcal": true,
	"mathscr": true, "mathfrak": true, "rm": false, "underline": true, "overline": true,
	"bar": true, "hat": true, "tilde": true, "vec": true, "widehat": true, "widetilde": true,
	"dot": true, "ddot": true, "mbox": true, "hbox": true, "textsf": true, "emph": true,
}

// commands that produce nothing
var texNop = map[string]bool{
	"left": true, "right": true, "displaystyle": true, "textstyle": true, "limits": true,
	"nolimits": true, "big": true, "Big": true, "bigg": true, "Bigg": true, "bigl": true,
	"bigr": true, "Bigl": true, "Bigr": true, "biggl": true, "biggr": true, "middle": true,
	"rm": true, "bf": true, "it": true, "tt": true, "scriptstyle": true, "nonumber": true,
	"notag": true, "label": false, "phantom": false,
}

func (t *texParser) peek() rune {
	if t.i < len(t.s) {
		return t.s[t.i]
	}
	return 0
}

// seq parses until '}' (when inGroup) or end of input.
func (t *texParser) seq(out *[]Span, script int, inGroup bool) {
	for t.i < len(t.s) {
		c := t.s[t.i]
		switch c {
		case '}':
			if inGroup {
				t.i++
				return
			}
			t.i++
		case '{':
			t.i++
			t.seq(out, script, true)
		case '^', '_':
			t.i++
			sc := 1
			if c == '_' {
				sc = -1
			}
			if script != 0 { // nested scripts: keep the TeX marker
				emit(out, string(c), script)
				sc = script
			}
			t.atom(out, sc)
		case '~':
			t.i++
			emit(out, " ", script)
		case '&':
			t.i++
			emit(out, " ", script)
		case '$':
			t.i++
		default:
			t.atom(out, script)
		}
	}
}

// atom parses one token: a char, a {group} or a \command with its arguments.
func (t *texParser) atom(out *[]Span, script int) {
	for t.i < len(t.s) && t.s[t.i] == ' ' && script != 0 {
		t.i++
	}
	if t.i >= len(t.s) {
		return
	}
	c := t.s[t.i]
	switch {
	case c == '{':
		t.i++
		t.seq(out, script, true)
	case c == '\\':
		t.i++
		t.command(out, script)
	default:
		t.i++
		emit(out, string(c), script)
	}
}

// arg parses one argument into a separate list and returns its plain text.
func (t *texParser) arg(script int) []Span {
	var a []Span
	for t.i < len(t.s) && t.s[t.i] == ' ' {
		t.i++
	}
	if t.i < len(t.s) && t.s[t.i] == '[' { // skip optional [..] argument
		for t.i < len(t.s) && t.s[t.i] != ']' {
			t.i++
		}
		t.i++
	}
	t.atom(&a, script)
	return a
}

func (t *texParser) command(out *[]Span, script int) {
	start := t.i
	for t.i < len(t.s) && unicode.IsLetter(t.s[t.i]) {
		t.i++
	}
	name := string(t.s[start:t.i])
	if name == "" { // control symbol like \{ or \,
		if t.i < len(t.s) {
			name = string(t.s[t.i])
			t.i++
		}
	} else {
		for t.i < len(t.s) && t.s[t.i] == ' ' { // spaces after a control word are ignored
			t.i++
		}
	}
	switch {
	case texNop[name]:
	case name == "label" || name == "phantom" || name == "hspace" || name == "vspace":
		t.arg(script)
	case texWrap[name]:
		*out = append(*out, t.arg(script)...)
	case name == "frac" || name == "dfrac" || name == "tfrac":
		a, b := t.arg(script), t.arg(script)
		*out = append(*out, paren(a, script)...)
		emit(out, "/", script)
		*out = append(*out, paren(b, script)...)
	case name == "sqrt":
		a := t.arg(script)
		emit(out, "√", script)
		*out = append(*out, paren(a, script)...)
	case name == "binom" || name == "dbinom" || name == "tbinom":
		a, b := t.arg(script), t.arg(script)
		emit(out, "C(", script)
		*out = append(*out, a...)
		emit(out, ", ", script)
		*out = append(*out, b...)
		emit(out, ")", script)
	case name == "pmod":
		a := t.arg(script)
		emit(out, " (mod ", script)
		*out = append(*out, a...)
		emit(out, ")", script)
	case name == "not":
		var a []Span
		t.atom(&a, script)
		s := strings.TrimSpace(PlainText(a))
		switch s {
		case "=":
			emit(out, " ≠ ", script)
		case "∈":
			emit(out, " ∉ ", script)
		case "|":
			emit(out, " ∤ ", script)
		default:
			emit(out, "¬"+s, script)
		}
	default:
		if s, ok := texSym[name]; ok {
			emit(out, s, script)
		} else {
			emit(out, name, script)
		}
	}
}

// paren wraps a fraction part in parentheses unless it is a single token.
func paren(a []Span, script int) []Span {
	s := strings.TrimSpace(PlainText(a))
	simple := len(a) <= 1
	for _, r := range s {
		if !(unicode.IsLetter(r) || unicode.IsDigit(r) || r == '.') {
			simple = false
		}
	}
	if simple {
		return a
	}
	r := []Span{{Text: "(", Script: script}}
	r = append(r, a...)
	return append(r, Span{Text: ")", Script: script})
}

func emit(out *[]Span, s string, script int) {
	if n := len(*out); n > 0 && (*out)[n-1].Script == script {
		(*out)[n-1].Text += s
		return
	}
	*out = append(*out, Span{Text: s, Script: script})
}

func mergeSpans(sp []Span) []Span {
	var out []Span
	for _, s := range sp {
		s.Text = collapseSpaces(s.Text)
		if s.Text == "" {
			continue
		}
		if n := len(out); n > 0 && out[n-1].Kind == s.Kind && out[n-1].Script == s.Script {
			out[n-1].Text = collapseSpaces(out[n-1].Text + s.Text)
			continue
		}
		out = append(out, s)
	}
	// scripts never start or end with a space
	for i := range out {
		if out[i].Script != 0 {
			out[i].Text = strings.TrimSpace(out[i].Text)
		}
	}
	return out
}

var braceSpace = strings.NewReplacer("{ ", "{", " }", "}")

func collapseSpaces(s string) string {
	for strings.Contains(s, "  ") {
		s = strings.ReplaceAll(s, "  ", " ")
	}
	return braceSpace.Replace(s)
}
