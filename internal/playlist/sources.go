package playlist

import (
	"regexp"
	"strings"

	"github.com/Y4JS0N/holyarrs-music-links/internal/spotify"
	"github.com/Y4JS0N/holyarrs-music-links/internal/upload"
)

// Source is a link to keep in step with. Name is empty when the link's own
// name should be used.
type Source struct {
	Name string `json:"name"`
	Link string `json:"link"`
}

// Sources reads a list with one link per line, "link" or "name | link".
// Lines that are no link this reads come back in bad.
func Sources(text string) (out []Source, bad []string) {
	seen := map[string]bool{}
	for _, line := range strings.Split(text, "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		s := Source{Link: line}
		if i := strings.LastIndex(line, "|"); i >= 0 {
			s = Source{Name: strings.TrimSpace(line[:i]), Link: strings.TrimSpace(line[i+1:])}
		}
		link, ok := clean(s.Link)
		if !ok {
			bad = append(bad, line)
			continue
		}
		if s.Link = link; !seen[link] {
			seen[link] = true
			out = append(out, s)
		}
	}
	return out, bad
}

// clean gives every spelling of a link the same form, so that the share code
// at its end does not make it a new one.
func clean(link string) (string, bool) {
	if kind, id, ok := spotify.Parse(link); ok {
		return "https://open.spotify.com/" + kind + "/" + id, true
	}
	return upload.Parse(link)
}

var archived = regexp.MustCompile(`^(?:https://open\.spotify\.com/track/|youtube )([A-Za-z0-9_-]{11,22})$`)

// Archive reads the lists spotdl and yt-dlp keep of what they downloaded.
func Archive(text string) map[string]bool {
	out := map[string]bool{}
	for _, line := range strings.Split(text, "\n") {
		if m := archived.FindStringSubmatch(strings.TrimSpace(line)); m != nil {
			out[m[1]] = true
		}
	}
	return out
}
