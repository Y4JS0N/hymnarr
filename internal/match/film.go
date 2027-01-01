package match

import (
	"regexp"
	"slices"
	"strconv"
	"strings"
)

// movie is what a title such as `Main Theme (From "Dune: Part Two (2024)")` says
// about where the song is from.
type movie struct {
	name string // without the part and the year, folded
	part int    // 2, and 1 if no part is named
	year int    // 2024, or 0
}

var (
	// filmed is the name of a film in quotes.
	filmed = regexp.MustCompile(`(?i)\bfrom\s+[^"“”„«»()\[\]]{0,40}["“„«]([^"“”»]+)`)
	// yearOf is a year in brackets, and lastYear one without them at the end.
	yearOf   = regexp.MustCompile(`\s*[(\[]((?:19|20)\d\d)[)\]]`)
	lastYear = regexp.MustCompile(`\s+((?:19|20)\d\d)\s*$`)
	// partOf is a numbered part, with a subtitle or without: "Chapter 3 - Parabellum".
	partOf = regexp.MustCompile(`(?i)[\s:,(\[–—-]+(?:part|pt|vol|volume|chapter)\b\.?\s*([a-z]+|\d+)\b[)\]]?`)
	// numberIn is a number in front of a subtitle, as in "Camp Rock 2: The Final Jam".
	numberIn = regexp.MustCompile(`\s+(\d{1,2}|[ivx]+|[IVX]+)\s*:\s`)
	// lastNumber is a number at the end, as in "Toy Story 3" and "Halloween II".
	lastNumber = regexp.MustCompile(`\s+(\d{1,2}|[ivx]+|[IVX]+)\s*$`)
)

var (
	numerals = []string{"", "i", "ii", "iii", "iv", "v", "vi", "vii", "viii", "ix", "x"}
	inWords  = []string{"", "one", "two", "three", "four", "five", "six", "seven", "eight", "nine", "ten"}
)

// partNumber reads "2", "02", "II" and "Two". It is 0 for any other word.
func partNumber(s string) int {
	if n, err := strconv.Atoi(s); err == nil {
		return n
	}
	s = strings.ToLower(s)
	return max(slices.Index(numerals, s), slices.Index(inWords, s), 0)
}

func filmIn(title string) (f movie) {
	m := filmed.FindStringSubmatch(translate(title, anywhere, inNote))
	if m == nil {
		return f
	}
	name := m[1]
	if y := yearOf.FindStringSubmatch(name); y != nil {
		f.year, name = partNumber(y[1]), yearOf.ReplaceAllString(name, "")
	}
	f.part = 1
	if at := partOf.FindStringSubmatchIndex(name); at != nil && partNumber(name[at[2]:at[3]]) > 0 {
		f.part = partNumber(name[at[2]:at[3]])
		// Behind a part a number is the year. Elsewhere it may be a part of the name.
		if y := lastYear.FindStringSubmatch(name[at[1]:]); y != nil && f.year == 0 {
			f.year = partNumber(y[1])
		}
		name = name[:at[0]] // what follows is a subtitle
	} else if at := numberIn.FindStringSubmatchIndex(name); at != nil {
		f.part, name = partNumber(name[at[2]:at[3]]), name[:at[0]]
	} else if at := lastNumber.FindStringSubmatchIndex(name); at != nil {
		f.part, name = partNumber(name[at[2]:at[3]]), name[:at[0]]
	}
	f.name = spellOne(name).spelt
	return f
}

// otherFilm says whether the titles name different films, as every film has its
// "Main Theme". One film may have two names, so the same length clears it.
func (p *Prepared) otherFilm(q *Prepared, off float64) bool {
	a, b := p.film, q.film
	if off <= 2 || a.name == "" || b.name == "" || latin([]string{a.name}) != latin([]string{b.name}) {
		return false
	}
	if a.part != b.part || a.year > 0 && b.year > 0 && max(a.year, b.year)-min(a.year, b.year) > 1 { // sites often disagree by one
		return true
	}
	if a.name == b.name {
		return false
	}
	// "Halloween 1978" is "Halloween (1978)", but "Blade Runner 2049" is not "Blade Runner".
	bare := func(f, g movie) bool { return f.year > 0 && f.name+strconv.Itoa(f.year) == g.name }
	if bare(a, b) || bare(b, a) {
		return false
	}
	letters := func(s string) string { return strings.Trim(s, "0123456789") }
	return !alike(a.name, b.name) || letters(a.name) == letters(b.name)
}
