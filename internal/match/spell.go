package match

import (
	"regexp"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"
)

// spelling is a name written in one way, so that two ways to spell it compare
// as equal: "Pt. II" and "Part 2", "Livin'" and "Living".
type spelling struct {
	spelt  string   // all of it, without spaces
	core   []string // the words that do not come and go
	small  string   // those that do
	number string   // the numbers in it
}

// foldName folds a name, but keeps one that has no letters, such as "???".
func foldName(s string) string {
	if f := Fold(s); f != "" {
		return f
	}
	return strings.Map(func(r rune) rune {
		if unicode.IsSpace(r) || unicode.IsMark(r) || r == 0 {
			return -1
		}
		return r
	}, s)
}

var (
	word    = regexp.MustCompile(`[\pL\pM\pN'’*$]+|[&+]`)
	rocknr  = regexp.MustCompile(`(?i)(\pL)\s*['’]n(['’]\s*|\s+)(\pL)`) // "Rock'n'Roll"
	glued   = regexp.MustCompile(`^(pt|part|vol)(\d+)$`)
	counted = regexp.MustCompile(`^(part|volume|chapter|act|episode)$`)
	hidden  = regexp.MustCompile(`\pL\*+\pL`)
	// Only these: "Mourning" is not "Morning", and "Fourth" is not "Forth".
	british = regexp.MustCompile(`^(col|fav|flav|hon|hum|lab|neighb|harb|rum|vap|arm|behavi|sav|glam)our`)
	// Without the apostrophe only these: "Raisin" is not "Raising".
	sung    = regexp.MustCompile(`^(\pL{5,}|com|danc|do|feel|fuck|go|liv|look|lov|mov|noth|rock|roll|runn|talk|wait|walk)in$`)
	number  = regexp.MustCompile(`^\d+$`)
	ooh     = regexp.MustCompile(`^o+h+$`)
	article = regexp.MustCompile(`^(the|an?|der|die|das)$`)
	// about are words that tell of the video when they stand at the end.
	about = regexp.MustCompile(`^(official|unofficial|oficial|officiel(le)?|ufficiale|offizielles|clipe?|videoclipe?|musikvideo|music|video|audio|visuali[sz]er|lyrics?|hd|hq|4k)$`)
)

// spellings are the words that are often written in another way.
var spellings = map[string]string{
	"pt": "part", "vol": "volume", "&": "and", "+": "and", "n": "and", "und": "and", "u": "you",
	"o": "of", "ol": "old", "lil": "little", "cause": "because", "cuz": "because", "coz": "because",
	"nite": "night", "tonite": "tonight", "thru": "through", "tho": "though", "til": "till", "okay": "ok",
	"ur": "your", "luv": "love", "em": "them", "bout": "about",
	"grey": "gray", "centre": "center", "theatre": "theater", "versus": "vs",
	"mr": "mister", "sgt": "sergeant", "ms": "miss", "prolog": "prologue", "epilog": "epilogue",
	"ii": "2", "iii": "3", "iv": "4", "vi": "6", "vii": "7", "viii": "8", "ix": "9",
}

// spoken are two words that are often written as one.
var spoken = map[string][2]string{
	"wanna": {"want", "to"}, "gonna": {"going", "to"}, "gotta": {"got", "to"},
	"gimme": {"give", "me"}, "lemme": {"let", "me"}, "cannot": {"can", "not"},
	"lotta": {"lot", "of"}, "kinda": {"kind", "of"}, "outta": {"out", "of"},
}

// short are words that were drawn together. Without the apostrophe only those
// that are no other word: "Ill" and "Were" are. "She'd" can be two things.
var short = []struct {
	re *regexp.Regexp
	to string
}{
	{regexp.MustCompile(`(?i)\bcan'?t\b`), "can not"},
	{regexp.MustCompile(`(?i)\bwon't\b`), "will not"},
	{regexp.MustCompile(`(?i)\b(do|does|did|is|are|was|were|would|could|should|have|has|had)(n't|nt)\b`), "$1 not"},
	{regexp.MustCompile(`(?i)\bi'?m\b`), "i am"},
	{regexp.MustCompile(`(?i)\b(i|you|we|they)'ve\b`), "$1 have"},
	{regexp.MustCompile(`(?i)\b(you|we|they)'re\b`), "$1 are"},
	{regexp.MustCompile(`(?i)\b(i|you|he|she|it|we|they|that|there)'ll\b`), "$1 will"},
	{regexp.MustCompile(`(?i)\b(he|she|it|that|what|there|here|where|who|how)'s\b`), "$1 is"},
	{regexp.MustCompile(`(?i)\blet'?s\b`), "let us"},
}

