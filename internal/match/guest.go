package match

import (
	"regexp"
	"slices"
	"strings"
	"unicode"
)

var (
	// invited is a guest in a title, up to the end of the bracket or part.
	invited = regexp.MustCompile(`(?i)(?:(?:^|[\s(\[])(?:feat|ft|featuring)\b\.?|[(\[]\s*(?:duet\s+)?with\b)\s*([^()\[\]|]+)`)
	// shown is what a video comes with, as in "(With Lyrics)".
	shown = regexp.MustCompile(`(?i)\b(lyrics?|subtitles?|subs?|letra|paroles|testo|vocals?|video|audio)\b`)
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
}

func guestsIn(title string) (v visitors) {
	for _, m := range invited.FindAllStringSubmatch(title, -1) {
		who := strings.TrimSpace(pink.ReplaceAllString(dash.Split(m[1]+" ", 2)[0], "${1}i$2"))
		if shown.MatchString(who) {
			continue
		}
		v.with = strings.Contains(strings.ToLower(strings.TrimSuffix(m[0], m[1])), "with")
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

// numbered is a film's name and the number of its part. Of a year behind it
// other titles may say nothing.
var (
	yearBehind = regexp.MustCompile(`\s*\(?\b(19|20)\d\d\b\)?\s*$`)
	numbered   = regexp.MustCompile(`^(.*?)(\d*)$`)
)

func filmIn(title string) string {
	if m := filmed.FindStringSubmatch(translate(title, anywhere, inNote)); m != nil {
		return spellOne(yearBehind.ReplaceAllString(m[1], "")).spelt // "Part II" is "Part 2"
	}
	return ""
}

// otherGuests says whether both titles name guests and have none in common, as
// "Song (feat. A)" and "Song (feat. B)". A title without a guest says nothing,
// since many sites leave them out.
func (p *Prepared) otherGuests(q *Prepared) bool {
	if len(p.guests.names) == 0 || len(q.guests.names) == 0 || p.guests.with != q.guests.with || latin(p.guests.names) != latin(q.guests.names) {
		return false
	}
	known := func(v *visitors, by *Prepared) bool {
		return slices.ContainsFunc(v.names, func(n string) bool { return slices.Contains(by.pieces, n) || by.guests.has(n) }) ||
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
	a, b := numbered.FindStringSubmatch(p.film), numbered.FindStringSubmatch(q.film)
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
