package match

import (
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"
)

// text is folded words without the spaces between them, and where they were.
type text struct {
	s   string
	cut []bool // for each place in s, whether a word begins or ends there
}

// read folds the parts one after the other. "TheWeekndVEVO" is three words.
func read(parts ...string) text {
	var b strings.Builder
	var cuts []int
	for _, part := range parts {
		cuts = append(cuts, b.Len())
		var last rune
		for _, r := range plain(part) {
			f := Fold(string(r))
			if f == "" {
				// An accent on its own, or an apostrophe, is part of the word.
				if !unicode.IsMark(r) && r != '\'' && r != '’' {
					cuts, last = append(cuts, b.Len()), 0
				}
				continue
			}
			if unicode.IsLower(last) && unicode.IsUpper(r) || unbroken(last) || unbroken(r) {
				cuts = append(cuts, b.Len())
			}
			b.WriteString(f)
			last = r
		}
	}
	t := text{b.String(), make([]bool, b.Len()+1)}
	for _, at := range append(cuts, b.Len()) {
		t.cut[at] = true
	}
	for _, end := range []string{"vevo", "official", "music", "topic"} {
		if name, ok := strings.CutSuffix(t.s, end); ok {
			t.cut[len(name)] = true
		}
	}
	return t
}

// unbroken letters are written without spaces between the words.
func unbroken(r rune) bool {
	return unicode.In(r, unicode.Han, unicode.Hiragana, unicode.Katakana, unicode.Thai)
}

// count says how often the folded name is there as whole words. Short names
// are never looked for, as they are found by chance.
func (t text) count(name string) (n int) {
	if utf8.RuneCountInString(name) < 4 {
		return 0
	}
	for at := 0; at+len(name) <= len(t.s); at++ {
		if t.cut[at] && t.cut[at+len(name)] && t.s[at:at+len(name)] == name {
			n++
		}
	}
	return n
}

// artistScore says how sure it is that have is by one of the wanted artists.
func artistScore(want, have *Prepared) float64 {
	best := 0.0
	for i, f := range want.artists {
		if f == "" {
			continue
		}
		score := 0.0
		switch {
		case slices.Contains(have.artists, f):
			score = 1
		case have.names.count(f) > 0:
			score = 0.95
		case have.line.count(f) > want.called.count(f):
			// "Black Sabbath" by Black Sabbath: the name of the song in a title
			// does not say who made it.
			score = 0.85
		default:
			for _, n := range have.artists {
				if want.names.count(n) > 0 && strings.Contains(f, n) {
					score = max(score, 0.9)
				}
				if !close(f, n) {
					continue
				}
				if r := ratio(f, n); r >= 0.85 {
					score = max(score, r*0.9)
				}
			}
		}
		if i > 0 {
			score *= 0.95 // a guest alone is a slightly weaker sign
		}
		best = max(best, score)
	}
	return best
}

// close says whether two names could be 85% the same going by length alone,
// which is far quicker to tell than ratio.
func close(a, b string) bool {
	x, y := utf8.RuneCountInString(a), utf8.RuneCountInString(b)
	return 100*min(x, y) >= 85*max(x, y)
}
