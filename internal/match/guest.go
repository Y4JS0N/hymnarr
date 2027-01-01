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
	// onVideo is what may stand behind the guests without a bracket.
	onVideo = regexp.MustCompile(`(?i)(\S)\s+(official\s+)?(music\s+|lyrics?\s+)?(video|audio|lyrics?)\s*$`)
	// pink finds an "i" written as "!", as in "P!nk".
	pink = regexp.MustCompile(`(\pL)!(\pL)`)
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
