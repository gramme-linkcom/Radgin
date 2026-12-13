package core

import (
	"math"
	"radgin/i18n"
	"regexp"
	"strconv"
	"strings"
)

// ---------------------------------------------------------------- how fast a solution must be, from the constraints

// Bound is a variable's upper limit in the constraints.
type Bound struct {
	Name  string
	Value float64
}

var boundRe = regexp.MustCompile(`([A-Za-z]|\|[A-Za-z]\|)(?:_[A-Za-z0-9]+)?\s*(?:≤|<=|\\leq?|<|＜)\s*([0-9][0-9,]*(?:\s*(?:×|\\times|\*)\s*10\^\{?[0-9]+\}?)?|10\^\{?[0-9]+\}?|2\^\{?[0-9]+\}?)`)

func parseNum(s string) float64 {
	s = strings.ReplaceAll(strings.ReplaceAll(s, ",", ""), " ", "")
	s = strings.NewReplacer("{", "", "}", "", `\times`, "×", "*", "×").Replace(s)
	mul := 1.0
	if a, b, ok := strings.Cut(s, "×"); ok {
		mul, _ = strconv.ParseFloat(a, 64)
		s = b
	}
	if base, exp, ok := strings.Cut(s, "^"); ok {
		b, _ := strconv.ParseFloat(base, 64)
		e, _ := strconv.ParseFloat(exp, 64)
		return mul * math.Pow(b, e)
	}
	v, _ := strconv.ParseFloat(s, 64)
	return mul * v
}

// Bounds reads the upper limits of single-letter variables (N, M, Q, |S|...)
// from constraint text; the largest limit per name wins.
func Bounds(text string) []Bound {
	seen := map[string]int{}
	var out []Bound
	for _, m := range boundRe.FindAllStringSubmatch(text, -1) {
		name := m[1]
		v := parseNum(m[2])
		if v < 1 {
			continue
		}
		if i, ok := seen[name]; ok {
			out[i].Value = max(out[i].Value, v)
			continue
		}
		seen[name] = len(out)
		out = append(out, Bound{name, v})
	}
	return out
}

// Fits is the slowest order that runs in time for n (about 10^8 simple
// steps a second, scaled by the time limit).
func Fits(n float64, timeMs int) string {
	if timeMs <= 0 {
		timeMs = 2000
	}
	budget := 2e8 * float64(timeMs) / 2000
	type order struct {
		name string
		cost func(n float64) float64
	}
	for _, o := range []order{
		{"O(2^N)", func(n float64) float64 { return math.Pow(2, n) * n }},
		{"O(N³)", func(n float64) float64 { return n * n * n }},
		{"O(N² log N)", func(n float64) float64 { return n * n * math.Log2(n+1) }},
		{"O(N²)", func(n float64) float64 { return n * n }},
		{"O(N√N)", func(n float64) float64 { return n * math.Sqrt(n) }},
		{"O(N log² N)", func(n float64) float64 { return n * math.Log2(n+1) * math.Log2(n+1) }},
		{"O(N log N)", func(n float64) float64 { return n * math.Log2(n+1) * 3 }},
		{"O(N)", func(n float64) float64 { return n }},
		{"O(√N)", func(n float64) float64 { return math.Sqrt(n) }},
	} {
		if n <= 64 && o.cost(n) <= budget {
			return o.name
		}
		if n > 64 && o.name != "O(2^N)" && o.cost(n) <= budget {
			return o.name
		}
	}
	return "O(log N)"
}

// Humanize writes 200000 as 2×10^5.
func Humanize(v float64) string {
	if v < 10000 {
		return strconv.FormatFloat(v, 'f', -1, 64)
	}
	e := int(math.Floor(math.Log10(v)))
	m := v / math.Pow(10, float64(e))
	if math.Abs(m-1) < 1e-9 {
		return "10^" + strconv.Itoa(e)
	}
	return strconv.FormatFloat(math.Round(m*100)/100, 'f', -1, 64) + "×10^" + strconv.Itoa(e)
}

// ComplexityHint sums up the bounds: "N ≤ 2×10^5 → O(N log N) まで".
func ComplexityHint(text string, timeMs int) string {
	var parts []string
	for _, b := range Bounds(text) {
		if b.Value < 2 || len(parts) >= 3 {
			continue
		}
		parts = append(parts, i18n.Tf("%s ≤ %s → %s まで", b.Name, Humanize(b.Value), strings.ReplaceAll(Fits(b.Value, timeMs), "N", strings.Trim(b.Name, "|"))))
	}
	return strings.Join(parts, "　")
}
