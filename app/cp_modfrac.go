package main

import (
	"strconv"
	"strings"
)

// ---------------------------------------------------------------- rational mod
//
// Answers "modulo 998244353" of a probability or expected value are
// unreadable: 748683265 is 1/4. modFractions turns such numbers in an
// output back into small fractions so a wrong answer is easier to read.

const fracLimit = 1000 // |numerator|, denominator; keeps false matches rare (~0.1%)

// ratRecon finds a/b with a ≡ x·b (mod p), |a|, b ≤ fracLimit.
func ratRecon(x, p int64) (a, b int64, ok bool) {
	// extended Euclid on (p, x), stopping once the remainder is small
	r0, r1 := p, x%p
	t0, t1 := int64(0), int64(1)
	for r1 != 0 && r1 > fracLimit {
		q := r0 / r1
		r0, r1 = r1, r0-q*r1
		t0, t1 = t1, t0-q*t1
	}
	a, b = r1, t1
	if b < 0 {
		a, b = -a, -b
	}
	if b == 0 || b > fracLimit || a > fracLimit || a < -fracLimit {
		return 0, 0, false
	}
	if ((a%p + p) % p) != (x%p*(b%p))%p {
		return 0, 0, false
	}
	return a, b, true
}

type fracHit struct {
	from string
	frac string
}

// codeMods are the primes the program mentions (998244353, 1e9+7 ...).
// Only those are tried, so random large outputs are not "explained".
func codeMods(code string) []int64 {
	var out []int64
	c := strings.ReplaceAll(code, "'", "")
	if strings.Contains(c, "998244353") {
		out = append(out, 998244353)
	}
	if strings.Contains(c, "1000000007") || strings.Contains(c, "1e9+7") || strings.Contains(c, "1e9 + 7") {
		out = append(out, 1000000007)
	}
	return out
}

// modFractions finds the numbers in s that are small fractions modulo one
// of ps. It returns the prime used and the conversions.
func modFractions(s string, ps []int64) (int64, []fracHit) {
	toks := strings.Fields(s)
	if len(toks) > 2000 {
		toks = toks[:2000]
	}
	var bestP int64
	var best []fracHit
	for _, p := range ps {
		var hits []fracHit
		for _, t := range toks {
			x, err := strconv.ParseInt(t, 10, 64)
			if err != nil || x < 1000000 || x >= p {
				continue
			}
			a, b, ok := ratRecon(x, p)
			if !ok || b == 1 {
				continue
			}
			hits = append(hits, fracHit{t, strconv.FormatInt(a, 10) + "/" + strconv.FormatInt(b, 10)})
		}
		if len(hits) > len(best) {
			bestP, best = p, hits
		}
	}
	return bestP, best
}

// fracSummary is a one-line note like "mod 998244353 → 748683265 = 1/4, …".
func fracSummary(s, code string) string {
	p, hits := modFractions(s, codeMods(code))
	if len(hits) == 0 {
		return ""
	}
	var parts []string
	seen := map[string]bool{}
	for _, h := range hits {
		if seen[h.from] {
			continue
		}
		seen[h.from] = true
		if len(parts) == 6 {
			parts = append(parts, "…")
			break
		}
		parts = append(parts, h.from+" = "+h.frac)
	}
	return trf("mod %s を分数に: %s", strconv.FormatInt(p, 10), strings.Join(parts, ",  "))
}
