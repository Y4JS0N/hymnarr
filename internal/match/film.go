package match

import (
	"regexp"
	"slices"
	"strconv"
	"strings"
)

// movie is what a title such as `Main Theme (From "Thor 3: Ragnarok (2017)")`
// says about where the song is from. The names are folded.
type movie struct {
	whole string // "thor3ragnarok", as it is written
	text  string // "thorragnarok", without the numbers of its parts
	base  string // "thor", in front of the first number
	sub   string // "ragnarok", behind it
	parts []int  // 3, or 4 and 2 for "Stranger Things 4: Vol. 2"
	year  int    // 2017, or 0

	// episode says that the number counts in a saga, whose first film may go by
	// the bare name: "Star Wars: Episode IV" is also just "Star Wars".
	episode bool
	// noted says that a note in brackets ends the name, and onlyNoted that
	// nothing else follows the number: "KGF Chapter 2 (Hindi)".
	noted, onlyNoted bool
	// season says that it is a series. "Scream: Season 2" is not the film "Scream 2".
	season bool
	// full says that words on the soundtrack or the edition were cut off. A name
	// in front of them is not cut short.
	full bool
	// release is the part of a soundtrack that came out in many.
	release int
	// numbered is how much of whole the name and its first number take up.
	numbered int
}

const (
	// wording is what may stand in front of "Soundtrack" in a bracket, as in
	// "(A Netflix Original Series Soundtrack)".
	wording = `(?:an?|the|original|official|complete|motion\s+picture|film|movie|video|game|series|television|tv|netflix|hbo)`
	// unsigned is that without a bracket. "The Lego Movie Soundtrack" keeps its "Movie".
	unsigned = `(?:the\s+|official\s+|complete\s+|original\s+(?:(?:film|movie|video|game|television|tv)\s+)*|motion\s+picture\s+)`
)

