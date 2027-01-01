package match

import (
	"regexp"
	"slices"
	"strconv"
	"strings"
	"unicode"
)

var (
	// invited is a guest in a title, up to the end of the bracket or part.
	invited = regexp.MustCompile(`(?i)(?:(?:^|[\s(\[])(?:feat|ft|featuring)\b\.?|[(\[]\s*(?:duet\s+)?with\b)\s*([^()\[\]|]+)`)
	// shown is what a video comes with, as in "(With Lyrics)".
	shown = regexp.MustCompile(`(?i)\b(lyrics?|subtitles?|subs?|letra|paroles|testo|vocals?|video|audio)\b`)
	// onVideo is what may stand behind the guests without a bracket.
	onVideo = regexp.MustCompile(`(?i)(\S)\s+(official\s+)?(music\s+|lyrics?\s+)?(video|audio|lyrics?)\s*$`)
	// pink finds an "i" written as "!", as in "P!nk".
	pink = regexp.MustCompile(`(\pL)!(\pL)`)
	// filmed is the film a song is from, if its name is quoted.
	filmed = regexp.MustCompile(`(?i)\bfrom\s+[^"“”„«»()\[\]]{0,40}["“„«]([^"“”»]+)`)
)

// visitors are the guests a title speaks of, folded, and the words they are
// named with. Nobody can say where a name ends in "ft. SZA Remastered".
type visitors struct {
	names, words []string
	with         bool // "with" may also be followed by something else, as in "(With Intro)"
	sure         bool // but not if the name is one of the song's artists
}

func guestsIn(title string) (v visitors) {
	for _, m := range invited.FindAllStringSubmatch(title, -1) {
		who := strings.TrimSpace(pink.ReplaceAllString(dash.Split(m[1]+" ", 2)[0], "${1}i$2"))
		with := strings.Contains(strings.ToLower(strings.TrimSuffix(m[0], m[1])), "with")
		if !with {
			who = onVideo.ReplaceAllString(who, "$1") // "ft. SZA Official Video"
		}
		if shown.MatchString(who) {
			continue
		}
		v.with = with
		v.names = append(v.names, pieces(who)...)
		for _, w := range strings.Fields(who) {
			if f := Fold(w); f != "" {
				v.words = append(v.words, f)
			}
		}
	}
	return v
}

// has says whether the guests are also named here: by a name that is alike, or
// by all words of a short one in a row.
func (v *visitors) has(name string) bool {
	if slices.ContainsFunc(v.names, func(n string) bool { return alike(n, name) }) {
		return true
	}
	for i := range v.words {
		for j := i + 1; j <= len(v.words); j++ {
			if strings.Join(v.words[i:j], "") == name {
				return true
			}
		}
	}
	return false
}

var (
	// yearOf is the year behind a film's name. Other titles may leave it out, but
	// in "Blade Runner 2049" it is a part of the name.
	yearOf = regexp.MustCompile(`\s*[(\[]((?:19|20)\d\d)[)\]]\s*$`)
	// part is the word in front of a film's number, as in "Dune: Part Two".
	part = regexp.MustCompile(`(?i)[\s:,(\[-]+(?:part|pt\.?|vol\.?|volume|chapter)\s+([^\s)\]]+)[)\]]?\s*$`)
	// numbered is a film's name and the number of its part.
	numbered = regexp.MustCompile(`^(.*?)(\d*)$`)
)

var ordinals = []string{"one", "two", "three", "four", "five", "six", "seven", "eight"}

// filmIn is the film a title speaks of, with "Part II" as "2", and its year.
func filmIn(title string) (film, year string) {
	m := filmed.FindStringSubmatch(translate(title, anywhere, inNote))
	if m == nil {
		return "", ""
	}
	if y := yearOf.FindStringSubmatch(m[1]); y != nil {
		year = y[1]
	}
	name := yearOf.ReplaceAllString(m[1], "")
	if n := part.FindStringSubmatchIndex(name); n != nil {
		number := name[n[2]:n[3]]
		if i := slices.Index(ordinals, strings.ToLower(number)); i >= 0 {
			number = strconv.Itoa(i + 1)
		}
		if name = name[:n[0]]; number != "1" && !strings.EqualFold(number, "i") { // "Dune" is "Dune: Part One"
			name += " " + number
		}
	}
	return spellOne(name).spelt, year
}

// otherGuests says whether both titles name guests and have none in common, as
// "Song (feat. A)" and "Song (feat. B)". A title without a guest says nothing,
// since many sites leave them out.
func (p *Prepared) otherGuests(q *Prepared) bool {
	if len(p.guests.names) == 0 || len(q.guests.names) == 0 || latin(p.guests.names) != latin(q.guests.names) {
		return false
	}
	if a, b := &p.guests, &q.guests; a.with != b.with && !(a.with && a.sure) && !(b.with && b.sure) {
		return false
	}
	known := func(v *visitors, by *Prepared) bool {
		return slices.ContainsFunc(v.names, func(n string) bool {
			return slices.Contains(by.pieces, n) || by.guests.has(n) || len(n) >= 4 && strings.Contains(by.head, n) // "A & B feat. C - Song"
		}) ||
			slices.ContainsFunc(by.pieces, v.has)
	}
	return !known(&p.guests, q) && !known(&q.guests, p)
}

// otherFilm says whether the titles name different films, as every film has its
// "Main Theme". One film may have two names, so the same length clears it.
func (p *Prepared) otherFilm(q *Prepared, off float64) bool {
	if off <= 2 || p.film == "" || q.film == "" || latin([]string{p.film}) != latin([]string{q.film}) {
		return false
	}
	if p.year != "" && q.year != "" && p.year != q.year { // "Godzilla (1998)" and "Godzilla (2014)"
		return true
	}
	a, b := numbered.FindStringSubmatch(p.film), numbered.FindStringSubmatch(q.film)
	if a[1] == b[1] && (a[2] != "" && a[2] == q.year || b[2] != "" && b[2] == p.year) { // "Halloween 1978"
		return false
	}
	return !alike(p.film, q.film) || a[1] == b[1] && a[2] != b[2] // "Halloween" and "Halloween II"
}

// alike says whether two names may be one, also when one is cut short.
func alike(a, b string) bool {
	if len(a) > len(b) {
		a, b = b, a
	}
	return a == b || len(a) >= 4 && strings.Contains(b, a) || ratio(a, b) >= 0.8
}

func latin(names []string) bool {
	return !strings.ContainsFunc(strings.Join(names, ""), func(r rune) bool { return unicode.IsLetter(r) && !unicode.Is(unicode.Latin, r) })
}
