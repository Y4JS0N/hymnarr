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
	// behind is what may follow the guests without a bracket, as in "ft. SZA HD".
	behind = regexp.MustCompile(`(?i)\s+(prod\b|hd\b|hq\b|4k\b|visuali[sz]er\b|official\b|live\b|explicit\b|clean\b|m/?v\b|#|["“„]).*$`)
	// pink finds an "i" written as "!", as in "P!nk".
	pink = regexp.MustCompile(`(\pL)!(\pL)`)
	// filmed is the film a song is from, if its name is quoted.
	filmed = regexp.MustCompile(`(?i)\bfrom\s+[^"“”„«»()\[\]]{0,40}["“„«]([^"“”»]+)`)
)

// guestsIn are the names of the guests a title speaks of.
func guestsIn(title string) (out []string) {
	for _, m := range invited.FindAllStringSubmatch(title, -1) {
		who := pink.ReplaceAllString(dash.Split(m[1]+" ", 2)[0], "${1}i$2")
		if shown.MatchString(who) {
			continue
		}
		for _, n := range pieces(strings.TrimSpace(behind.ReplaceAllString(who, ""))) {
			if !slices.Contains(out, n) {
				out = append(out, n)
			}
		}
	}
	return out
}

func filmIn(title string) string {
	if m := filmed.FindStringSubmatch(translate(title, anywhere, inNote)); m != nil {
		return spellOne(m[1]).spelt // "Part II" is "Part 2"
	}
	return ""
}

// otherGuests says whether both titles name guests and have none in common, as
// "Song (feat. A)" and "Song (feat. B)". A title without a guest says nothing,
// since many sites leave them out.
func (p *Prepared) otherGuests(q *Prepared) bool {
	if len(p.guests) == 0 || len(q.guests) == 0 || latin(p.guests) != latin(q.guests) {
		return false
	}
	known := func(names []string, by *Prepared) bool {
		return slices.ContainsFunc(names, func(n string) bool {
			return slices.Contains(by.pieces, n) || slices.ContainsFunc(by.guests, func(g string) bool { return alike(n, g) })
		})
	}
	return !known(p.guests, q) && !known(q.guests, p)
}

// otherFilm says whether the titles name different films, as every film has its
// "Main Theme". One film may have two names, so the same length clears it.
func (p *Prepared) otherFilm(q *Prepared, off float64) bool {
	return off > 2 && p.film != "" && q.film != "" && latin([]string{p.film}) == latin([]string{q.film}) &&
		(digits(p.film) != digits(q.film) || !alike(p.film, q.film))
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