var (
	// filmed is the name of a film in quotes.
	filmed = regexp.MustCompile(`(?i)\bfrom\s+[^"“”„«»()\[\]]{0,40}["“„«]([^"“”»]+)`)
	// yearOf is a year in brackets, and lastYear one without them at the end.
	yearOf   = regexp.MustCompile(`\s*[(\[]((?:19|20)\d\d)[)\]]`)
	lastYear = regexp.MustCompile(`\s+((?:19|20)\d\d)\s*$`)
	// soundtrack is what may stand behind a film's name.
	soundtrack = regexp.MustCompile(`(?i)(?:[\s,/:(\[–—-]*[(\[]\s*(?:(?:` + wording + `\s+)*(?:soundtrack|ost)|(?:` + wording + `\s+)*original\s+(?:` + wording + `\s+)*score)|` +
		`[\s,/:–—-]+(?:` + unsigned + `*(?:soundtrack|ost)|(?:the\s+|official\s+)*original\s+(?:(?:motion\s+picture|film|game|television|tv)\s+)*score)|` +
		`[\s,/:(\[–—-]+(?:original\s+(?:tv|television)\s+(?:movie|series)|music\s+from|the\s+album))\b.*$`)
	// edition may also stand in front of a subtitle: "Star Wars Special Edition: A New Hope".
	edition = regexp.MustCompile(`(?i)[\s,/:(\[–—-]+(?:(?:super\s+)?deluxe|remaster(?:ed)?|uncut|director['’]?s\s+cut|(?:\d+th\s+)?(?:expanded|extended|special|anniversary|collector['’]?s)\s+edition)\b[^:–—-]*`)
	// partOf is the number of a film, with a word in front of it or without one:
	// "Dune: Part Two", "Camp Rock 2", "Halloween II", "Final Fantasy X-2".
	partOf   = regexp.MustCompile(`[\s:,(\[–—-](?i:(part|pt|vol|volume|chapter|season|series|saison|serie|stagione|temporada|staffel|episode))\b\.?[\s–—-]*((?i:one|two|three|four|five|six|seven|eight|nine|ten|[ivx]+)|\d{1,3})\b|[\s:–—-](\d{1,2}|[ivx]{2,}|[IVX]+)(?:[.-](\d+)\b|(½|\s1/2\b)|\b)`)
	partWord = regexp.MustCompile(`(?i)^(?:part|pt)$`)
	// inMany is a soundtrack that may come out in many parts, as those of Korean series do.
	inMany   = regexp.MustCompile(`(?i)\b(?:ost|tv|television)\b`)
	inDigits = regexp.MustCompile(`\d-$`)
	// single is a numeral that may be a mere letter, if another one is tied to it.
	single   = regexp.MustCompile(`^[IVX]$`)
	lettered = regexp.MustCompile(`^-\pL`)
	goesOn   = regexp.MustCompile(`^['’]|^\s+\pL`)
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
	name := strings.TrimSpace(m[1])
	if y := yearOf.FindStringSubmatch(name); y != nil {
		f.year, name = partNumber(y[1]), yearOf.ReplaceAllString(name, "")
	}
	var words []string // what stands in front of, between and behind the numbers
	var whole []string
	add := func(s string) {
		words = append(words, edition.ReplaceAllString(soundtrack.ReplaceAllString(s, ""), ""))
		whole = append(whole, words[len(words)-1])
		f.full = f.full || words[len(words)-1] != s
	}
	end := 0
	for _, at := range partOf.FindAllStringSubmatchIndex(name, -1) {
		from, to := max(at[4], at[6]), max(at[5], at[7])
		n := partNumber(name[from:to])
		if n == 0 || at[6] >= 0 && inDigits.MatchString(name[:at[0]+1]) || // "9-1-1"
			at[6] >= 0 && single.MatchString(name[from:to]) && lettered.MatchString(name[to:]) ||
			name[at[0]:to] == " I" && goesOn.MatchString(name[to:]) { // "The X-Files", "What I Did"
			continue
		}
		if at[2] >= 0 && partWord.MatchString(name[at[2]:at[3]]) && inMany.MatchString(soundtrack.FindString(name[end:at[0]])) { // "Goblin OST Part 9"
			add(name[end:at[0]])
			f.release, end = n, at[1]
			continue
		}
		if len(f.parts) == 0 || n > 1 { // "Thor 3, Part One" may leave out its part
			f.parts = append(f.parts, n)
		}
		if at[8] >= 0 { // also the 0 in "2.0"
			f.parts = append(f.parts, partNumber(name[at[8]:at[9]]))
		} else if at[10] >= 0 {
			f.parts = append(f.parts, 50) // "The Lion King 1½"
		}
		if at[2] >= 0 {
			switch strings.ToLower(name[at[2]:at[3]]) {
			case "episode":
				f.episode = true
			case "season", "series", "saison", "serie", "stagione", "temporada", "staffel":
				f.season = true
			}
		}
		add(name[end:at[0]])
		whole, end = append(whole, name[at[0]:at[1]]), at[1]
	}
	last := name[end:]
	// Behind a part a number is the year. Elsewhere it may be a part of the name.
	if y := lastYear.FindStringSubmatch(last); y != nil && len(f.parts) > 0 && f.year == 0 {
		f.year, last = partNumber(y[1]), lastYear.ReplaceAllString(last, "")
	}
	add(last)
	last = strings.TrimLeft(strings.TrimSpace(words[len(words)-1]), ")] ")
	// The bracket is open if "Soundtrack" was cut off in it.
	f.noted = strings.HasSuffix(last, ")") || strings.HasSuffix(last, "]") || strings.LastIndexAny(last, "([") > strings.LastIndexAny(last, ")]")
	f.onlyNoted = f.noted && strings.IndexAny(last, "([") == 0
	fold := func(s ...string) string { return spellOne(strings.Join(s, " ")).spelt }
	f.whole, f.text, f.base, f.sub = fold(whole...), fold(words...), fold(words[0]), fold(words[1:]...)
	f.numbered = len(fold(whole[:min(2, len(whole))]...))
	return f
}

