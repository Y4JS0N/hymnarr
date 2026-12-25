// Package match decides whether two descriptions of a song mean the same
// recording. Playlists, YouTube and files on disk all spell songs differently,
// so names are normalised first and versions (remix, live, sped up...) are
// compared on their own: a remix must never stand in for the original.
package match

import (
	"math"
	"regexp"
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

var (
	brackets = regexp.MustCompile(`[\(\[]([^\)\]]*)[\)\]]`)
	feature  = regexp.MustCompile(`(?i)(^|\s)(feat|ft|featuring|with|prod)\b\.?.*$`)
	// noise says nothing about which recording it is.
	noise = regexp.MustCompile(`(?i)^\s*(official\s*)?(music\s*|lyrics?\s*|hd\s*|4k\s*)?(video|audio|visuali[sz]er|lyrics?|hd|hq|4k|explicit|clean)(\s*video)?\s*$|^\s*((\d{4}\s+)?(digital(ly)?\s+)?remaster(ed)?(\s+\d{4})?(\s+version)?|single version|album version|original mix|original version)\s*$`)
	dash  = regexp.MustCompile(`\s+[-–—|]\s+`)
)

// versions maps words in a title to the kind of version they name.
var versions = []struct {
	kind string
	re   *regexp.Regexp
}{
	{"sped up", regexp.MustCompile(`(?i)\b(sped[\s-]*up|speed[\s-]*up|nightcore)\b`)},
	{"slowed", regexp.MustCompile(`(?i)\b(slowed|reverb)\b`)},
	{"live", regexp.MustCompile(`(?i)(\blive\s+(at|from|in|on|version|session)\b|^live$|\bunplugged\b)`)},
	{"acoustic", regexp.MustCompile(`(?i)\bacoustic\b`)},
	{"instrumental", regexp.MustCompile(`(?i)\b(instrumental|karaoke)\b`)},
	{"8d", regexp.MustCompile(`(?i)\b8d\b`)},
	{"cover", regexp.MustCompile(`(?i)\bcover\b`)},
	{"hardstyle", regexp.MustCompile(`(?i)\bhardstyle\b`)},
	{"techno", regexp.MustCompile(`(?i)\b(techno|tekk?|hardtekk?)\b`)},
	{"radio edit", regexp.MustCompile(`(?i)\bradio (edit|mix|version)\b`)},
	{"extended", regexp.MustCompile(`(?i)\bextended\b`)},
	{"remix", regexp.MustCompile(`(?i)\b(remix|rmx|bootleg|mashup|flip|rework|vip mix)\b`)},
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

// parsed is a title split into the song's name and what makes it a version.
type parsed struct {
	name     string   // folded name without features, noise and version notes
	full     string   // folded whole title without features and noise
	versions []string // sorted kinds
	note     string   // folded text of the version notes, "dstrct7remix"
}

func parse(title string) parsed {
	var notes []string
	base := brackets.ReplaceAllStringFunc(title, func(m string) string {
		in := strings.Trim(m, "()[]")
		if noise.MatchString(in) || feature.MatchString(in) && feature.ReplaceAllString(in, "") == "" {
			return " "
		}
		if kinds(in) != nil {
			notes = append(notes, in)
			return " "
		}
		return " " + in + " "
	})
	parts := dash.Split(base, -1)
	keep := parts[:1]
	for _, p := range parts[1:] {
		switch {
		case noise.MatchString(p):
		case kinds(p) != nil:
			notes = append(notes, p)
		default:
			keep = append(keep, p)
		}
	}
	name := feature.ReplaceAllString(strings.Join(keep, " "), "")
	if Fold(name) == "" {
		name = title
	}
	p := parsed{name: Fold(name), note: Fold(strings.Join(notes, " "))}
	p.full = p.name + p.note
	p.versions = kinds(title)
	return p
}

func kinds(s string) []string {
	var out []string
	for _, v := range versions {
		if v.re.MatchString(s) {
			out = append(out, v.kind)
		}
	}
	slices.Sort(out)
	return out
}

// Accept is the lowest score that may be used without asking anyone.
const Accept = 0.8

// Prepared is a song with its names already normalised, for comparing one
// song with a whole library.
type Prepared struct {
	Song
	title   parsed
	raw     string // folded whole title
	artists []string
	joined  string
}

func Prepare(s Song) Prepared {
	s.Title = plain(s.Title)
	p := Prepared{Song: s, title: parse(s.Title), raw: Fold(s.Title)}
	for _, a := range s.Artists {
		p.artists = append(p.artists, Fold(a))
	}
	p.joined = strings.Join(p.artists, "")
	return p
}

// Score says how sure it is that have is the wanted song, from 0 to 1.
func Score(want, have Song) float64 { return Prepare(want).Score(Prepare(have)) }

// Score compares two prepared songs. See the function Score.
func (want Prepared) Score(have Prepared) float64 {
	if want.ISRC != "" && strings.EqualFold(want.ISRC, have.ISRC) {
		return 1
	}
	artist := artistScore(want.artists, have)
	if artist < 0.5 {
		return 0.4 * artist
	}
	w, h := want.title, have.title
	title := want.titleScore(have)
	// "Song (Lyric Video) made for the cinema": the same artist, the same length
	// to the second and the whole name in front leave no doubt.
	if artist >= 0.95 && len(w.name) >= 6 && strings.HasPrefix(h.name, w.name) && digits(w.name) == digits(h.name) &&
		want.Seconds > 0 && math.Abs(want.Seconds-have.Seconds) <= 2 {
		title = max(title, 0.9)
	}
	s := 0.6*title + 0.4*artist
	if title < 0.75 {
		s = min(s, 0.5)
	}
	if !slices.Equal(w.versions, h.versions) {
		s = min(s, 0.6)
	} else if w.note != h.note && ratio(w.note, h.note) < 0.6 {
		s = min(s, 0.6) // two different remixes of one song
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

// titleScore compares the titles. YouTube uploads often read "Artist - Title".
func (want Prepared) titleScore(have Prepared) float64 {
	w, h := want.title, have.title
	title := titleScore(w, h)
	for _, f := range want.artists {
		if f != "" && strings.HasPrefix(h.name, f) {
			cut := h
			cut.name = strings.TrimPrefix(h.name, f)
			cut.full = cut.name + cut.note
			title = max(title, titleScore(w, cut))
		}
	}
	return title
}

// Near says how much sense it makes to ask a person whether have is the wanted
// song, from 0, not at all, to 1. Unlike Score it lets the title and the length
// lead: a stranger's upload of the song is worth a question, another song of
// the same artist is not.
func (want Prepared) Near(have Prepared) float64 {
	w, h := want.title, have.title
	off := math.Inf(1)
	if want.Seconds > 0 && have.Seconds > 0 {
		off = math.Abs(want.Seconds - have.Seconds)
	}
	title, artist := want.titleScore(have), artistScore(want.artists, have)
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
		artistScore(want.artists, have) >= 0.9
}

// Best returns the position of the library song that fits best, or -1 when
// none is good enough.
func Best(want Song, library []Prepared) (int, float64) {
	w, at, best := Prepare(want), -1, 0.0
	for i := range library {
		if s := w.Score(library[i]); s > best {
			at, best = i, s
		}
	}
	if best < Accept {
		return -1, best
	}
	return at, best
}

func titleScore(a, b parsed) float64 {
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
	return ratio(a.name, b.name)
}

func digits(s string) string {
	return strings.Map(func(r rune) rune {
		if unicode.IsDigit(r) {
			return r
		}
		return -1
	}, s)
}

func artistScore(want []string, have Prepared) float64 {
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
		case len([]rune(f)) >= 4 && strings.Contains(all, f):
			score = 0.95
		case len([]rune(f)) >= 4 && strings.Contains(title, f):
			score = 0.85
		default:
			for _, n := range names {
				if len([]rune(n)) >= 4 && strings.Contains(f, n) {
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

// Kinds names the versions a title speaks of, such as "remix" and "hardstyle".
func Kinds(s string) []string { return kinds(s) }

// IsVersion says whether the text names a version of a song, such as
// "Leo Walt Remix" or "slowed".
func IsVersion(s string) bool { return kinds(s) != nil }

// IsNoise says whether the text of a bracket says nothing about the song,
// such as "Official Video".
func IsNoise(s string) bool { return noise.MatchString(s) }
