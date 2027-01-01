package match

import (
	"regexp"
	"slices"
	"strings"
	"unicode"
)

var (
	// feature starts a note about guests. "With" is part of many names, so it
	// only counts at the start of a bracket, or in front of a known artist.
	feature = regexp.MustCompile(`(?i)(^|\s)(feat|ft|featuring|prod)\b\.?\s*[^\s\x00].*$`)
	guest   = regexp.MustCompile(`(?i)^\s*(feat|ft|featuring|with|prod)\b`)
	with    = regexp.MustCompile(`(?i)\S\s+(with\s+)(\S.*)$`)
	// noise says nothing about which recording it is.
	noise = regexp.MustCompile(`(?i)^\s*(official\s*)?(music\s*|lyrics?\s*|hd\s*|4k\s*)?(video|audio|visuali[sz]er|lyrics?|hd|hq|4k|explicit|clean)(\s*video)?\s*$|` +
		`^\s*((\d{4}\s+)?(digital(ly)?\s+)?remaster(ed)?(\s+\d{4})?(\s+version)?|original mix|(final\s+)?` + plainVersion + `(\s+explicit)?)\s*$|` +
		`^\s*((super\s+)?deluxe(\s+(edition|version))?|bonus(\s+track)?|from\s+(["“„].*|(the\s+)?(original\s+)?(movie|film|motion picture|soundtrack|series|musical)\b.*))\s*$`)
	dash = regexp.MustCompile(`\s+[-–—|]\s+`)
	// ordinary are the versions a song has when nobody made another one of it.
	// "Studio Version" and "Original Version" are not among them: albums have
	// them next to another recording under the plain name.
	ordinary = regexp.MustCompile(`(?i)\b` + plainVersion + `\b`)
	// ofFilm says once more what "From" and a film say.
	ofFilm = regexp.MustCompile(`(?i)\b(soundtrack|film|movie|motion picture|series|musical)\s+version\b`)
)

const plainVersion = `(single|album|full|lp|explicit|clean|deluxe|official|video|lyrics?|remaster(ed)?(\s+\d{4})?)\s+version`

type version struct {
	kind string
	re   *regexp.Regexp
}

