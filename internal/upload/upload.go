// Package upload reads links to single uploads (YouTube, SoundCloud,
// Bandcamp) and works out which song each one is. Remixes and edits are in no
// music database, so the upload's own words are all there is to go by.
package upload

import (
	"regexp"
	"strings"
	"unicode"

	"github.com/Y4JS0N/hymnarr/internal/match"
)

// Artists are names already in the library: folded name to its spelling.
type Artists map[string]string

func NewArtists(names []string) Artists {
	a := Artists{}
	for _, n := range names {
		if f := match.Fold(n); f != "" {
			if _, taken := a[f]; !taken {
				a[f] = n
			}
		}
	}
	return a
}

// Guess is the song an upload seems to be. Sure is false when a person should
// look at it before it is filed; Why then says what is doubtful.
type Guess struct {
	Title   string
	Artists []string
	Sure    bool
	Why     string
}

var (
	bracket   = regexp.MustCompile(`\s*[\(\[]([^\(\)\[\]]*)[\)\]]`)
	handle    = regexp.MustCompile(`(^|\s)[@#][\p{L}\p{N}_.]+`)
	separator = regexp.MustCompile(`\s+[-–—]\s+|\s*[–—]\s*`)
	bar       = regexp.MustCompile(`\s+[|｜]+\s+`)
	junk      = regexp.MustCompile(`(?i)\b(tiktok|viral|trending|full album|free download|out now|official (music )?video|official audio)\b`)
	// news is junk too, but never in a segment that names a version.
	news    = regexp.MustCompile(`(?i)\b(estreno|lan[cç]amento|ya disponible|j[aá] dispon[ií]vel|descarga gratis|download gratuito)\b`)
	extra   = regexp.MustCompile(`(?i)^\s*(prod\b.*|full version|house|techno|hardstyle|edm|dnb|deep house|.*\b(records|music|recordings))\s*$`)
	ending  = regexp.MustCompile(`(?i)(\b(remix|edit|bootleg|mashup|flip))\s+(official\s+)?([aá]udio|v[ií]deo|visuali[sz]er|lyrics|clip)(\s+(oficial|officiel(le)?|ufficiale))?$`)
	guest   = regexp.MustCompile(`(?i)\s+(feat\.?|ft\.?|featuring)\s+`)
	remixer = regexp.MustCompile(`(?i)[\(\[]\s*([^\(\)\[\]]+?)\s+(remix|rmx|bootleg|mashup|flip|rework|edit)\b[^\(\)\[\]]*[\)\]]`)
	// remixed is the other order, "Remix de Someone".
	remixed = regexp.MustCompile(`(?i)[\(\[]\s*(remix|remezcla|bootleg|mashup|flip|rework|edit)\s+(de|di|do|da|by|por|par|von)\s+([^\(\)\[\]]+?)\s*[\)\]]`)
	year    = regexp.MustCompile(`^\d+$`)
	generic = regexp.MustCompile(`(?i)^(club|radio|official|extended|unreleased|original|vip|dj|techno|house|hardstyle)$`)
	channel = regexp.MustCompile(`(?i)(\s+-\s+topic|\s*vevo|\s+official|\s*official|\s+(canal\s+)?(oficial|officiel|ufficiale|offiziell))$`)
	joined  = regexp.MustCompile(`\s*[,&]\s*|\s+x\s+`)
)

// Channel strips what YouTube and labels add to an artist's channel name.
func Channel(s string) string { return strings.TrimSpace(channel.ReplaceAllString(s, "")) }

// opens counts the brackets that are opened and not closed.
func opens(s string) int { return strings.Count(s, "(") - strings.Count(s, ")") }

// Name works out the song from an upload's title and the name of whoever
// uploaded it.
func Name(title, uploader string, known Artists) Guess {
	up := Channel(uploader)
	title = clean(barred(title, up))
	parts := separator.Split(title, 2)
	// The dash in "Band (Live at the Park – London)" is a part of the note.
	if len(parts) == 2 && !(opens(parts[0]) > 0 && opens(parts[1]) < 0) && strings.TrimSpace(parts[0]) != "" && strings.TrimSpace(parts[1]) != "" {
		left, right := strings.TrimSpace(parts[0]), strings.TrimSpace(parts[1])
		l, r := artistSign(left, up, known), artistSign(guest.Split(right, 2)[0], up, known)
		if r > l {
			// "Song (unreleased) - Artist (demo)": the notes belong to the song.
			name, notes := split(right)
			return Guess{Title: tidy(left + notes), Artists: names(name, known), Sure: true}
		}
		g := Guess{Title: tidy(right), Artists: names(left, known), Sure: l > 0}
		// "Artist - Song (Someone Remix)" on Someone's own channel reads the
		// usual way round.
		if remixer.MatchString(right) && l == r {
			g.Sure = true
		}
		if !g.Sure {
			g.Why = "it is not certain which half of the title is the artist"
		}
		return g
	}
	g := Guess{Title: tidy(title), Artists: []string{spelling(up, known)}, Why: "the title does not name an artist"}
	if by := remixBy(title); by != "" && !generic.MatchString(by) {
		g.Artists = []string{spelling(by, known)}
		g.Why = "the title names only who remixed it"
	}
	return g
}

