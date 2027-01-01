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
)

// Song is what is known about a recording. Seconds and ISRC may be empty.
type Song struct {
	Title   string
	Artists []string
	Seconds float64
	ISRC    string
}

// Fold lowers case, drops accents on Latin letters and removes everything
// that is not a letter or digit in any alphabet. Signs on letters stay where
// they are vowels, as in Hindi or Thai.
func Fold(s string) string {
	var b strings.Builder
	for _, r := range strings.ToLower(plain(s)) {
		if r == '$' {
			r = 's'
		}
		if unicode.IsMark(r) && !unicode.In(r, unicode.Inherited, unicode.Arabic, unicode.Hebrew, unicode.Cyrillic, unicode.Me) {
			b.WriteRune(r)
			continue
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
		case r >= 0xFF01 && r <= 0xFF5E: // the wide letters of Japanese titles
			return r - 0xFF01 + '!'
		}
		return r
	}, s)
}

var accents = func() map[rune]string {
	m := map[rune]string{'ß': "ss", 'æ': "ae", 'œ': "oe", 'ø': "o", 'ł': "l", 'đ': "d", 'ё': "е", 'й': "и"}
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

// Rules goes up when songs are told apart better than before, so that what older
// rules took for the same song is compared again.
const Rules = 1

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
	pieces  []string // the names in artists such as "A & B" or "AdeleVEVO"
	codes   []string // the ISRCs, tidied up
	makes   []string // the kinds of version a channel is called after
	acts    []act
	rest    []string // the names of all artists that are no such act
	titled  []act    // acts the title may name, as in "Adele Tribute Band - Hello"
	names   text     // all artists
	line    text     // the whole title
	called  text     // the song's name alone
	guests  visitors // the names in "(feat. A & B)"
	film    movie    // the film in `(From "Film")`
}

func Prepare(s Song) Prepared {
	s.Title = plain(s.Title)
	p := Prepared{Song: s, raw: foldName(s.Title), codes: codes(s.ISRC)}
	for _, a := range s.Artists {
		p.artists = append(p.artists, foldName(a))
		p.pieces = append(p.pieces, pieces(a)...)
		p.makes = append(p.makes, kindsIn(channels, a)...)
		p.addAct(a)
	}
	p.makes = all(p.makes, nil)
	p.title = parse(s.Title, p.artists)
	if Fold(p.title.called) == "" {
		p.raw = p.title.full // a guest must not be all that is compared
	}
	if at := dash.FindStringIndex(s.Title); at != nil {
		for _, part := range dash.Split(quiet(s.Title), -1) {
			if k := append(kindsIn(copies, part), kindsIn(channels, part)...); k != nil {
				a, _ := newAct(part, k)
				p.titled = append(p.titled, a)
			}
		}
		tail := parse(s.Title[at[1]:], p.artists)
		p.head, p.tail = Fold(s.Title[:at[0]]), tail
		// "Artist - Title", but not "Artist - Live" of a song called like the artist.
		name := called(dash.Split(s.Title[at[1]:], 2)[0])
		if p.head != "" && slices.Contains(p.pieces, p.head) && noteKinds(s.Title[:at[0]]) == nil &&
			Fold(name) != "" && !noise.MatchString(name) && English(name) != "official video" && kindsOf(name) == nil && !onlyVersion(name) {
			p.title = tail
		}
	}
	var names []string
	for _, a := range s.Artists {
		names = append(names, withoutTopic(a))
	}
	p.names, p.line, p.called = read(names...), read(s.Title), read(p.title.called)
	p.guests = guestsIn(s.Title)
	p.film = filmIn(s.Title)
	// "(With X)" is surely about a guest if X is one of the artists.
	p.guests.sure = slices.ContainsFunc(p.guests.names, func(n string) bool { return slices.Contains(p.pieces, n) })
	return p
}

// called is what stands in front of the first bracket. If nothing does, as in
// "[Untitled]", it is all but the notes on guests, the video
// and the version.
func called(s string) string {
	parts := apart.Split(s, -1)
	if Fold(parts[0]) != "" {
		return parts[0]
	}
	parts = slices.DeleteFunc(parts, func(p string) bool { return Fold(p) == "" || IsNoise(trim(p)) || guest.MatchString(p) })
	for len(parts) > 1 && noteKinds(trim(parts[len(parts)-1])) != nil {
		parts = parts[:len(parts)-1]
	}
	return strings.Join(parts, " ")
}

var bracket = regexp.MustCompile(`[(\[][^()\[\]]*[)\]]`)

