// Package match decides whether two descriptions of a song mean the same
// recording. Playlists, YouTube and files on disk all spell songs differently,
// so names are normalised first and versions (remix, live, sped up...) are
// compared on their own: a remix must never stand in for the original.
package match

import (
	"math"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"
)

// Song is what is known about a recording. Seconds and ISRC may be empty.
type Song struct {
	Title   string
	Artists []string
	Seconds float64
	ISRC    string
}

// Fold lowers case, drops accents on Latin letters and removes everything
// that is not a letter or digit in any alphabet.
func Fold(s string) string {
	var b strings.Builder
	for _, r := range strings.ToLower(plain(s)) {
		if r == '$' {
			r = 's'
		}
		if to, ok := accents[r]; ok {
			b.WriteString(to)
		} else if unicode.IsLetter(r) || unicode.IsDigit(r) {
			b.WriteRune(r)
		}
	}
	return b.String()
}

// plain turns the bold and slanted letters people paste into titles, such as
// 𝐒𝐩𝐞𝐞𝐝 𝐮𝐩, into ordinary ones. They are 13 alphabets in a row in Unicode.
func plain(s string) string {
	return strings.Map(func(r rune) rune {
		switch {
		case r >= 0x1D400 && r <= 0x1D6A3:
			if n := (r - 0x1D400) % 52; n < 26 {
				return 'A' + n
			} else {
				return 'a' + n - 26
			}
		case r >= 0x1D7CE && r <= 0x1D7FF:
			return '0' + (r-0x1D7CE)%10
		}
		return r
	}, s)
}

var accents = func() map[rune]string {
	m := map[rune]string{'ß': "ss", 'æ': "ae", 'œ': "oe", 'ø': "o", 'ł': "l", 'đ': "d", 'ё': "е"}
	for to, from := range map[string]string{
		"a": "àáâãäåāăą", "c": "çćč", "e": "èéêëēėęě", "g": "ğģ", "i": "ìíîïīįı", "n": "ñńňņ",
		"o": "òóôõöōő", "r": "řŕ", "s": "śšşș", "t": "ťțţ", "u": "ùúûüūůűų", "y": "ýÿ", "z": "źžż",
	} {
		for _, r := range from {
			m[r] = to
		}
	}
	return m
}()

// Accept is the lowest score that may be used without asking anyone.
const Accept = 0.8

// Prepared is a song with its names already normalised, for comparing one
// song with a whole library.
type Prepared struct {
	Song
	title   *parsed
	head    string  // folded text before the first dash, in "Artist - Title"
	tail    *parsed // the title read without it
	raw     string  // folded whole title
	artists []string
	joined  string
}

func Prepare(s Song) Prepared {
	s.Title = plain(s.Title)
	p := Prepared{Song: s, raw: Fold(s.Title)}
	for _, a := range s.Artists {
		p.artists = append(p.artists, Fold(a))
	}
	p.title = parse(s.Title, p.artists)
	if at := dash.FindStringIndex(s.Title); at != nil {
		tail := parse(s.Title[at[1]:], p.artists)
		p.head, p.tail = Fold(s.Title[:at[0]]), tail
	}
	p.joined = strings.Join(p.artists, "")
	return p
}

// Score says how sure it is that have is the wanted song, from 0 to 1.
func Score(want, have Song) float64 { return Prepare(want).Score(Prepare(have)) }

// Score compares two prepared songs. See the function Score.
func (want Prepared) Score(have Prepared) float64 { return want.score(&have) }

func (want *Prepared) score(have *Prepared) float64 {
	// Some remixers give the code of one song to another, so the length must not
	// speak against it.
	if want.ISRC != "" && strings.EqualFold(want.ISRC, have.ISRC) &&
		(want.Seconds == 0 || have.Seconds == 0 || math.Abs(want.Seconds-have.Seconds) <= 15) {
		return 1
	}
	artist := artistScore(want.artists, have)
	if artist < 0.5 {
		return 0.4 * artist
	}
	w := want.title
	h, title := want.read(have)
	// "Song (Lyric Video) made for the cinema": the same artist, the same length
	// to the second and the whole name in front leave no doubt.
	if artist >= 0.95 && want.Seconds > 0 && math.Abs(want.Seconds-have.Seconds) <= 2 && begins(h, w) {
		title = max(title, 0.9)
	}
	s := 0.6*title + 0.4*artist
	if title < 0.75 {
		s = min(s, 0.5)
	}
	if w.full != h.full && (!slices.Equal(w.versions, h.versions) || otherNote(w, h)) {
		s = min(s, 0.6)
	}
	if want.Seconds > 0 && have.Seconds > 0 {
		d := want.Seconds - have.Seconds
		if d < 0 {
			d = -d
		}
		switch {
		case d > 30:
			s = min(s, 0.55)
		case d > 12:
			s -= 0.1
		}
	}
	return max(s, 0)
}