// likeVersion are names of songs that begin like a version, as "Piano Man" and
// "Live Forever" do. "Live at the Park" and "Piano Cover" are none.
var likeVersion = regexp.MustCompile(`(?i)^(long\s+live$|cover\s+me\b|piano\s+(man|song|in\s|on\s|and\s)|live\s+(forever|and\s|your\s|my\s|it\b|like\s|for\s|to\s|a\s+(little|lie|life|lifetime|lot|dream|good|better|hundred|thousand|million|day|moment|new)\b|in\s+the\s+moment|while\s|free\b|life\b|is\s|wire\b))`)

// onAir are notes that begin like those names, as "Live a New York" does.
var onAir = regexp.MustCompile(`(?i)^live\s+to\s+(air|tape|vinyl|dvd)\b|^live\s+for\s.*\b(radio|bbc|npr|kexp|tv|fm|sessions?)\b|^live\s+a\s+new\s+(york|orleans|jersey|mexico|delhi|haven|castle|hampshire|england|zealand)\b`)

// barred reads "Artist | Song" like "Artist - Song", if the artist is who
// uploaded it. Behind other names a bar mostly says something about the video.
func barred(title, uploader string) string {
	s := bar.Split(title, 3)
	if len(s) < 2 || separator.MatchString(s[0]) || match.Fold(s[0]) == "" || match.Fold(s[0]) != match.Fold(uploader) {
		return title
	}
	song := clean(s[1])
	// "Artist | Song - Live"
	if at := separator.FindStringIndex(song); at != nil {
		if note := song[at[1]:]; match.IsNoise(note) {
			song, s[1] = song[:at[0]], song[:at[0]]
		} else if match.IsVersion(note) {
			song = song[:at[0]]
		}
	}
	song, _ = split(song)
	if match.Fold(song) == "" || separator.MatchString(song) || match.IsNoise(song) || match.OnlyVersion(song) || match.IsVersion(song) && (!likeVersion.MatchString(song) || onAir.MatchString(song)) || junk.MatchString(song) || news.MatchString(song) {
		return title
	}
	return s[0] + " - " + strings.Join(s[1:], " | ")
}

// remixBy is what a bracket names in front of "Remix" or behind "Remix by".
func remixBy(title string) string {
	if m := remixer.FindStringSubmatch(title); m != nil {
		return m[1]
	}
	if m := remixed.FindStringSubmatch(title); m != nil && !year.MatchString(m[3]) {
		return m[3]
	}
	return ""
}

// artistSign is how much says that text is an artist: 2 for the uploader's
// own name, 1 for a name in the library, 0 for nothing.
func artistSign(text, uploader string, known Artists) int {
	name, _ := split(text)
	for _, n := range names(name, known) {
		if match.Fold(n) == match.Fold(uploader) {
			return 2
		}
	}
	for _, n := range names(name, known) {
		if known[match.Fold(n)] != "" {
			return 1
		}
	}
	return 0
}

// split takes the brackets off the end of a name.
func split(s string) (name, notes string) {
	if i := strings.IndexAny(s, "(["); i > 0 {
		return strings.TrimSpace(s[:i]), " " + s[i:]
	}
	return s, ""
}

// clean removes what is said about the video and keeps what is said about
// the song.
func clean(title string) string {
	whole := title
	segments := bar.Split(title, -1)
	title = segments[0]
	for _, s := range segments[1:] {
		if match.IsVersion(s) && !junk.MatchString(s) {
			title += " (" + strings.TrimSpace(s) + ")"
		}
	}
	title = bracket.ReplaceAllStringFunc(title, func(m string) string {
		in := strings.TrimSpace(strings.Trim(strings.TrimSpace(m), "()[]"))
		if in == "" || match.IsNoise(in) || !match.IsVersion(in) && (extra.MatchString(in) || junk.MatchString(in) || news.MatchString(in)) {
			return ""
		}
		if m[len(m)-1] == ']' && extra.MatchString(in) {
			return ""
		}
		return " (" + ending.ReplaceAllString(in, "$1") + ")"
	})
	if t := handle.ReplaceAllString(title, " "); strings.TrimSpace(t) != "" {
		title = t
	}
	if match.Fold(title) == "" {
		title = whole
	}
	return strings.Join(strings.Fields(title), " ")
}

func tidy(s string) string {
	s = strings.Join(strings.Fields(s), " ")
	if len(s) > 2 && strings.HasPrefix(s, `"`) && strings.HasSuffix(s, `"`) {
		s = s[1 : len(s)-1]
	}
	return strings.TrimFunc(s, func(r rune) bool { return unicode.IsSpace(r) || r == '|' })
}

// names splits "A, B & C feat. D". A name the library knows stays whole, and
// "A & B" alone may be one act, so only a list with a comma is split at "&".
func names(s string, known Artists) []string {
	var out []string
	for i, part := range guest.Split(s, -1) {
		part = strings.TrimSpace(part)
		if part == "" {
			continue
		}
		if known[match.Fold(part)] != "" || i == 0 && !strings.Contains(part, ",") && !strings.Contains(part, " x ") {
			out = append(out, spelling(part, known))
			continue
		}
		for _, n := range joined.Split(part, -1) {
			if n = strings.TrimSpace(n); n != "" {
				out = append(out, spelling(n, known))
			}
		}
	}
	return out
}

func spelling(name string, known Artists) string {
	if s := known[match.Fold(name)]; s != "" {
		return s
	}
	return strings.TrimSpace(name)
}
