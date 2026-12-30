package match

import (
	"regexp"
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
	for _, end := range []string{"vevo", "official", "oficial", "officiel", "ufficiale", "offiziell", "music", "topic"} {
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

var (
	between = regexp.MustCompile(`(?i)\s*[,;/&+×]\s*|\s+(x|vs|and|und|feat|ft|featuring|with)\b\.?\s+`)
	the     = regexp.MustCompile(`(?i)^the\s+`)
	// topic is what YouTube puts behind the artist. There is an artist of that name too.
	topic   = regexp.MustCompile(`(?i)^(.*\S)\s+-\s+topic\s*$`)
	channel = regexp.MustCompile(`(?i)((\s+-)?\s+(tv|channel)|(\s+-)?\s*(vevo|official|oficial|officiel|ufficiale|offiziell|music|topic))+$`)
)

func withoutTopic(artist string) string { return topic.ReplaceAllString(artist, "$1") }

// pieces are the names of all who are in one name, each also without what a
// channel or a band puts around it.
func pieces(s string) (out []string) {
	all := []string{s}
	at := append([][]int{{0, 0}}, between.FindAllStringIndex(s, -1)...)
	for i := range at {
		// Also "Rick / Morty" as one name in "Rick / Morty / Summer".
		for j := i + 1; j <= min(i+3, len(at)); j++ {
			end := len(s)
			if j < len(at) {
				end = at[j][0]
			}
			all = append(all, s[at[i][1]:end])
		}
	}
	for _, p := range all {
		plain := channel.ReplaceAllString(p, "")
		for _, n := range []string{p, plain, the.ReplaceAllString(p, ""), the.ReplaceAllString(plain, "")} {
			if f := foldName(n); f != "" && !slices.Contains(out, f) {
				out = append(out, f)
			}
		}
	}
	return out
}

// artistScore says how likely it is that have is by one of the wanted artists.
// It is not sure if one name is only a part of the other or nearly the same.
func artistScore(want, have *Prepared) (best float64, sure bool) {
	for i, f := range want.artists {
		if f == "" {
			continue
		}
		score, clear := 0.0, true
		switch {
		case slices.Contains(have.artists, f):
			score = 1
		case slices.Contains(have.pieces, f) || slices.ContainsFunc(have.pieces, func(n string) bool {
			return strings.Contains(f, n) && slices.Contains(want.pieces, n)
		}):
			score = 0.95
		case have.names.count(f) > 0:
			// The title may say it too: "Leon - Closer".
			score, clear = 0.95, have.head == f
		case have.line.count(f) > want.called.count(f):
			// "Black Sabbath" by Black Sabbath: the name of the song in a title
			// does not say who made it.
			score = 0.85
		case have.tail != nil && have.head == f && (want.title.name != f || have.tail.name == f):
			score = 0.85 // "BTS - Dynamite", as count knows no names this short
		default:
			clear = utf8.RuneCountInString(f) >= 10 // a typo in a long name
			for _, n := range have.artists {
				if want.names.count(n) > 0 && strings.Contains(f, n) {
					score, clear = max(score, 0.9), false
				}
				if !close(f, n) || digits(f) != digits(n) {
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
		if score > best || score == best && clear {
			best, sure = score, clear
		}
	}
	return best, sure
}

// close says whether two names could be 85% the same going by length alone,
// which is far quicker to tell than ratio.
func close(a, b string) bool {
	x, y := utf8.RuneCountInString(a), utf8.RuneCountInString(b)
	return 100*min(x, y) >= 85*max(x, y)
}