// otherNote says whether two notes of the same kind name different versions,
// such as two remixes of one song or "Super Slowed" and "Ultra Slowed".
func otherNote(w, h *parsed) bool {
	if w.note == h.note {
		return false
	}
	if ratio(w.note, h.note) < 0.6 {
		return true
	}
	return w.who != "" && h.who != "" && (digits(w.who) != digits(h.who) || ratio(w.who, h.who) < 0.6)
}

// read compares the titles and returns the reading of have that fits best.
// YouTube uploads often read "Artist - Title".
func (want *Prepared) read(have *Prepared) (*parsed, float64) {
	w, h := want.title, have.title
	if want.raw == have.raw {
		return w, 1 // also when only one of them knows that "with X" is a guest
	}
	title := titleScore(w, h)
	for _, f := range want.artists {
		if f == "" {
			continue
		}
		if have.tail != nil && (strings.HasPrefix(have.head, f) || len(f) >= 4 && strings.Contains(have.head, f)) {
			if s := titleScore(w, have.tail); s >= title {
				h, title = have.tail, s
			}
		}
		if cut, ok := have.title.without(f); ok {
			if s := titleScore(w, cut); s > title {
				h, title = cut, s
			}
		}
		if name, ok := strings.CutSuffix(have.title.name, "with"+f); ok && name == w.name {
			cut := *have.title
			cut.name, cut.full = name, name+cut.note
			h, title = &cut, 1
		}
	}
	return h, title
}

// Near says how much sense it makes to ask a person whether have is the wanted
// song, from 0, not at all, to 1. Unlike Score it lets the title and the length
// lead: a stranger's upload of the song is worth a question, another song of
// the same artist is not.
func (want Prepared) Near(have Prepared) float64 {
	w := want.title
	off := math.Inf(1)
	if want.Seconds > 0 && have.Seconds > 0 {
		off = math.Abs(want.Seconds - have.Seconds)
	}
	h, title := want.read(&have)
	artist := artistScore(want.artists, &have)
	if off <= 2 && min(len(w.name), len(h.name)) >= 5 && digits(w.name) == digits(h.name) &&
		(strings.HasPrefix(h.name, w.name) || strings.HasPrefix(w.name, h.name)) {
		title = max(title, 0.8)
	}
	if !(title >= 0.6 && off <= 3 || title >= 0.85 && artist >= 0.5 && off <= 30) {
		return 0
	}
	s := 0.6*title + 0.2*artist
	if off <= 3 {
		s += 0.2
	}
	if !slices.Equal(w.versions, h.versions) {
		s -= 0.2
	}
	return s
}

// Sibling says whether have is another version of the wanted song by the same
// artist, such as its sped up one.
func (want Prepared) Sibling(have Prepared) bool {
	return want.title.name == have.title.name && !slices.Equal(want.title.versions, have.title.versions) &&
		artistScore(want.artists, &have) >= 0.9
}

// Best returns the position of the library song that fits best, or -1 when
// none is good enough.
func Best(want Song, library []Prepared) (int, float64) {
	w, at, best := Prepare(want), -1, 0.0
	for i := range library {
		if s := w.score(&library[i]); s > best {
			at, best = i, s
		}
	}
	if best < Accept {
		return -1, best
	}
	return at, best
}

func titleScore(a, b *parsed) float64 {
	if a.name == "" || b.name == "" {
		return 0
	}
	if a.name == b.name || a.full == b.full {
		return 1
	}
	// "Part 2" and "Part 3" are one letter apart and still two songs.
	if digits(a.name) != digits(b.name) {
		return 0
	}
	s := ratio(a.name, b.name)
	if s >= 0.75 && added(a, b) {
		return 0.7
	}
	return s
}

func artistScore(want []string, have *Prepared) float64 {
	names, all, title := have.artists, have.joined, have.raw
	best := 0.0
	for i, f := range want {
		if f == "" {
			continue
		}
		score := 0.0
		switch {
		case slices.Contains(names, f):
			score = 1
		case utf8.RuneCountInString(f) >= 4 && strings.Contains(all, f):
			score = 0.95
		case utf8.RuneCountInString(f) >= 4 && strings.Contains(title, f):
			score = 0.85
		default:
			for _, n := range names {
				if utf8.RuneCountInString(n) >= 4 && strings.Contains(f, n) {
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

// ratio is 1 minus the edit distance over the longer length.
func ratio(a, b string) float64 {
	x, y := []rune(a), []rune(b)
	if len(x) == 0 || len(y) == 0 {
		return 0
	}
	row := make([]int, len(y)+1)
	for j := range row {
		row[j] = j
	}
	for i := range x {
		prev := row[0]
		row[0] = i + 1
		for j := range y {
			cost := prev
			if x[i] != y[j] {
				cost++
			}
			prev = row[j+1]
			row[j+1] = min(cost, row[j]+1, row[j+1]+1)
		}
	}
	return 1 - float64(row[len(y)])/float64(max(len(x), len(y)))
}