// versions maps words in a title to the kind of version they name.
var versions = []version{
	{"sped up", regexp.MustCompile(`(?i)\b(sped[\s-]*up|speed[\s-]*up|nightcore)\b`)},
	{"slowed", regexp.MustCompile(`(?i)\b(slowed|reverb)\b`)},
	{"live", regexp.MustCompile(`(?i)(\blive\s+(at|from|in|on|aus|version|session)\b|^live$|\bunplugged\b)`)},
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

// noted are words that name a version only in a note, that is in brackets or
// behind a dash. "Piano Man" and "Long Live" are just names.
var noted = []version{
	{"live", regexp.MustCompile(`(?i)(^live\b|\blive\s*(/.*)?$|\blive\s+(lounge|performance|medley|tour)\b|\bin concert\b|\b(bbc|peel|studios?|deezer|spotify|radio|xfm|london|mahogany|living room)\s+sessions?\b|` +
		`\bcolors show\b|^from the first take$|^recorded (live |in |at )|^enregistree? a )`)},
	{"demo", regexp.MustCompile(`(?i)\bdemo\b`)},
	{"piano", regexp.MustCompile(`(?i)\bpiano\b`)},
	{"a cappella", regexp.MustCompile(`(?i)\ba\s?c+ap+el+a\b`)},
	{"orchestral", regexp.MustCompile(`(?i)\b(orchestral?|symphonic)\b`)},
	{"new recording", regexp.MustCompile(`(?i)\b(re-?record(ed|ing)|reprise|stripped)\b`)},
	// "Song - but you're in a bathroom" is as long as the song.
	{"other room", regexp.MustCompile(`(?i)(^but\s+you['’]?re\b|\b(from|in)\s+(another|the other)\s+room\b)`)},
	{"sing along", regexp.MustCompile(`(?i)\bsing[\s-]*(mit|along)\b`)},
}

// other is the kind of any further version, such as "Taylor's Version",
// "Spanish Version" or "Original Version": it has that name because the song
// without it is another recording.
const other = "version"

var named = regexp.MustCompile(`(?i)\bversion\b`)

// kinds are the versions named anywhere in a text.
func kinds(s string) []string { return find(translate(s, anywhere), versions) }

// noteKinds are the versions named by a note.
func noteKinds(s string) []string { return kindsOf(English(s)) }

// kindsOf are the versions named by a note in English.
func kindsOf(s string) []string {
	out := append(find(s, versions), find(s, noted)...)
	if out == nil && named.MatchString(ordinary.ReplaceAllString(s, "")) {
		out = []string{other}
	}
	slices.Sort(out)
	return slices.Compact(out)
}

// around are words that stand next to one for a version, as in "Demo Version"
// and "Extended Mix".
var around = regexp.MustCompile(`(?i)\b(version|mix|edit|original|studio|club|live|and|sessions?|official|album|single|audio|video|lyrics?|hd|hq|4k|remaster(ed)?)\b`)

// apart are the marks between the parts of a title.
var apart = regexp.MustCompile(`[\x00()\[\]]+`)

// clearly are the words that make a name of nothing but version words a note on
// another song. All others are names of songs as well: "Stripped", "Studio 54",
// "Piano Piano", "Karaoke".
var clearly = regexp.MustCompile(`(?i)\b(live|demo|acoustic|unplugged|instrumental|remix|extended|slowed|sped[\s-]*up|nightcore|re-?record(ed|ing)|remaster(ed)?|version|(radio|original|album|single|studio|club)\s+(mix|edit)|bonus\s+track|deluxe|official\s+\pL+)\b`)

// stillSong are songs whose name has such a word, or becomes one in English.
var stillSong = regexp.MustCompile(`(?i)^[^\pL\d]*(live\s+(on|in)|klavier|playback)[^\pL\d]*$`)

// inLanguage is a version whose note names only the language.
var inLanguage = regexp.MustCompile(`(?i)\b(japanese|korean|chinese|mandarin|english|spanish|portuguese|french|italian|german)\s+version\b`)

// onlyVersion says that nothing but version words and numbers is left, as in
// "Live", "En Vivo" or "2015 Remaster". That is a note on a song and no song.
func onlyVersion(s string) bool {
	if stillSong.MatchString(s) || !clearly.MatchString(English(s)) {
		return false
	}
	parts := apart.Split(s, -1)
	for i, p := range parts {
		e := English(p)
		if strings.HasPrefix(e, "from ") && !noise.MatchString(p) {
			continue // "Banda Sonora de Amor" is a name
		}
		parts[i] = inLanguage.ReplaceAllString(noise.ReplaceAllString(e, ""), " ")
	}
	s = strings.Join(parts, " ")
	for _, v := range slices.Concat(versions, noted) {
		s = v.re.ReplaceAllString(s, " ")
	}
	return strings.Trim(Fold(around.ReplaceAllString(s, " ")), "0123456789") == ""
}

// OnlyVersion says whether a text names a version and no song, such as "Live" or
// "Acoustic Version".
func OnlyVersion(s string) bool { return onlyVersion(s) }

func find(s string, among []version) []string {
	var out []string
	for _, v := range among {
		if v.re.MatchString(s) {
			out = append(out, v.kind)
		}
	}
	slices.Sort(out)
	return out
}

// Kinds names the versions a title speaks of, such as "remix" and "hardstyle".
func Kinds(s string) []string { return kinds(s) }

// IsVersion says whether the text names a version of a song, such as
// "Leo Walt Remix" or "slowed".
func IsVersion(s string) bool { return !IsNoise(s) && noteKinds(s) != nil }

// IsNoise says whether the text of a bracket says nothing about the song,
// such as "Official Video".
func IsNoise(s string) bool { return isNoise(s) || written.MatchString(bare(s)) }

// isNoise says the same of what stands behind a dash. In the other languages a
// note on where the song is from may also name a version, as "Banda Sonora
// Instrumental" does. The name of the film counts for nothing if it is quoted.
func isNoise(s string) bool {
	rest := quoted.ReplaceAllString(s, " ")
	if noise.MatchString(s) && (rest == s || noteKinds(ofFilm.ReplaceAllString(rest, "")) == nil) { // not `From "Frozen" / Instrumental`
		return true
	}
	s = English(s)
	rest = quoted.ReplaceAllString(s, " ")
	return noise.MatchString(s) && kindsOf(rest) == nil && !slices.ContainsFunc(strings.Fields(strings.ToLower(rest)), mixed.MatchString)
}

var quoted = regexp.MustCompile(`["“„«][^"“”»]*["“”»]?|(^|\s)['‘][^'’‘]*['’]`)

// parsed is a title split into the song's name and what makes it a version.
type parsed struct {
	called    string     // the name as it was written
	name      string     // folded name without features, noise and version notes
	full      string     // folded whole title without features and noise
	versions  []string   // sorted kinds
	note      string     // folded text of the version notes in English, "dstrct7remix"
	who       string     // folded note without the words of its kind, "dstrct7"
	kind      string     // folded note without "version" and the like
	words     []string   // folded words, together the name
	ends      []int      // where in the name a bracket or dash was
	spellings []spelling // the name as others may write it
	number    string     // the numbers in it
}

// mark stands where a bracket opened or closed, or where a dash was.
const mark = " \x00 "

func trim(s string) string { return strings.Trim(s, " \t\x00") }

// parse reads a title. The artists are folded and tell a guest from a name.
func parse(title string, artists []string) *parsed {
	var notes, found []string
	note := func(s string) bool {
		k := noteKinds(s)
		if k != nil {
			notes, found = append(notes, s), append(found, k...)
		}
		return k != nil
	}
	parts := dash.Split(unpack(title, note), -1)
	keep := parts[:1]
	for _, p := range parts[1:] {
		// "Airplanes - B.o.B" only repeats who made it.
		if t := trim(p); !isNoise(t) && !guest.MatchString(t) && !slices.Contains(artists, Fold(t)) && !note(t) {
			keep = append(keep, p)
		}
	}
	name := feature.ReplaceAllString(strings.Join(keep, mark), "")
	if m := with.FindStringSubmatchIndex(name); m != nil {
		rest := Fold(name[m[4]:])
		if slices.ContainsFunc(artists, func(a string) bool { return len(a) >= 3 && strings.HasPrefix(rest, a) }) {
			name = name[:m[2]]
		}
	}
	if foldName(name) == "" {
		name = title
	}
	p := &parsed{called: name}
	for _, w := range strings.Fields(name) {
		if w == "\x00" {
			p.ends = append(p.ends, len(p.name))
		} else if w = Fold(w); w != "" {
			p.words = append(p.words, w)
			p.name += w
		}
	}
	if p.name == "" { // a song called "???"
		p.name = foldName(name)
		p.words = []string{p.name}
	}
	p.respell(name)
	all := strings.Join(notes, " ")
	p.full = p.name + Fold(all)
	all = English(all)
	p.note = Fold(all)
	p.who = Fold(common.ReplaceAllString(all, " "))
	p.kind = Fold(vague.ReplaceAllString(all, " "))
	p.versions = append(kinds(title), found...)
	slices.Sort(p.versions)
	p.versions = slices.Compact(p.versions)
	return p
}

func (p *parsed) respell(name string) {
	p.spellings = spell(name)
	p.number = p.spellings[0].number
}

// common are the words of a version note that do not tell whose it is.
var common = regexp.MustCompile(`(?i)\b(and|the|dj|sped|speed|up|nightcore|slowed|reverb|live|at|from|in|on|acoustic|instrumental|karaoke|8d|audio|cover|hardstyle|techno|radio|edit|mix|version|extended|remix|rmx|bootleg|mashup|flip|rework|demo|piano|official|video|oficial|officiel(le)?|ufficiale|offizielle[rs]?|clipe?|videoclipe?|hd|hq|4k|(\d{4}\s+)?remaster(ed)?(\s+\d{4})?)\b`)

// vague are the words that come and go in a version note.
var vague = regexp.MustCompile(`(?i)\b(version|edit|mix|audio|official|video|oficial|officiel(le)?|ufficiale|offizielle[rs]?|clipe?|videoclipe?|hd|hq|4k)\b`)

// unpack takes the brackets out of a title, also brackets in brackets and one
// that is never closed. What a bracket says about guests or the video goes,
// what note takes goes too, and the rest stays between marks.
func unpack(s string, note func(string) bool) string {
	if !strings.ContainsAny(s, "()[]") {
		return s
	}
	var out strings.Builder
	open := func(in string) {
		out.WriteString(mark)
		if guest.MatchString(in) {
			return
		}
		if in = unpack(in, note); !IsNoise(trim(in)) && !note(trim(in)) {
			out.WriteString(in + mark)
		}
	}
	depth, from := 0, 0
	for i := range len(s) {
		switch s[i] {
		case '(', '[':
			if depth++; depth == 1 {
				out.WriteString(s[from:i])
				from = i + 1
			}
		case ')', ']':
			if depth == 1 {
				open(s[from:i])
			} else if depth == 0 {
				out.WriteString(s[from:i] + " ")
			}
			if depth <= 1 {
				from = i + 1
			}
			depth = max(depth-1, 0)
		}
	}
	if depth > 0 {
		open(s[from:])
	} else {
		out.WriteString(s[from:])
	}
	return out.String()
}

// without takes an artist's name off the front of a title, if it ends there
// with a word.
func (p *parsed) without(artist string) (*parsed, bool) {
	at := 0
	for i, w := range p.words {
		if at == len(artist) && at > 0 {
			q := *p
			q.words, q.name, q.full, q.ends = p.words[i:], p.name[at:], p.full[at:], nil
			for _, e := range p.ends {
				if e > at {
					q.ends = append(q.ends, e-at)
				}
			}
			q.called = after(p.called, i)
			q.respell(q.called)
			return &q, true
		}
		if at += len(w); at > len(artist) || !strings.HasPrefix(artist[at-len(w):], w) {
			return p, false
		}
	}
	return p, false
}

// after is what a name has behind the first words that have letters.
func after(name string, words int) string {
	all := strings.Fields(name)
	for i, w := range all {
		if words == 0 {
			return strings.Join(all[i:], " ")
		}
		if Fold(w) != "" {
			words--
		}
	}
	return ""
}

// another names a recording that is not the one on the album, though as long.
// These words are too common in names to be a version everywhere.
var another = regexp.MustCompile(`(?i)\b(sessions?|alternate|alternative (version|take|mix|edit|recording)|(alt\.?|master|first|second) take|take \d+|out-?takes?|demos|drumless|re-?worked|re-?imagined|remodel|refunk|interpolation|reenregistrement|excerpt|medley)\b|` +
	`^(\S+\s+)?solo$|^(alternate|bare|naked|chilled|super loud|slow|short|long|vocals?|voice|intro|outro)$|\b(guitar|piano|harp|organ|drums?|bass|strings|vocals?)\s+only\b`)

var mixed = regexp.MustCompile(`(mix(ed)?|edit|dub)$|^(house|phonk|dnb|jumpstyle|drill|trap)$`)

// begins says whether long is the whole of short and then something that is no
// part of the name: it stands behind a bracket or dash, or is about the video.
func begins(long, short *parsed) bool {
	if len(short.name) < 6 || len(long.name) <= len(short.name) || !strings.HasPrefix(long.name, short.name) ||
		short.number != long.number {
		return false
	}
	// "Song (Louder Mix)" is as long as the song and still not the song.
	if slices.ContainsFunc(long.words, mixed.MatchString) && !slices.ContainsFunc(short.words, mixed.MatchString) {
		return false
	}
	if slices.Contains(long.ends, len(short.name)) {
		// What the rest says may still name another recording.
		words := 0 // "Bye-Bye Love" has fewer than "Bye Bye Love"
		for n := 0; n < len(short.name); words++ {
			n += len(long.words[words])
		}
		for _, part := range strings.Split(after(long.called, words), "\x00") {
			if another.MatchString(trim(bare(part))) {
				return false
			}
		}
		return true
	}
	at := 0
	for i, w := range long.words {
		if at >= len(short.name) {
			return at == len(short.name) && video(long.words[i:]) // else the name ends inside a word
		}
		at += len(w)
	}
	return false
}

func digits(s string) string {
	return strings.Map(func(r rune) rune {
		if unicode.IsDigit(r) {
			return r
		}
		return -1
	}, s)
}