// quiet takes out brackets that say nothing about the song, such as "(HD)".
func quiet(title string) string {
	return bracket.ReplaceAllStringFunc(title, func(b string) string {
		if IsNoise(b[1 : len(b)-1]) {
			return " "
		}
		return b
	})
}

// Score says how sure it is that have is the wanted song, from 0 to 1.
func Score(want, have Song) float64 { return Prepare(want).Score(Prepare(have)) }

// Score compares two prepared songs. See the function Score.
func (want Prepared) Score(have Prepared) float64 { return want.score(&have) }

func (want *Prepared) score(have *Prepared) float64 {
	off := gap(want, have)
	if want.sameCode(have, off) {
		return 1
	}
	artist, sure := artistScore(want, have)
	if artist < 0.5 {
		return 0.4 * artist
	}
	w, h, title := want.reading(have, off)
	// "Song (Lyric Video) made for the cinema": the same artist, the same length
	// to the second and the whole name in front leave no doubt.
	if artist >= 0.95 && off <= 2 && begins(h, w) {
		title = max(title, 0.9)
	}
	s := 0.6*title + 0.4*artist
	if title < 0.75 {
		s = min(s, 0.5)
	}
	if w.full != h.full && (!slices.Equal(w.versions, h.versions) || otherNote(w, h, off)) {
		s = min(s, 0.6)
	}
	// "Adele Karaoke" does not say in each title that Adele is not singing.
	if a, b := want.made(have, true), have.made(want, false); !slices.Equal(a, b) && !slices.Equal(all(w.versions, a), all(h.versions, b)) {
		s = min(s, 0.6)
	}
	if want.otherGuests(have) || want.otherFilm(have, off) {
		s = min(s, 0.6)
	}
	// "Kings of Leon" are not Leon, and any album may have an "Intro". Only the
	// length can tell.
	if off > 5 && !math.IsInf(off, 1) && (!sure || everywhere.MatchString(w.name)) {
		s = min(s, 0.6)
	}
	switch {
	case math.IsInf(off, 1):
	case off > 30:
		s = min(s, 0.55)
	case off > 12:
		s -= 0.1
	}
	return max(s, 0)
}

// everywhere are the names one artist gives to many songs.
var everywhere = regexp.MustCompile(`^(intro|outro|interlude|intermission|skit|prelude|prolog(ue)?|epilog(ue)?|untitled|freestyle)$`)

// channels are the versions that whole channels make, often under the plain
// name of the song. Acts that copy an artist do so too, but "Cover Drive" is a band.
var (
	channels = regexp.MustCompile(`(?i)\b(karaoke|instrumental|nightcore)s?\b`)
	// surely are names that no real band has beside another artist in one name.
	surely = regexp.MustCompile(`(?i)\btribute\s+(band|act|show|to)\b|\bcover\s+band\b`)
	joined = regexp.MustCompile(`(?i)\b(feat|ft|featuring|with|x|vs)\b`)
	copies = regexp.MustCompile(`(?i)\b(tribute|cover|8d|sped[\s-]*up|speed[\s-]*up|slowed)s?\b`)
)

func kindsIn(re *regexp.Regexp, artist string) (out []string) {
	for _, m := range re.FindAllStringSubmatch(translate(artist, anywhere), -1) {
		if strings.EqualFold(m[1], "tribute") {
			out = append(out, "cover")
		}
		out = append(out, kinds(m[1])...)
	}
	return out
}

// act is an artist whose name may say that it copies another one.
type act struct {
	kinds []string
	is    []string // the names of the act itself, "Cover Drive" in "Marla & Cover Drive"
	own   []text   // each of them alone
	name  text     // the whole, without signs such as "&"
	other text     // the same without the act's own names
	sure  bool     // it is one act with the names beside it, as "Tom Petty & The Heartbreakers Tribute Band"
}

// addAct sorts the names in an artist into those of acts and of others.
func (p *Prepared) addAct(artist string) {
	k := kindsIn(copies, artist)
	if k == nil {
		p.rest = append(p.rest, pieces(artist)...)
		return
	}
	a, rest := newAct(artist, k)
	p.acts, p.rest = append(p.acts, a), append(p.rest, rest...)
}

// newAct reads an act of these kinds and returns the other names in it.
func newAct(artist string, kinds []string) (a act, rest []string) {
	a = act{kinds: kinds, is: []string{foldName(artist)}, sure: surely.MatchString(translate(artist, anywhere)) && !joined.MatchString(artist)}
	var others []string
	all := between.Split(artist, -1)
	for _, one := range all {
		if len(kindsIn(copies, one))+len(kindsIn(channels, one)) > 0 {
			a.is, a.own = append(a.is, pieces(one)...), append(a.own, read(one))
		} else {
			rest, others = append(rest, pieces(one)...), append(others, one)
		}
	}
	a.name, a.other = read(all...), read(others...)
	a.sure = a.sure && len(others) > 0
	return a, rest
}

