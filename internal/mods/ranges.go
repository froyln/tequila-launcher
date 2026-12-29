package mods

import (
	"cmp"
	"slices"
	"strconv"
	"strings"

	"github.com/froyln/tequila-launcher/internal/lang"
)

// answer is whether a version is in a range. Mods write versions in many ways,
// and what cannot be told for sure is never a problem.
type answer int

const (
	unknown answer = iota
	yes
	no
)

func answered(b bool) answer {
	if b {
		return yes
	}
	return no
}

// all is yes if each is, and either is yes if one is.
func all(list []answer) answer {
	switch {
	case slices.Contains(list, no):
		return no
	case slices.Contains(list, unknown):
		return unknown
	}
	return yes
}

func either(list []answer) answer {
	switch {
	case slices.Contains(list, yes):
		return yes
	case slices.Contains(list, unknown) || len(list) == 0:
		return unknown
	}
	return no
}

// semantic is a version as Fabric reads it: 1.2.3-beta.4+build.
type semantic struct {
	core     []int
	pre      string
	finished bool // it has no part after a hyphen
}

func parseSemantic(s string) (v semantic, ok bool) {
	s, _, _ = strings.Cut(strings.TrimSpace(s), "+")
	s, pre, unfinished := strings.Cut(s, "-")
	v.pre, v.finished = pre, !unfinished
	for _, part := range strings.Split(s, ".") {
		n, err := strconv.Atoi(part)
		if err != nil || n < 0 {
			return v, false
		}
		v.core = append(v.core, n)
	}
	return v, true
}

func (v semantic) at(i int) int {
	if i < len(v.core) {
		return v.core[i]
	}
	return 0
}

func (v semantic) compare(o semantic) int {
	for i := range max(len(v.core), len(o.core)) {
		if c := cmp.Compare(v.at(i), o.at(i)); c != 0 {
			return c
		}
	}
	switch {
	case v.finished && o.finished:
		return 0
	case v.finished:
		return 1
	case o.finished:
		return -1
	}
	a, b := strings.FieldsFunc(v.pre, dot), strings.FieldsFunc(o.pre, dot)
	for i := range min(len(a), len(b)) {
		x, errX := strconv.Atoi(a[i])
		y, errY := strconv.Atoi(b[i])
		c := 0
		switch {
		case errX == nil && errY == nil:
			c = cmp.Compare(x, y)
		case errX == nil: // numbers come before words
			c = -1
		case errY == nil:
			c = 1
		default:
			c = strings.Compare(a[i], b[i])
		}
		if c != 0 {
			return c
		}
	}
	return cmp.Compare(len(a), len(b))
}

func dot(r rune) bool { return r == '.' }

// inFabric looks for a version in one of Fabric's ranges, such as
// ">=1.21 <1.22-". All its parts have to fit.
func inFabric(want, version string) answer {
	v, ok := parseSemantic(version)
	var parts []answer
	for _, p := range strings.Fields(want) {
		if p == "*" {
			continue
		}
		rest := strings.TrimLeft(p, "<>=~^")
		op := p[:len(p)-len(rest)]
		if rest == "" {
			return unknown // there is a space after the sign
		}
		core, _, _ := strings.Cut(rest, "-")
		if at := strings.IndexAny(core, "xX*"); at > 0 && op == "" {
			low, lowOK := parseSemantic(strings.TrimRight(core[:at], "."))
			if !ok || !lowOK || strings.Trim(core[at:], "xX*.") != "" {
				parts = append(parts, unknown)
				continue
			}
			fits := true
			for i, n := range low.core {
				fits = fits && v.at(i) == n
			}
			parts = append(parts, answered(fits))
			continue
		}
		w, wOK := parseSemantic(rest)
		if !ok || !wOK {
			parts = append(parts, unknown)
			continue
		}
		c, fits := v.compare(w), false
		switch op {
		case ">=":
			fits = c >= 0
		case "<=":
			fits = c <= 0
		case ">":
			fits = c > 0
		case "<":
			fits = c < 0
		case "", "=":
			fits = c == 0
		case "~":
			fits = c >= 0 && v.at(0) == w.at(0) && v.at(1) == w.at(1)
		case "^":
			fits = c >= 0 && v.at(0) == w.at(0)
		default:
			parts = append(parts, unknown)
			continue
		}
		parts = append(parts, answered(fits))
	}
	return all(parts)
}

// inMaven looks for a version in one of Forge's ranges, such as
// "[1.20.1,1.21)". There can be several in one.
func inMaven(want, version string) answer {
	want = strings.ReplaceAll(want, " ", "")
	if !strings.HasPrefix(want, "[") && !strings.HasPrefix(want, "(") {
		return yes // only a recommendation
	}
	var sets []answer
	for want != "" {
		end := strings.IndexAny(want, "])")
		if end < 0 || !strings.ContainsAny(want[:1], "[(") {
			return unknown
		}
		low, high, two := strings.Cut(want[1:end], ",")
		var parts []answer
		if !two {
			c, known := compareMaven(version, low)
			parts = append(parts, sure(known, c == 0))
		} else {
			if low != "" {
				c, known := compareMaven(version, low)
				parts = append(parts, sure(known, c > 0 || c == 0 && want[0] == '['))
			}
			if high != "" {
				c, known := compareMaven(version, high)
				parts = append(parts, sure(known, c < 0 || c == 0 && want[end] == ']'))
			}
		}
		sets = append(sets, all(parts))
		want = strings.TrimPrefix(want[end+1:], ",")
	}
	return either(sets)
}

func sure(known, fits bool) answer {
	if !known {
		return unknown
	}
	return answered(fits)
}

// compareMaven compares the numbers that two versions start with. Maven has
// many rules for the rest, and mods do not keep to them, so if that would
// decide the order is not known.
func compareMaven(a, b string) (order int, known bool) {
	x, restX := numbers(a)
	y, restY := numbers(b)
	if len(x) == 0 || len(y) == 0 {
		return 0, false
	}
	for i := range max(len(x), len(y)) {
		var m, n int
		if i < len(x) {
			m = x[i]
		} else if restX != "" {
			return 0, false
		}
		if i < len(y) {
			n = y[i]
		} else if restY != "" {
			return 0, false
		}
		if m != n {
			return cmp.Compare(m, n), true
		}
	}
	return 0, restX == restY
}

func numbers(s string) (list []int, rest string) {
	for {
		end := strings.IndexFunc(s, func(r rune) bool { return r < '0' || r > '9' })
		digits := s
		if end >= 0 {
			digits = s[:end]
		}
		n, err := strconv.Atoi(digits)
		if err != nil {
			return list, s
		}
		list = append(list, n)
		if end < 0 {
			return list, ""
		}
		if s[end] != '.' {
			return list, s[end:]
		}
		s = s[end+1:]
	}
}

// readable says what ranges mean, if that is simple.
func readable(want []string) string {
	var list []string
	for _, w := range want {
		w = strings.TrimSpace(w)
		if low, ok := strings.CutPrefix(w, ">="); ok && !strings.Contains(low, " ") {
			w = lang.T("%s or newer", strings.TrimSuffix(low, "-"))
		} else if low, ok := strings.CutSuffix(w, ",)"); ok && strings.HasPrefix(low, "[") && !strings.Contains(low, ",") {
			w = lang.T("%s or newer", low[1:])
		}
		list = append(list, w)
	}
	return strings.Join(list, lang.T(" or "))
}
