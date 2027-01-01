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

	// episode says that the part is one of a saga, whose first film may go by
	// the bare name: "Star Wars: Episode IV" is also just "Star Wars".
	episode bool
	// short and amid are the name and the part, if the number amid it is one.
	short string
	amid  int
}

// sequel reads the number amid the name as the part, if g has the name in front of it.
func (f movie) sequel(g movie) movie {
	if f.short != "" && (f.short == g.name || f.short == g.short) {
		f.name, f.part = f.short, f.amid
	}
	return f
}

var (
	// filmed is the name of a film in quotes.
	filmed = regexp.MustCompile(`(?i)\bfrom\s+[^"“”„«»()\[\]]{0,40}["“„«]([^"“”»]+)`)
	// yearOf is a year in brackets, and lastYear one without them at the end.
	yearOf   = regexp.MustCompile(`\s*[(\[]((?:19|20)\d\d)[)\]]`)
	lastYear = regexp.MustCompile(`\s+((?:19|20)\d\d)\s*$`)
	// partOf is a numbered part, with a subtitle or without: "Chapter 3 - Parabellum".
	partOf    = regexp.MustCompile(`(?i)[\s:,(\[–—-]+(?:part|pt|vol|volume|chapter|episode)\b\.?\s*([a-z]+|\d+)\b[)\]]?`)
	episodeOf = regexp.MustCompile(`(?i)episode`)
	// numberIn is a number in front of a subtitle, as in "Camp Rock 2: The Final Jam".
	numberIn = regexp.MustCompile(`\s+(\d{1,2}|[ivx]+|[IVX]+)(?:\s*:|\s+[–—-])\s`)
	// numberAmid may be one too, as in "Pushpa 2 The Rule", or a word of the
	// name, as in "Highest 2 Lowest".
	numberAmid = regexp.MustCompile(`\s+(\d{1,2}|[ivx]{2,}|[IVX]{2,})\s+\pL`)
	// lastNumber is a number at the end, as in "Toy Story 3" and "Halloween II".
	lastNumber = regexp.MustCompile(`\s+(\d{1,2}|[ivx]+|[IVX]+)\s*$`)
)

var (
	numeral = regexp.MustCompile(`^(x{0,3})(ix|iv|v?i{0,3})$`)
	units   = []string{"", "i", "ii", "iii", "iv", "v", "vi", "vii", "viii", "ix"}
	inWords = []string{"", "one", "two", "three", "four", "five", "six", "seven", "eight", "nine", "ten"}
)

// partNumber reads "2", "02", "II" and "Two". It is 0 for any other word.
func partNumber(s string) int {
	if n, err := strconv.Atoi(s); err == nil {
		return n
	}
	s = strings.ToLower(s)
	if m := numeral.FindStringSubmatch(s); m != nil {
		return 10*len(m[1]) + slices.Index(units, m[2])
	}
	return max(slices.Index(inWords, s), 0)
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
	// read takes the number and cuts the name in front of it. What follows is a subtitle.
	read := func(re *regexp.Regexp) []int {
		at := re.FindStringSubmatchIndex(name)
		if at == nil || partNumber(name[at[2]:at[3]]) == 0 {
			return nil
		}
		f.part = partNumber(name[at[2]:at[3]])
		return at
	}
	if at := read(partOf); at != nil {
		// Behind a part a number is the year. Elsewhere it may be a part of the name.
		if y := lastYear.FindStringSubmatch(name[at[1]:]); y != nil && f.year == 0 {
			f.year = partNumber(y[1])
		}
		f.episode, name = episodeOf.MatchString(name[at[0]:at[1]]), name[:at[0]]
	} else if at := read(numberIn); at != nil {
		name = name[:at[0]]
	} else if at := read(lastNumber); at != nil {
		name = name[:at[0]]
	} else if at := numberAmid.FindStringSubmatchIndex(name); at != nil {
		f.amid, f.short = partNumber(name[at[2]:at[3]]), spellOne(name[:at[0]]).spelt
	}
	f.name = spellOne(name).spelt
	return f
}

// otherFilm says whether the titles name different films, as every film has its
// "Main Theme". One film may have two names, so the same length clears it.
func (p *Prepared) otherFilm(q *Prepared, off float64) bool {
	a, b := p.film.sequel(q.film), q.film.sequel(p.film)
	if off <= 2 || a.name == "" || b.name == "" || latin([]string{a.name}) != latin([]string{b.name}) {
		return false
	}
	bareSaga := a.episode && !b.episode && b.part == 1 || b.episode && !a.episode && a.part == 1
	if a.part != b.part && !bareSaga || a.year > 0 && b.year > 0 && max(a.year, b.year)-min(a.year, b.year) > 1 { // sites often disagree by one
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