// long writes them out.
func long(name string) string {
	name = strings.ReplaceAll(name, "’", "'")
	for _, s := range short {
		name = s.re.ReplaceAllString(name, s.to)
	}
	return name
}

// after "Part" these are numbers too.
var numbers = map[string]string{
	"i": "1", "v": "5", "x": "10", "one": "1", "two": "2", "three": "3", "four": "4", "five": "5",
	"six": "6", "seven": "7", "eight": "8", "nine": "9", "ten": "10",
}

// umlauts are also written with an e. The other way round "Poet" would be "Pot".
var umlauts = strings.NewReplacer("ä", "ae", "ö", "oe", "ü", "ue", "a\u0308", "ae", "o\u0308", "oe", "u\u0308", "ue",
	"Ä", "ae", "Ö", "oe", "Ü", "ue", "A\u0308", "ae", "O\u0308", "oe", "U\u0308", "ue")

// spell reads a name, and one with umlauts or short forms in both ways they
// are written.
func spell(name string) []spelling {
	name = rocknr.ReplaceAllString(plain(name), "$1 & $3")
	out := []spelling{spellOne(name)}
	if wide := umlauts.Replace(name); wide != name {
		out = append(out, spellOne(wide))
	}
	if s := spellOne(long(name)); s.spelt != out[0].spelt {
		out = append(out, s)
	}
	return out
}

func spellOne(name string) (s spelling) {
	var found, words []string
	for _, w := range word.FindAllString(name, -1) {
		f := Fold(w)
		switch {
		case w == "&" || w == "+":
			f = w
		case hidden.MatchString(w):
			f = strings.ToLower(strings.NewReplacer("'", "", "’", "").Replace(w)) // "sh*t"
		case sung.MatchString(f) || len(f) >= 4 && strings.HasSuffix(f, "in") && strings.HasSuffix(strings.ReplaceAll(w, "’", "'"), "'"):
			f += "g"
		}
		if m := glued.FindStringSubmatch(f); m != nil {
			found = append(found, m[1])
			f = m[2]
		}
		if f != "" {
			found = append(found, f)
		}
	}
	for i, w := range found {
		// At an end "N" and "O" are letters, as in "Vitamin N", and "&" a mere sign.
		if to, ok := spellings[w]; ok && (to != "and" && to != "of" || i > 0 && i < len(found)-1) {
			w = to
		} else if w == "&" || w == "+" {
			continue
		}
		if w == "st" && slices.ContainsFunc(found[i+1:], func(w string) bool { return !about.MatchString(w) }) { // at the end it is a street
			w = "saint"
		}
		if ooh.MatchString(w) {
			w = "oh"
		}
		if to, ok := numbers[w]; ok && len(words) > 0 && counted.MatchString(words[len(words)-1]) {
			w = to
		}
		if two, ok := spoken[w]; ok {
			words = append(words, two[0])
			w = two[1]
		}
		if n := len(w) - 3; n >= 2 && strings.HasSuffix(w, "ie") && w[n] == w[n-1] { // "Bennie"
			w = w[:n+1] + "y"
		}
		if n := len(words) - 1; w == "right" && n >= 0 && words[n] == "all" {
			words[n] = "alright"
			continue
		}
		words = append(words, british.ReplaceAllString(w, "${1}or"))
	}
	tail := len(words)
	for tail > 1 && about.MatchString(words[tail-1]) {
		tail--
	}
	if !video(words[tail:]) {
		tail = len(words)
	}
	for i, w := range words {
		s.spelt += w
		if i >= tail || w == "and" || i < tail-1 && (article.MatchString(w) || w == "part" && number.MatchString(words[i+1])) {
			s.small += w // but the "A" of "Plan A" is no article
		} else {
			s.core = append(s.core, w)
		}
	}
	s.number = digits(strings.Join(s.core, "")) // not that of "4K"
	return s
}