// copies says whether the act is named after an artist of the song. "Marla &
// Cover Drive" are two artists, but "Simon & Garfunkel Tribute Band" is one act.
func (a *act) copies(other *Prepared) bool {
	return slices.ContainsFunc(other.Artists, func(n string) bool {
		n = read(between.Split(n, -1)...).s
		return a.name.count(n) > a.other.count(n)
	}) ||
		slices.ContainsFunc(a.own, func(t text) bool {
			return slices.ContainsFunc(other.pieces, func(n string) bool { return t.count(n) > 0 })
		})
}

// made are the kinds of version the artists of p stand for, next to the song
// of other. An act counts when it is named after an artist of the other song,
// or when nobody else on this one is an artist of it. With titled set, the
// title of the other song may name its artists too, as uploads by a label do.
func (p *Prepared) made(other *Prepared, titled bool) []string {
	if len(p.acts)+len(p.titled) == 0 {
		return p.makes
	}
	shared := func(names []string) bool {
		return slices.ContainsFunc(names, func(n string) bool {
			return slices.Contains(other.pieces, n) || titled && (other.head == n || other.line.count(n) > 0)
		})
	}
	out := slices.Clone(p.makes)
	for _, a := range p.acts {
		if !shared(a.is) && (a.sure || a.copies(other) || !shared(p.rest)) { // else the act is an artist of both
			out = append(out, a.kinds...)
		}
	}
	for _, a := range p.titled {
		// "Cover My Love - Live" by Love is a song, not an act, and so is
		// "Love Tribute - Live" when Love uploads it.
		if !shared(p.pieces) && !shared(a.is) && !other.entitled(a.is[0]) && a.copies(other) {
			out = append(out, a.kinds...)
		}
	}
	return all(out, nil)
}

// entitled says whether the name is that of the song, alone or beside its artist,
// as in "Marla Tribute" for the song "Tribute" by Marla.
func (p *Prepared) entitled(name string) bool {
	return name == p.title.name || slices.ContainsFunc(p.pieces, func(n string) bool {
		return name == n+p.title.name || name == p.title.name+n
	})
}

// all are the kinds of both, sorted and each once.
func all(a, b []string) []string {
	out := slices.Concat(a, b)
	slices.Sort(out)
	return slices.Compact(out)
}

// gap is how many seconds the lengths differ, and endless if one is unknown.
func gap(a, b *Prepared) float64 {
	if a.Seconds <= 0 || b.Seconds <= 0 {
		return math.Inf(1)
	}
	return math.Abs(a.Seconds - b.Seconds)
}

// codes reads the ISRCs of a file, which may have several.
func codes(s string) (out []string) {
	for _, c := range strings.FieldsFunc(s, func(r rune) bool { return strings.ContainsRune(";,/ ", r) }) {
		if c = strings.ToUpper(strings.ReplaceAll(c, "-", "")); c != "" {
			out = append(out, c)
		}
	}
	return out
}

// Versions are the kinds of version the title names, such as "live".
func (p *Prepared) Versions() []string { return p.title.versions }

// Code is the first ISRC of the song that is among these, or empty.
func (p *Prepared) Code(among []string) string {
	for _, c := range p.codes {
		if slices.Contains(among, c) {
			return c
		}
	}
	return ""
}

// sameCode says whether the ISRC settles it. Some remixers give the code of
// one song to another, so the length must not speak against it, and a karaoke
// file often has the code of the song it was made from.
func (want *Prepared) sameCode(have *Prepared, off float64) bool {
	if want.ISRC == "" || have.ISRC == "" || off > 15 && !math.IsInf(off, 1) ||
		!slices.ContainsFunc(want.codes, func(c string) bool { return slices.Contains(have.codes, c) }) {
		return false
	}
	for _, k := range []string{"instrumental", "a cappella"} {
		if slices.Contains(want.title.versions, k) != slices.Contains(have.title.versions, k) {
			return false
		}
	}
	return true
}

// otherNote says whether two notes of the same kind name different versions,
// such as two remixes of one song or "Super Slowed" and "Ultra Slowed".
func otherNote(w, h *parsed, off float64) bool {
	if w.note == h.note {
		return false
	}
	if digits(w.who) != digits(h.who) {
		return true
	}
	if w.who != h.who {
		if w.who == "" || h.who == "" { // only one of them says whose it is
			return off > 2 || ratio(w.note, h.note) < 0.6
		}
		if ratio(w.who, h.who) < 0.8 || []rune(w.who)[0] != []rune(h.who)[0] {
			return true
		}
	}
	return w.kind != h.kind && ratio(w.note, h.note) < 0.6
}