// otherFilm says whether the titles name different films, as every film has its
// "Main Theme". One film may have two names, so the same length clears it.
func (p *Prepared) otherFilm(q *Prepared, off float64) bool {
	a, b := p.film, q.film
	if off <= 2 || a.whole == "" || b.whole == "" || latin([]string{a.whole}) != latin([]string{b.whole}) {
		return false
	}
	if a.year > 0 && b.year > 0 && max(a.year, b.year)-min(a.year, b.year) > 1 { // sites often disagree by one
		return true
	}
	if a.release > 0 && b.release > 0 && a.release != b.release {
		return true
	}
	if a.season != b.season && len(a.parts) > 0 && len(b.parts) > 0 && a.parts[0]+b.parts[0] > 2 {
		return true
	}
	if a.whole == b.whole || a.unnumbered(b) || b.unnumbered(a) {
		return false
	}
	if len(a.parts) > 0 || len(b.parts) > 0 {
		return !slices.Equal(a.parts, b.parts) || a.text != b.text &&
			(!sameBase(a.base, b.base) || a.sub != "" && b.sub != "" && !alike(a.sub, b.sub))
	}
	// "Halloween 1978" is "Halloween (1978)", but "Blade Runner 2049" is not "Blade Runner".
	bare := func(f, g movie) bool { return f.year > 0 && f.text+strconv.Itoa(f.year) == g.text }
	if bare(a, b) || bare(b, a) {
		return false
	}
	short := a
	if len(b.text) < len(a.text) {
		short = b
	}
	letters := func(s string) string { return strings.Trim(s, "0123456789") }
	return !alike(a.text, b.text) || short.full && !sameBase(a.text, b.text) || letters(a.text) == letters(b.text)
}

// unnumbered says whether f is g without its number: "Thor: Ragnarok" is "Thor
// 3: Ragnarok", and "Dune" is "Dune: Part One".
func (f movie) unnumbered(g movie) bool {
	one := slices.Equal(f.parts, []int{1}) && f.sub == ""
	if len(f.parts) > 0 && len(g.parts) > 1 && slices.Equal(f.parts, g.parts[1:]) && f.text == g.text && g.sub != "" { // "Mockingjay, Part 2"
		return true
	}
	if len(g.parts) == 0 || len(f.parts) > 0 && !one {
		return false
	}
	the := func(s string) string { return strings.TrimPrefix(s, "the") }
	if front, ok := strings.CutSuffix(f.text, the(g.sub)); ok && !(f.noted && g.onlyNoted) && len(g.sub) >= 4 && (!one || len(g.parts) == 1) && (the(front) == "" || alike(front, g.base)) {
		return true
	}
	if one {
		return false
	}
	// "The 39 Steps" is "39 Steps". The "V" in "Batman V Superman" is no number,
	// if the other title has it as well.
	short, long := f.whole, g.whole
	if len(short) > len(long) {
		short, long = long, short
	}
	if len(short) >= 4 && strings.HasSuffix(long, short) || len(short) > g.numbered && strings.HasPrefix(long, short) {
		return true
	}
	// "Pushpa2" is "Pushpa 2", and "Step Up 3D" is "Step Up 3".
	if behind, ok := strings.CutPrefix(f.whole, g.base+strconv.Itoa(g.parts[0])); ok && len(g.parts) == 1 && strings.TrimLeft(behind, "0123456789") == behind {
		return true
	}
	first := slices.Equal(g.parts, []int{1})
	return (g.episode || first) && (f.text == g.text || sameBase(f.text, g.base)) ||
		first && len(f.text) >= 4 && strings.HasPrefix(g.base, f.text) // "Guardians: Awesome Mix Vol. 1"
}

// sameBase is stricter than alike, as "Call of Duty" begins more than one name.
func sameBase(a, b string) bool {
	if len(a) > len(b) {
		a, b = b, a
	}
	return a == b || len(a) >= 4 && strings.HasSuffix(b, a) || ratio(a, b) >= 0.8
}