var (
	clip  = regexp.MustCompile(`^clipe?$`)
	whose = regexp.MustCompile(`^(official|oficial|officiel(le)?|ufficiale)$`)
)

// video says whether the words only tell of a video. "Music" alone does not,
// and "Clip" only when it is an official one, as in "Clip Officiel".
func video(words []string) bool {
	if slices.ContainsFunc(words, clip.MatchString) && !slices.ContainsFunc(words, whose.MatchString) {
		return false
	}
	return !slices.ContainsFunc(words, func(w string) bool { return !about.MatchString(w) }) &&
		slices.ContainsFunc(words, func(w string) bool { return w != "music" })
}

// How sure it is that two different names are two spellings of one.
const (
	different = iota // two songs
	perhaps          // if the lengths agree
	likely
	same
)

// spelled compares word by word. One letter makes another song of "Calling"
// and "Falling", but not of a long name with a typo in it.
func spelled(a, b *parsed) (best int) {
	for i := range a.spellings {
		for j := range b.spellings {
			best = max(best, compare(&a.spellings[i], &b.spellings[j], ratio(a.name, b.name)))
		}
	}
	return best
}

// compare gets how much the whole names are alike.
func compare(a, b *spelling, alike float64) int {
	if a.spelt == "" || b.spelt == "" {
		return different
	}
	if a.spelt == b.spelt {
		return same
	}
	x, y := a.core, b.core
	if len(x) > 0 && strings.Join(x, "") == strings.Join(y, "") {
		// A word may be left out, but "The Beginning" is not "A Beginning".
		if alike >= 0.75 && (strings.Contains(a.small, b.small) || strings.Contains(b.small, a.small)) {
			return likely
		}
		return perhaps
	}
	if len(x) != len(y) || len(x) == 0 {
		return different
	}
	typos, inside := 0, true
	for i := range x {
		if x[i] == y[i] || covers(x[i], y[i]) || covers(y[i], x[i]) {
			continue
		}
		ok, in := typo(x[i], y[i])
		if !ok {
			return different
		}
		if typos++; a.small != b.small {
			return different // "The Lights" and "Light"
		}
		inside = inside && in
	}
	switch {
	case typos == 0:
		return same
	case typos == 1 && inside && min(utf8.RuneCountInString(a.spelt), utf8.RuneCountInString(b.spelt)) >= 12:
		return likely
	case typos == 1 || typos == 2 && len(x) >= 4:
		return perhaps
	}
	return different
}

// covers says whether a is b with stars over some letters.
func covers(a, b string) bool {
	x, y := []rune(a), []rune(b)
	if !strings.Contains(a, "*") || len(x) != len(y) {
		return false
	}
	for i := range x {
		if x[i] != '*' && x[i] != y[i] {
			return false
		}
	}
	return true
}

// typo says whether two words may be the same one, and whether they are long
// and differ only inside: "Stick" and "Stuck", or "Stranger" and "Strangers",
// are more often two words than a typo.
// Where one sign is a whole syllable or word, nothing is a typo.
func typo(a, b string) (ok, inside bool) {
	x, y := []rune(a), []rune(b)
	short := min(len(x), len(y))
	if short < 5 || x[0] != y[0] || strings.ContainsFunc(a+b, func(r rune) bool {
		return unbroken(r) || unicode.Is(unicode.Hangul, r) || unicode.IsDigit(r)
	}) {
		return false, false
	}
	from := 0
	for from < short && x[from] == y[from] {
		from++
	}
	till := 0
	for till < short-from && x[len(x)-1-till] == y[len(y)-1-till] {
		till++
	}
	// What is left in the middle is what differs.
	p, q := x[from:len(x)-till], y[from:len(y)-till]
	swapped := len(p) == 2 && len(q) == 2 && p[0] == q[1] && p[1] == q[0]
	if len(p) <= 1 && len(q) <= 1 || swapped {
		return true, till > 0 && short >= 8
	}
	return short >= 8 && from >= 3 && (1-ratio(a, b))*float64(max(len(x), len(y))) < 2.5, false
}