// reading compares the titles and returns the readings of both that fit best.
// YouTube uploads often read "Artist - Title".
func (want *Prepared) reading(have *Prepared, off float64) (w, h *parsed, title float64) {
	w, h = want.title, have.title
	if want.raw == "" || have.raw == "" {
		return w, h, 0
	}
	if want.raw == have.raw {
		return w, w, 1 // also when only one of them knows that "with X" is a guest
	}
	title = titleScore(w, h, off)
	for _, f := range want.artists {
		if f == "" {
			continue
		}
		if cut, ok := w.without(f); ok && (want.head != f || want.tail == nil || !onlyVersion(want.tail.called)) {
			title = max(title, titleScore(cut, h, off))
		}
		if have.tail != nil && (strings.HasPrefix(have.head, f) || len(f) >= 4 && strings.Contains(have.head, f)) {
			if s := titleScore(w, have.tail, off); s >= title {
				h, title = have.tail, s
			}
		}
		if cut, ok := have.title.without(f); ok {
			if s := titleScore(w, cut, off); s > title {
				h, title = cut, s
			}
		}
		if name, ok := strings.CutSuffix(have.title.name, "with"+f); ok && name == w.name {
			cut := *have.title
			cut.name, cut.full = name, name+strings.TrimPrefix(cut.full, cut.name)
			h, title = &cut, 1
		}
	}
	// "Billy - Piano Man" by Billy is a song and no piano version of "Billy".
	if t := want.tail; t != nil && t != w && slices.Contains(want.pieces, want.head) && !onlyVersion(t.called) {
		if s := titleScore(t, have.title, off); s > title {
			return t, have.title, s
		}
	}
	if t := have.tail; t != nil && t != h && slices.Contains(have.pieces, have.head) && !onlyVersion(t.called) {
		if s := titleScore(w, t, off); s > title {
			return w, t, s
		}
	}
	return w, h, title
}

// Near says how much sense it makes to ask a person whether have is the wanted
// song, from 0, not at all, to 1. Unlike Score it lets the title and the length
// lead: a stranger's upload of the song is worth a question, another song of
// the same artist is not.
func (want Prepared) Near(have Prepared) float64 {
	off := gap(&want, &have)
	w, h, title := want.reading(&have, 0) // what looks like a typo is worth asking about
	artist, _ := artistScore(&want, &have)
	if off <= 2 && min(len(w.name), len(h.name)) >= 5 && w.number == h.number &&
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
	artist, _ := artistScore(&want, &have)
	return want.title.name == have.title.name && !slices.Equal(want.title.versions, have.title.versions) && artist >= 0.9
}

// SameVersion says whether have may be the wanted song under another name: it
// is by the same artist, and neither the version nor a number such as that in
// "Part 2" speaks against it. Alike is how much the names have in common.
func (want Prepared) SameVersion(have Prepared) (alike float64, ok bool) {
	w, h, _ := want.reading(&have, 0)
	artist, _ := artistScore(&want, &have)
	ok = artist >= 0.9 && w.number == h.number && slices.Equal(want.made(&have, true), have.made(&want, false)) &&
		slices.Equal(w.versions, h.versions) && !otherNote(w, h, 0) && !want.otherGuests(&have) && !want.otherFilm(&have, gap(&want, &have))
	return ratio(w.name, h.name), ok
}

// Best returns the position of the library song that fits best, or -1 when
// none is good enough. Of two that fit as well, it takes the one closer in length.
func Best(want Song, library []Prepared) (int, float64) {
	w, at, best := Prepare(want), -1, 0.0
	for i := range library {
		if s := w.score(&library[i]); s > best || s == best && at >= 0 && gap(&w, &library[i]) < gap(&w, &library[at]) {
			at, best = i, s
		}
	}
	if best < Accept {
		return -1, best
	}
	return at, best
}

// titleScore compares two names. Off is how far apart the lengths are.
func titleScore(a, b *parsed, off float64) float64 {
	if a.name == "" || b.name == "" {
		return 0
	}
	if a.name == b.name || a.full == b.full {
		return 1
	}
	// "Part 2" and "Part 3" are one letter apart and still two songs.
	if a.number != b.number {
		return 0
	}
	s := ratio(a.name, b.name)
	switch spelled(a, b) {
	case same:
		return 1
	case likely:
		return max(s, 0.8)
	case perhaps:
		if off <= 2 {
			return max(s, 0.8)
		}
	}
	return min(s, 0.7)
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
